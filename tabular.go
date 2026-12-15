package csv

import (
	"encoding"
	"fmt"
	"iter"
	"reflect"
	"slices"
	"strconv"
	"strings"
)

// Record represents a League CSV record and its source key.
type Record struct {
	// Offset is the zero-based key in the source.
	Offset int
	// Fields contains the field values in column order. Use FieldAt to distinguish
	// missing cells from empty values, including trailing cells omitted from Fields.
	Fields []string
	// Header contains the optional column names in column order.
	Header        []string
	missing       []bool
	columnIndices []int
}

// Field returns the named value and whether it is present.
func (r Record) Field(name string) (string, bool) {
	i := slices.Index(r.Header, name)
	if i < 0 {
		return "", false
	}
	return r.FieldAt(i)
}

// FieldAt returns a value by index. Negative indices count from the end.
func (r Record) FieldAt(i int) (string, bool) {
	width := len(r.Fields)
	if len(r.Header) > 0 {
		width = len(r.Header)
	}
	if i < 0 {
		i += width
	}
	if i < 0 || i >= width || i >= len(r.Fields) || i < len(r.missing) && r.missing[i] {
		return "", false
	}
	return r.Fields[i], true
}

// NullableMap implements League CSV Reader::combineHeader with nil for missing cells.
func (r Record) NullableMap() map[string]*string {
	out := make(map[string]*string, r.width())
	for i := range r.width() {
		name := r.nameAt(i)
		out[name] = nil
		if value, ok := r.FieldAt(i); ok {
			out[name] = &value
		}
	}
	return out
}

// Map returns column names and values, using empty strings for missing cells.
func (r Record) Map() map[string]string {
	out := make(map[string]string, r.width())
	for i := range r.width() {
		out[r.nameAt(i)], _ = r.FieldAt(i)
	}
	return out
}

// ColumnKey returns the League CSV record key for a field in display order.
// For example, an unnamed fragment starting at column 2 has key "1".
func (r Record) ColumnKey(index int) (string, bool) {
	if index < 0 || index >= r.width() {
		return "", false
	}
	return r.nameAt(index), true
}

func (r Record) columnIndex(i int) int {
	if i >= 0 && i < len(r.columnIndices) {
		return r.columnIndices[i]
	}
	return i
}

func (r Record) nameAt(i int) string {
	if i < len(r.Header) {
		return r.Header[i]
	}
	return strconv.Itoa(r.columnIndex(i))
}

func (r Record) width() int {
	if len(r.Header) > 0 {
		return len(r.Header)
	}
	return len(r.Fields)
}

func (r Record) clone() Record {
	r.Fields, r.Header, r.missing = slices.Clone(r.Fields), slices.Clone(r.Header), slices.Clone(r.missing)
	r.columnIndices = slices.Clone(r.columnIndices)
	return r
}

func (r Record) withHeader(header []string) Record {
	if n := len(header); n > 0 && len(r.Fields) > n {
		r.Fields = slices.Clip(slices.Clone(r.Fields[:n]))
		if len(r.missing) > n {
			r.missing = slices.Clip(slices.Clone(r.missing[:n]))
		}
		if len(r.columnIndices) > n {
			r.columnIndices = slices.Clip(slices.Clone(r.columnIndices[:n]))
		}
	}
	r.Header = header
	return r
}

// paddedFields supplies the full header width to APIs that accept only a slice.
func (r Record) paddedFields() []string {
	if len(r.Fields) >= r.width() {
		return r.Fields
	}
	fields := make([]string, r.width())
	copy(fields, r.Fields)
	return fields
}

func validateHeader(header []string) error {
	names := make(map[string]bool, len(header))
	for _, name := range header {
		if names[name] {
			return fmt.Errorf("%w: duplicate column %q", ErrSyntax, name)
		}
		names[name] = true
	}
	return nil
}

// TabularData corresponds to League CSV TabularData and TabularDataReader's record source.
type TabularData interface {
	Header() ([]string, error)
	Records(header ...string) iter.Seq2[Record, error]
}

func dataLimits(td TabularData) Limits {
	if l, ok := td.(interface{ tableLimits() Limits }); ok {
		return l.tableLimits()
	}
	return DefaultLimits()
}

// ResultSet is a League CSV ResultSet with a header and a lazy record source.
type ResultSet struct {
	tableOps
	header     []string
	source     iter.Seq2[Record, error]
	singlePass bool
	limits     Limits
}

func newResultSet(header []string, source iter.Seq2[Record, error], limits Limits) *ResultSet {
	result := &ResultSet{header: slices.Clone(header), source: source, limits: limits}
	result.tableOps.data = result
	return result
}

// NewResultSet creates a replayable League CSV ResultSet from records and a header.
func NewResultSet(records []Record, header ...string) (*ResultSet, error) {
	if err := validateHeader(header); err != nil {
		return nil, err
	}
	limits := DefaultLimits()
	remaining := budget(limits)
	for _, row := range records {
		if err := accountRecord(&remaining, row); err != nil {
			return nil, err
		}
	}
	return storedResult(records, header, limits), nil
}

func storedResult(records []Record, header []string, limits Limits) *ResultSet {
	copy := make([]Record, len(records))
	for i, row := range records {
		copy[i] = row.clone()
	}
	return ownedResult(copy, header, limits)
}

func ownedResult(records []Record, header []string, limits Limits) *ResultSet {
	return newResultSet(header, func(yield func(Record, error) bool) {
		for _, row := range records {
			if !yield(row.clone(), nil) {
				return
			}
		}
	}, limits)
}

// Header implements League CSV ResultSet::getHeader.
func (r *ResultSet) Header() ([]string, error) { return slices.Clone(r.header), nil }

// Records implements League CSV ResultSet::getRecords.
func (r *ResultSet) Records(header ...string) iter.Seq2[Record, error] {
	if len(header) == 0 {
		header = r.header
	}
	header = slices.Clone(header)
	return func(yield func(Record, error) bool) {
		if err := validateHeader(header); err != nil {
			yield(Record{}, err)
			return
		}
		if r.source == nil {
			return
		}
		for row, err := range r.source {
			if err != nil {
				yield(Record{}, err)
				return
			}
			if !yield(row.withHeader(slices.Clone(header)), nil) {
				return
			}
		}
	}
}

func (r *ResultSet) tableLimits() Limits { return r.limits }

type tableOps struct{ data TabularData }

func accountRecord(remaining *int64, row Record) error {
	if *remaining < 0 {
		return nil
	}
	if err := accountRecordLayout(remaining, len(row.Fields), len(row.Header), len(row.missing), len(row.columnIndices)); err != nil {
		return err
	}
	for _, field := range row.Fields {
		if err := accountBytes(remaining, int64(len(field)), "buffered records"); err != nil {
			return err
		}
	}
	return nil
}

// Use the 64-bit descriptor sizes on both architectures.
func accountRecordLayout(remaining *int64, fields, header, missing, indices int) error {
	if err := accountBytes(remaining, 104, "buffered records"); err != nil {
		return err
	}
	for _, part := range [...]struct{ count, size int }{{fields, 16}, {header, 16}, {missing, 1}, {indices, 8}} {
		if *remaining >= 0 {
			if int64(part.count) > *remaining/int64(part.size) {
				return limitError("buffered records")
			}
			*remaining -= int64(part.count) * int64(part.size)
		}
	}
	return nil
}

func accountBytes(remaining *int64, size int64, resource string) error {
	if *remaining < 0 {
		return nil
	}
	if size > *remaining {
		return limitError(resource)
	}
	*remaining -= size
	return nil
}

func budget(l Limits) int64 {
	if l.MaxInputBytes == 0 {
		return -1
	}
	return l.MaxInputBytes
}

// AllRecords collects League CSV getRecords under the buffer limit.
func (t tableOps) AllRecords() ([]Record, error) {
	var records []Record
	remaining := budget(dataLimits(t.data))
	for row, err := range t.data.Records() {
		if err != nil {
			return nil, err
		}
		if err := accountRecord(&remaining, row); err != nil {
			return nil, err
		}
		records = append(records, row)
	}
	return records, nil
}

// Count implements League CSV recordCount.
func (t tableOps) Count() (int, error) {
	var count int
	for _, err := range t.data.Records() {
		if err != nil {
			return 0, err
		}
		count++
	}
	return count, nil
}

// Nth implements League CSV nth, returning a zero record when absent.
func (t tableOps) Nth(index int) (Record, error) {
	if index < 0 {
		return Record{}, invalid("record index must be nonnegative")
	}
	for row, err := range t.data.Records() {
		if err != nil || index == 0 {
			return row, err
		}
		index--
	}
	return Record{}, nil
}

// First implements League CSV first.
func (t tableOps) First() (Record, error) { return t.Nth(0) }

// Last implements League CSV last.
func (t tableOps) Last() (Record, error) {
	var last Record
	for row, err := range t.data.Records() {
		if err != nil {
			return Record{}, err
		}
		last = row
	}
	return last, nil
}

// Value implements League CSV value.
func (t tableOps) Value(col ColumnRef) (string, bool, error) {
	row, err := t.First()
	if err != nil {
		return "", false, err
	}
	value, ok := col.field(row)
	return value, ok, nil
}

// FetchColumn implements League CSV fetchColumn, skipping missing cells.
func (t tableOps) FetchColumn(col ColumnRef) iter.Seq2[string, error] {
	return func(yield func(string, error) bool) {
		header, err := t.data.Header()
		if err == nil {
			err = col.validate(header)
		}
		if err != nil {
			yield("", err)
			return
		}
		for row, err := range t.data.Records() {
			if err != nil {
				yield("", err)
				return
			}
			if value, ok := col.field(row); ok && !yield(value, nil) {
				return
			}
		}
	}
}

// Pair represents a League CSV fetchPairs key and nullable value.
type Pair struct {
	// Key is the source key column value.
	Key string
	// Value is nil when the value column is missing.
	Value *string
}

// FetchPairs implements League CSV fetchPairs.
func (t tableOps) FetchPairs(key, value ColumnRef) iter.Seq2[Pair, error] {
	return func(yield func(Pair, error) bool) {
		header, err := t.data.Header()
		if err == nil {
			err = key.validate(header)
		}
		if err == nil {
			err = value.validate(header)
		}
		if err != nil {
			yield(Pair{}, err)
			return
		}
		for row, err := range t.data.Records() {
			if err != nil {
				yield(Pair{}, err)
				return
			}
			if k, ok := key.field(row); ok {
				pair := Pair{Key: k}
				if v, ok := value.field(row); ok {
					pair.Value = &v
				}
				if !yield(pair, nil) {
					return
				}
			}
		}
	}
}

// Each implements League CSV each and stops when the callback returns false.
func (t tableOps) Each(fn Predicate) (bool, error) {
	for row, err := range t.data.Records() {
		if err != nil {
			return false, err
		}
		if !fn(row) {
			return false, nil
		}
	}
	return true, nil
}

// Exists implements League CSV exists.
func (t tableOps) Exists(fn Predicate) (bool, error) {
	all, err := t.Each(func(row Record) bool { return !fn(row) })
	return !all && err == nil, err
}

// ChunkBy implements League CSV chunkBy. Offsets restart at 0 in each chunk.
func (t tableOps) ChunkBy(size int) iter.Seq2[[]Record, error] {
	return func(yield func([]Record, error) bool) {
		if size < 1 {
			yield(nil, invalid("record chunk size must be positive"))
			return
		}
		limits := dataLimits(t.data)
		remaining := budget(limits)
		var chunk []Record
		for row, err := range t.data.Records() {
			if err == nil {
				err = accountRecord(&remaining, row)
			}
			if err != nil {
				yield(nil, err)
				return
			}
			row.Offset = len(chunk)
			chunk = append(chunk, row)
			if len(chunk) == size {
				if !yield(chunk, nil) {
					return
				}
				chunk, remaining = nil, budget(limits)
			}
		}
		if len(chunk) > 0 {
			yield(chunk, nil)
		}
	}
}

// MapHeader implements League CSV mapHeader.
func (t tableOps) MapHeader(header []string) (*ResultSet, error) {
	return (Statement{}).Process(t.data, header...)
}

// Filter implements League CSV filter.
func (t tableOps) Filter(fn Predicate) (*ResultSet, error) {
	return (Statement{}).Where(fn).Process(t.data)
}

// Slice implements League CSV slice. A length of -1 includes the remaining rows.
func (t tableOps) Slice(offset, length int) (*ResultSet, error) {
	return (Statement{}).Offset(offset).Limit(length).Process(t.data)
}

// Sorted implements League CSV sorted.
func (t tableOps) Sorted(order Sort) (*ResultSet, error) {
	return (Statement{}).OrderBy(order).Process(t.data)
}

// Select implements League CSV select.
func (t tableOps) Select(cols ...ColumnRef) (*ResultSet, error) {
	return (Statement{}).Select(cols...).Process(t.data)
}

// SelectAllExcept implements League CSV selectAllExcept.
func (t tableOps) SelectAllExcept(cols ...ColumnRef) (*ResultSet, error) {
	return (Statement{}).SelectAllExcept(cols...).Process(t.data)
}

// Matching implements League CSV matching.
func (t tableOps) Matching(expression string) ([]*ResultSet, error) {
	return (FragmentFinder{}).FindAll(expression, t.data)
}

// MatchingFirst implements League CSV matchingFirst.
func (t tableOps) MatchingFirst(expression string) (*ResultSet, error) {
	return (FragmentFinder{}).FindFirst(expression, t.data)
}

// MatchingFirstOrFail implements League CSV matchingFirstOrFail.
func (t tableOps) MatchingFirstOrFail(expression string) (*ResultSet, error) {
	return (FragmentFinder{}).FindFirstOrFail(expression, t.data)
}

// DecodeRecords implements League CSV getRecordsAsObject for structs with csv tags, for example csv:"name".
func DecodeRecords[T any](td TabularData, header ...string) iter.Seq2[T, error] {
	return func(yield func(T, error) bool) {
		var zero T
		typ := reflect.TypeFor[T]()
		if typ.Kind() != reflect.Struct {
			yield(zero, invalid("decode destination must be a struct"))
			return
		}
		for row, err := range td.Records(header...) {
			if err != nil {
				yield(zero, err)
				return
			}
			var result T
			value := reflect.ValueOf(&result).Elem()
			for i := range typ.NumField() {
				field := typ.Field(i)
				if !field.IsExported() {
					continue
				}
				name, _, _ := strings.Cut(field.Tag.Get("csv"), ",")
				if name == "-" {
					continue
				}
				if name == "" {
					name = field.Name
				}
				cell, ok := row.Field(name)
				if !ok {
					continue
				}
				if err := decodeField(value.Field(i), cell); err != nil {
					yield(zero, fmt.Errorf("csv: row %d field %q: %w", row.Offset, name, err))
					return
				}
			}
			if !yield(result, nil) {
				return
			}
		}
	}
}

func decodeField(out reflect.Value, value string) error {
	for out.Kind() == reflect.Pointer {
		out.Set(reflect.New(out.Type().Elem()))
		out = out.Elem()
	}
	if decoder, ok := out.Addr().Interface().(encoding.TextUnmarshaler); ok {
		return decoder.UnmarshalText([]byte(value))
	}
	switch out.Kind() {
	case reflect.String:
		out.SetString(value)
	case reflect.Bool:
		b, err := strconv.ParseBool(value)
		if err != nil {
			return err
		}
		out.SetBool(b)
	case reflect.Int, reflect.Int8, reflect.Int16, reflect.Int32, reflect.Int64:
		n, err := strconv.ParseInt(value, 10, out.Type().Bits())
		if err != nil {
			return err
		}
		out.SetInt(n)
	case reflect.Uint, reflect.Uint8, reflect.Uint16, reflect.Uint32, reflect.Uint64:
		n, err := strconv.ParseUint(value, 10, out.Type().Bits())
		if err != nil {
			return err
		}
		out.SetUint(n)
	case reflect.Float32, reflect.Float64:
		n, err := strconv.ParseFloat(value, out.Type().Bits())
		if err != nil {
			return err
		}
		out.SetFloat(n)
	default:
		return invalid("unsupported decode field type " + out.Type().String())
	}
	return nil
}

var (
	_ TabularData = (*Reader)(nil)
	_ TabularData = (*ResultSet)(nil)
	_ TabularData = (*Buffer)(nil)
)
