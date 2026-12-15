package csv_test

import (
	"bytes"
	"encoding/base64"
	"encoding/json"
	"encoding/xml"
	"errors"
	"fmt"
	"iter"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"
	"unicode/utf8"

	"github.com/bowerbird-si/laravel-go-csv"
)

type fixtureObject = map[string]any

type fixtureCase struct {
	t     *testing.T
	id    string
	input map[string]json.RawMessage
}

func fixtureValue[T any](c fixtureCase, key string, fallback T) T {
	raw, ok := c.input[key]
	if !ok {
		return fallback
	}
	var value T
	if err := json.Unmarshal(raw, &value); err != nil {
		c.t.Fatalf("%s: decode %s: %v", c.id, key, err)
	}
	return value
}

func (c fixtureCase) text(key string) string      { return fixtureValue(c, key, "") }
func (c fixtureCase) flag(key string) bool        { return fixtureValue(c, key, false) }
func (c fixtureCase) strings(key string) []string { return fixtureValue(c, key, []string(nil)) }

func (c fixtureCase) rawInput() string {
	if _, ok := c.input["input_b64"]; ok {
		return c.decodeBase64("input_b64", c.text("input_b64"))
	}
	return c.text("input")
}

func (c fixtureCase) decodeBase64(label, encoded string) string {
	data, err := base64.StdEncoding.DecodeString(encoded)
	if err != nil {
		c.t.Fatalf("%s: decode %s as base64: %v", c.id, label, err)
	}
	return string(data)
}

func fixtureDocument(t *testing.T, folder, group string) map[string]map[string]json.RawMessage {
	t.Helper()
	path := filepath.Join("testdata", folder, group+".json")
	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("%s: %v", group, err)
	}
	var doc struct{ Cases []map[string]json.RawMessage }
	if err := json.Unmarshal(raw, &doc); err != nil {
		t.Fatalf("%s: decode %s: %v", group, path, err)
	}
	result := make(map[string]map[string]json.RawMessage, len(doc.Cases))
	for _, row := range doc.Cases {
		var id string
		if err := json.Unmarshal(row["id"], &id); err != nil || id == "" {
			t.Fatalf("%s: invalid fixture ID %s in %s", group, row["id"], path)
		}
		if _, exists := result[id]; exists {
			t.Fatalf("%s: duplicate fixture ID in %s", id, path)
		}
		result[id] = row
	}
	return result
}

// runFixtures pairs the two documents by ID. With no selection it runs the
// whole group and checks both directions for missing cases.
func runFixtures(t *testing.T, group string, ids ...string) int {
	t.Helper()
	inputs := fixtureDocument(t, "cases", group)
	fixtures := fixtureDocument(t, "conformance", group)
	if len(ids) == 0 {
		for id := range inputs {
			if _, ok := fixtures[id]; !ok {
				t.Errorf("%s: missing PHP output in %s", id, group)
			}
		}
		for id := range fixtures {
			ids = append(ids, id)
		}
		slices.Sort(ids)
	}
	for _, id := range ids {
		t.Run(id, func(t *testing.T) {
			input, inOK := inputs[id]
			expected, outOK := fixtures[id]["out"]
			if !inOK || !outOK {
				t.Fatalf("%s: missing input or output in %s", id, group)
			}
			c := fixtureCase{t: t, id: id, input: input}
			actual, err := runFixture(c)
			if err != nil {
				checkFixtureError(c, expected, err)
				return
			}
			// Compare canonical JSON so object order and JSON escape spelling
			// do not obscure a mismatch. Ordered fields are arrays.
			var expectedValue any
			decoder := json.NewDecoder(bytes.NewReader(expected))
			decoder.UseNumber()
			if err := decoder.Decode(&expectedValue); err != nil {
				t.Fatalf("%s: decode PHP output: %v", id, err)
			}
			want, err := json.Marshal(expectedValue)
			if err != nil {
				t.Fatalf("%s: encode PHP output: %v", id, err)
			}
			got, err := json.Marshal(actual)
			if err != nil || !bytes.Equal(got, want) {
				t.Errorf("%s: Go %s, error %v\nPHP %s", id, got, err, want)
			}
		})
	}
	return len(ids)
}

func TestConformanceCoversAll118Fixtures(t *testing.T) {
	paths, err := filepath.Glob("testdata/conformance/*.json")
	if err != nil {
		t.Fatal(err)
	}
	if len(paths) != 6 {
		t.Fatalf("conformance: got %d fixture files, want 6", len(paths))
	}
	var count int
	for _, path := range paths {
		group := strings.TrimSuffix(filepath.Base(path), ".json")
		t.Run(group, func(t *testing.T) { count += runFixtures(t, group) })
	}
	if count != 118 {
		t.Fatalf("conformance: ran %d fixture IDs, want 118", count)
	}
}

func runFixture(c fixtureCase) (fixtureObject, error) {
	switch c.text("fn") {
	case "reader.records", "reader.accessors", "reader.transform", "reader.to_string", "info.delimiter_stats":
		return readerFixture(c)
	case "writer.write":
		return writerFixture(c)
	case "escape_formula.escape", "escape_formula.unescape":
		return formulaFixture(c)
	case "bom.detect", "bom.encoding":
		return bomFixture(c)
	case "charset.convert", "swap_delimiter.read":
		return filterFixture(c)
	case "statement.process", "comparison.from_operator":
		return statementFixture(c)
	case "http_headers.download":
		return headersFixture(c)
	case "fragment.find":
		return fragmentFixture(c)
	case "html.convert", "json.convert", "xml.convert":
		return converterFixture(c)
	case "buffer.ops":
		return bufferFixture(c)
	default:
		return nil, fmt.Errorf("unknown fixture function %q", c.text("fn"))
	}
}

type fixtureControls interface {
	SetDelimiter(string) error
	SetEnclosure(string) error
	SetEscape(string) error
	SetOutputBOM(csv.BOM) error
}

func applyFixtureControls(c fixtureCase, target fixtureControls) error {
	for _, control := range []struct {
		key string
		set func(string) error
	}{
		{"delimiter", target.SetDelimiter}, {"enclosure", target.SetEnclosure}, {"escape", target.SetEscape},
	} {
		if _, ok := c.input[control.key]; ok {
			if err := control.set(c.text(control.key)); err != nil {
				return err
			}
		}
	}
	if encoding := c.text("output_bom"); encoding != "" {
		bom, err := csv.BOMFromEncoding(encoding)
		if err != nil {
			return err
		}
		return target.SetOutputBOM(bom)
	}
	return nil
}

func fixtureReader(c fixtureCase, input string) (*csv.Reader, error) {
	r, err := csv.NewReaderFromString(input)
	if err != nil {
		return nil, err
	}
	if err := applyFixtureControls(c, r); err != nil {
		return nil, err
	}
	if offset := fixtureValue(c, "header_offset", (*int)(nil)); offset != nil {
		if err := r.SetHeaderOffset(*offset); err != nil {
			return nil, err
		}
	}
	if c.flag("include_empty_records") {
		r.IncludeEmptyRecords()
	}
	if c.flag("include_input_bom") {
		r.IncludeInputBOM()
	}
	return r, nil
}

func listFixtureRecords(records iter.Seq2[csv.Record, error]) ([]fixtureObject, error) {
	result := []fixtureObject{}
	for row, err := range records {
		if err != nil {
			return nil, err
		}
		result = append(result, fixtureRecord(row))
	}
	return result, nil
}

func fixtureRecord(row csv.Record) fixtureObject {
	out := fixtureObject{"offset": row.Offset}
	width := len(row.Fields)
	if len(row.Header) > 0 {
		width = len(row.Header)
	}
	fields := make([]any, width)
	isList := true
	for i := range width {
		key, _ := row.ColumnKey(i)
		if key != strconv.Itoa(i) {
			isList = false
			break
		}
	}
	for i := range width {
		if value, ok := row.FieldAt(i); ok {
			fields[i] = value
		}
		if !isList {
			key, _ := row.ColumnKey(i)
			fields[i] = []any{key, fields[i]}
		}
	}
	if isList {
		out["fields"] = fields
	} else {
		out["fields_assoc"] = fields
	}
	return out
}

func fixtureTable(table csv.TabularData, headerOverride ...string) (fixtureObject, error) {
	header, err := table.Header()
	if err != nil {
		return nil, err
	}
	records, err := listFixtureRecords(table.Records(headerOverride...))
	if err != nil {
		return nil, err
	}
	return fixtureObject{"header": append([]string{}, header...), "records": records}, nil
}

func readerFixture(c fixtureCase) (fixtureObject, error) {
	r, err := fixtureReader(c, c.rawInput())
	if err != nil {
		return nil, err
	}
	switch c.text("fn") {
	case "reader.records":
		out, err := fixtureTable(r, c.strings("custom_header")...)
		if err != nil {
			return nil, err
		}
		out["count"], err = r.Count()
		if err != nil {
			return nil, err
		}
		bom, err := r.InputBOM()
		out["input_bom_b64"] = encodeFixtureBytes(string(bom))
		return out, err
	case "reader.to_string":
		raw, err := r.ToString()
		if err != nil {
			return nil, err
		}
		chunks := []string{}
		if size := fixtureValue(c, "chunk_size", (*int)(nil)); size != nil {
			for chunk, err := range r.Chunk(*size) {
				if err != nil {
					return nil, err
				}
				chunks = append(chunks, encodeFixtureBytes(string(chunk)))
			}
		}
		bom, err := r.InputBOM()
		return fixtureObject{
			"output_b64": encodeFixtureBytes(raw), "chunks_b64": chunks,
			"input_bom_b64": encodeFixtureBytes(string(bom)), "output_bom_b64": encodeFixtureBytes(string(r.OutputBOM())),
		}, err
	case "reader.accessors":
		return accessorFixture(c, r)
	case "reader.transform":
		return transformFixture(c, r)
	default:
		stats, err := csv.DelimiterStats(r, c.strings("delimiters"), fixtureValue(c, "limit", 1))
		return fixtureObject{"stats": stats}, err
	}
}

func encodeFixtureBytes(data string) string { return base64.StdEncoding.EncodeToString([]byte(data)) }

func fixtureColumn(c fixtureCase, value any) csv.ColumnRef {
	switch value := value.(type) {
	case string:
		return csv.ColName(value)
	case float64:
		return csv.ColIndex(int(value))
	}
	c.t.Fatalf("%s: invalid column reference %v", c.id, value)
	return csv.ColumnRef{}
}

func fixtureColumns(c fixtureCase, key string) []csv.ColumnRef {
	var cols []csv.ColumnRef
	for _, col := range fixtureValue(c, key, []any(nil)) {
		cols = append(cols, fixtureColumn(c, col))
	}
	return cols
}

func accessorFixture(c fixtureCase, r *csv.Reader) (fixtureObject, error) {
	switch op := c.text("op"); op {
	case "first", "last", "nth":
		var rows interface {
			First() (csv.Record, error)
			Last() (csv.Record, error)
			Nth(int) (csv.Record, error)
		} = r
		if header := c.strings("custom_header"); len(header) > 0 {
			mapped, err := r.MapHeader(header)
			if err != nil {
				return nil, err
			}
			rows = mapped
		}
		var row csv.Record
		var err error
		switch op {
		case "first":
			row, err = rows.First()
		case "last":
			row, err = rows.Last()
		default:
			row, err = rows.Nth(fixtureValue(c, "nth", 0))
		}
		if len(row.Header) == 0 {
			return fixtureObject{"record": fixtureRecord(row)["fields"]}, err
		}
		return fixtureObject{"record": row.NullableMap()}, err
	case "value":
		value, ok, err := r.Value(fixtureColumn(c, fixtureValue[any](c, "column", float64(0))))
		if !ok {
			return fixtureObject{"value": nil}, err
		}
		return fixtureObject{"value": value}, err
	case "count":
		count, err := r.Count()
		return fixtureObject{"count": count}, err
	case "fetch_column":
		return fetchColumnFixture(c, r)
	case "fetch_pairs":
		key := fixtureColumn(c, fixtureValue[any](c, "key_column", float64(0)))
		value := fixtureColumn(c, fixtureValue[any](c, "value_column", float64(1)))
		pairs := [][2]any{}
		for pair, err := range r.FetchPairs(key, value) {
			if err != nil {
				return nil, err
			}
			pairs = append(pairs, [2]any{pair.Key, pair.Value})
		}
		return fixtureObject{"pairs": pairs}, nil
	case "chunk_by":
		chunks := [][]fixtureObject{}
		for rows, err := range r.ChunkBy(fixtureValue(c, "chunk_size", 0)) {
			if err != nil {
				return nil, err
			}
			chunk := make([]fixtureObject, len(rows))
			for i, row := range rows {
				chunk[i] = fixtureRecord(row)
			}
			chunks = append(chunks, chunk)
		}
		return fixtureObject{"chunks": chunks}, nil
	default:
		return nil, fmt.Errorf("unknown accessor %q", op)
	}
}

func fetchColumnFixture(c fixtureCase, r *csv.Reader) (fixtureObject, error) {
	value := fixtureValue[any](c, "column", float64(0))
	column := fixtureColumn(c, value)
	var offsets []int
	// Go's column iterator returns values. Match them with the keys of
	// the source rows whose fields are present.
	for row, err := range r.Records() {
		if err != nil {
			return nil, err
		}
		var present bool
		if name, ok := value.(string); ok {
			_, present = row.Field(name)
		} else {
			_, present = row.FieldAt(int(value.(float64)))
		}
		if present {
			offsets = append(offsets, row.Offset)
		}
	}
	result := [][2]any{}
	for cell, err := range r.FetchColumn(column) {
		if err != nil {
			return nil, err
		}
		if len(result) == len(offsets) {
			return nil, errors.New("FetchColumn returned more cells than source rows with a value")
		}
		result = append(result, [2]any{offsets[len(result)], cell})
	}
	return fixtureObject{"values": result}, nil
}

func transformFixture(c fixtureCase, r *csv.Reader) (fixtureObject, error) {
	var result *csv.ResultSet
	var err error
	switch op := c.text("op"); op {
	case "map_header":
		result, err = r.MapHeader(c.strings("headers"))
	case "select":
		result, err = r.Select(fixtureColumns(c, "columns")...)
	case "select_all_except":
		result, err = r.SelectAllExcept(fixtureColumns(c, "columns")...)
	case "slice":
		result, err = r.Slice(fixtureValue(c, "offset", 0), fixtureValue(c, "length", -1))
	default:
		return nil, fmt.Errorf("unknown transform %q", op)
	}
	if err != nil {
		return nil, err
	}
	return fixtureTable(result)
}

func addFixtureConsistency(c fixtureCase, target interface{ AddValidator(csv.Validator, string) }) error {
	if count := fixtureValue(c, "column_consistency", (*int)(nil)); count != nil {
		consistent, err := csv.NewColumnConsistency(*count)
		if err != nil {
			return err
		}
		target.AddValidator(consistent.Validate, "column_consistency")
	}
	return nil
}

func writerFixture(c fixtureCase) (fixtureObject, error) {
	w := csv.NewBufferWriter()
	if err := applyFixtureControls(c, w); err != nil {
		return nil, err
	}
	quoting, ok := map[string]csv.Quoting{
		"": csv.QuotingMinimal, "minimal": csv.QuotingMinimal, "all": csv.QuotingAll,
		"none": csv.QuotingNone, "non_numeric": csv.QuotingNonNumeric, "escape_only": csv.QuotingEscapeOnly,
	}[c.text("quoting")]
	if !ok {
		return nil, fmt.Errorf("unknown quoting mode %q", c.text("quoting"))
	}
	if err := w.SetQuoting(quoting); err != nil {
		return nil, err
	}
	w.SetEndOfLine(fixtureValue(c, "end_of_line", "\n"))
	if err := w.SetFlushThreshold(fixtureValue(c, "flush_threshold", (*int)(nil))); err != nil {
		return nil, err
	}
	if err := addFixtureConsistency(c, w); err != nil {
		return nil, err
	}
	if c.flag("trim_formatter") {
		w.AddFormatter(func(row []string) []string {
			for i := range row {
				row[i] = strings.Trim(row[i], " \t\n\r\x00\v")
			}
			return row
		})
	}
	if c.flag("escape_formula") {
		f, err := csv.NewEscapeFormula(fixtureValue(c, "escape_formula_char", "'"), c.strings("escape_formula_special")...)
		if err != nil {
			return nil, err
		}
		w.AddFormatter(f.EscapeRecord)
	}
	var records [][]string
	for _, row := range fixtureValue(c, "records", [][]any(nil)) {
		fields, err := csv.TypeFormatter(row)
		if err != nil {
			return nil, err
		}
		records = append(records, fields)
	}
	count, err := w.InsertAll(records)
	if err != nil {
		return nil, err
	}
	raw, err := w.ToString()
	var output any
	if utf8.ValidString(raw) {
		output = raw
	}
	return fixtureObject{"bytes": count, "output": output, "output_b64": encodeFixtureBytes(raw)}, err
}

func formulaFixture(c fixtureCase) (fixtureObject, error) {
	var f csv.EscapeFormula
	_, customized := c.input["escape"]
	if customized || len(c.strings("special_chars")) > 0 {
		var err error
		f, err = csv.NewEscapeFormula(fixtureValue(c, "escape", "'"), c.strings("special_chars")...)
		if err != nil {
			return nil, err
		}
	}
	transform := f.EscapeRecord
	if c.text("fn") == "escape_formula.unescape" {
		transform = f.UnescapeRecord
	}
	return fixtureObject{
		"escape": f.Escape(), "special_chars": f.SpecialCharacters(), "record": transform(c.strings("record")),
	}, nil
}

func bomFixture(c fixtureCase) (fixtureObject, error) {
	detect := c.text("fn") == "bom.detect"
	var bom csv.BOM
	if detect {
		bom, _ = csv.TryBOMFromSequence(c.rawInput())
	} else {
		bom, _ = csv.TryBOMFromEncoding(c.text("encoding"))
	}
	out := fixtureObject{"bom": nil, "encoding": nil, "length": nil}
	if detect {
		out["is_utf8"], out["is_utf16"], out["is_utf32"] = nil, nil, nil
	} else {
		out["bytes_b64"] = nil
	}
	if bom == csv.BOMNone {
		return out, nil
	}
	names := map[csv.BOM]string{
		csv.BOMUTF8: "Utf8", csv.BOMUTF16BE: "Utf16Be", csv.BOMUTF16LE: "Utf16Le",
		csv.BOMUTF32BE: "Utf32Be", csv.BOMUTF32LE: "Utf32Le",
	}
	out["bom"], out["encoding"], out["length"] = names[bom], bom.Encoding(), bom.Length()
	if detect {
		out["is_utf8"], out["is_utf16"], out["is_utf32"] = bom.IsUTF8(), bom.IsUTF16(), bom.IsUTF32()
	} else {
		out["bytes_b64"] = encodeFixtureBytes(string(bom.Bytes()))
	}
	return out, nil
}

func filterFixture(c fixtureCase) (fixtureObject, error) {
	input := c.rawInput()
	if c.text("fn") == "swap_delimiter.read" {
		swap, err := csv.NewSwapDelimiter(c.text("input_delimiter"), fixtureValue(c, "delimiter", ","))
		if err != nil {
			return nil, err
		}
		r, err := csv.NewStreamReader(swap.NewReader(strings.NewReader(input)), csv.WithDelimiter(fixtureValue(c, "delimiter", ",")))
		if err != nil {
			return nil, err
		}
		records, err := listFixtureRecords(r.Records())
		return fixtureObject{"records": records}, err
	}
	convert, err := csv.NewCharsetConverter(c.text("input_encoding"), c.text("output_encoding"))
	if err != nil {
		return nil, err
	}
	if c.flag("stream_mode") {
		if c.flag("skip_bom_filter") {
			convert = convert.SkipBOM()
		}
		r, err := csv.NewStreamReader(convert.NewReader(strings.NewReader(input)))
		if err != nil {
			return nil, err
		}
		if offset := fixtureValue(c, "header_offset", (*int)(nil)); offset != nil {
			if err := r.SetHeaderOffset(*offset); err != nil {
				return nil, err
			}
		}
		return fixtureTable(r)
	}
	result := [][]string{}
	for _, record := range fixtureValue(c, "records", [][]json.RawMessage(nil)) {
		fields := make([]string, len(record))
		for i, cell := range record {
			if err := json.Unmarshal(cell, &fields[i]); err != nil {
				var binary struct{ B64 *string }
				if err := json.Unmarshal(cell, &binary); err != nil || binary.B64 == nil {
					return nil, fmt.Errorf("invalid transcode cell %s", cell)
				}
				fields[i] = c.decodeBase64("transcode cell", *binary.B64)
			}
		}
		fields = convert.ConvertRecord(fields)
		for i := range fields {
			fields[i] = encodeFixtureBytes(fields[i])
		}
		result = append(result, fields)
	}
	return fixtureObject{"records_b64": result}, nil
}

type fixtureCondition struct {
	Join, Kind, Operator         string
	Column, First, Second, Value any
}

func applyFixtureCondition(c fixtureCase, s csv.Statement, cond fixtureCondition) (csv.Statement, error) {
	join := cond.Join
	if join == "" {
		join = "and"
	}
	switch cond.Kind {
	case "", "column":
		col := fixtureColumn(c, cond.Column)
		switch join {
		case "and":
			return s.AndWhere(col, cond.Operator, cond.Value), nil
		case "or":
			return s.OrWhere(col, cond.Operator, cond.Value), nil
		case "not":
			return s.WhereNot(col, cond.Operator, cond.Value), nil
		case "xor":
			return s.XorWhere(col, cond.Operator, cond.Value), nil
		}
	case "two_columns":
		first, second := fixtureColumn(c, cond.First), fixtureColumn(c, cond.Second)
		switch join {
		case "and":
			return s.AndWhereColumn(first, cond.Operator, second), nil
		case "or":
			return s.OrWhereColumn(first, cond.Operator, second), nil
		case "not":
			return s.WhereNotColumn(first, cond.Operator, second), nil
		case "xor":
			return s.XorWhereColumn(first, cond.Operator, second), nil
		}
	case "offset":
		switch join {
		case "and":
			return s.AndWhereOffset(cond.Operator, cond.Value), nil
		case "or":
			return s.OrWhereOffset(cond.Operator, cond.Value), nil
		case "not":
			return s.WhereNotOffset(cond.Operator, cond.Value), nil
		case "xor":
			return s.XorWhereOffset(cond.Operator, cond.Value), nil
		}
	}
	return s, fmt.Errorf("unknown statement condition %q, join %q", cond.Kind, join)
}

func statementFixture(c fixtureCase) (fixtureObject, error) {
	if c.text("fn") == "comparison.from_operator" {
		op, ok := csv.TryComparisonFromOperator(c.text("operator"))
		if !ok {
			return fixtureObject{"matched": nil, "value": nil}, nil
		}
		names := map[csv.Comparison]string{
			csv.ComparisonEquals: "Equals", csv.ComparisonNotEquals: "NotEquals",
			csv.ComparisonGreaterThan: "GreaterThan", csv.ComparisonGreaterThanOrEqual: "GreaterThanOrEqual",
			csv.ComparisonLesserThan: "LesserThan", csv.ComparisonLesserThanOrEqual: "LesserThanOrEqual",
			csv.ComparisonBetween: "Between", csv.ComparisonNotBetween: "NotBetween",
			csv.ComparisonRegexp: "Regexp", csv.ComparisonNotRegexp: "NotRegexp",
			csv.ComparisonIn: "In", csv.ComparisonNotIn: "NotIn",
			csv.ComparisonContains: "Contains", csv.ComparisonNotContain: "NotContain",
			csv.ComparisonStartsWith: "StartsWith", csv.ComparisonEndsWith: "EndsWith",
		}
		return fixtureObject{"matched": names[op], "value": op}, nil
	}
	r, err := fixtureReader(c, c.rawInput())
	if err != nil {
		return nil, err
	}
	s := csv.NewStatement()
	for _, cond := range fixtureValue(c, "where", []fixtureCondition(nil)) {
		s, err = applyFixtureCondition(c, s, cond)
		if err != nil {
			return nil, err
		}
	}
	type order struct {
		Column    any
		Direction string
	}
	for _, order := range fixtureValue(c, "order_by", []order(nil)) {
		col := fixtureColumn(c, order.Column)
		switch order.Direction {
		case "", "asc":
			s = s.OrderByAsc(col)
		case "desc":
			s = s.OrderByDesc(col)
		default:
			return nil, fmt.Errorf("unknown order direction %q", order.Direction)
		}
	}
	s = s.Offset(fixtureValue(c, "offset", 0)).Limit(fixtureValue(c, "limit", -1))
	if columns := fixtureColumns(c, "select"); len(columns) > 0 {
		s = s.Select(columns...)
	}
	if columns := fixtureColumns(c, "select_all_except"); len(columns) > 0 {
		s = s.SelectAllExcept(columns...)
	}
	result, err := s.Process(r, c.strings("custom_header")...)
	if err != nil {
		return nil, err
	}
	out, err := fixtureTable(result)
	if err != nil {
		return nil, err
	}
	out["count"], err = result.Count()
	return out, err
}

func headersFixture(c fixtureCase) (fixtureObject, error) {
	headers, err := csv.DownloadHeaders(c.text("filename"), c.text("content_type"))
	if err != nil {
		return nil, err
	}
	if len(headers) == 0 {
		return fixtureObject{"headers": []string{}}, nil
	}
	out := fixtureObject{}
	for key, values := range headers {
		if len(values) != 1 {
			return nil, fmt.Errorf("expected a single %s header, got %q", http.CanonicalHeaderKey(key), values)
		}
		out[strings.ToLower(key)] = values[0]
	}
	return fixtureObject{"headers": out}, nil
}

func fragmentFixture(c fixtureCase) (fixtureObject, error) {
	r, err := fixtureReader(c, c.rawInput())
	if err != nil {
		return nil, err
	}
	finder := csv.FragmentFinder{}
	expression := c.text("expression")
	switch mode := fixtureValue(c, "mode", "all"); mode {
	case "first":
		result, err := finder.FindFirst(expression, r)
		if result == nil || err != nil {
			return fixtureObject{"found": nil}, err
		}
		rows, err := listFixtureRecords(result.Records())
		return fixtureObject{"found": rows}, err
	case "first_or_fail":
		result, err := finder.FindFirstOrFail(expression, r)
		if err != nil {
			return nil, err
		}
		rows, err := listFixtureRecords(result.Records())
		return fixtureObject{"found": rows}, err
	case "all":
		fragments, err := finder.FindAll(expression, r)
		if err != nil {
			return nil, err
		}
		tables := make([]fixtureObject, 0, len(fragments))
		for _, fragment := range fragments {
			table, err := fixtureTable(fragment)
			if err != nil {
				return nil, err
			}
			tables = append(tables, table)
		}
		return fixtureObject{"fragments": tables}, nil
	default:
		return nil, fmt.Errorf("unknown fragment mode %q", mode)
	}
}

func converterFixture(c fixtureCase) (fixtureObject, error) {
	r, err := fixtureReader(c, c.rawInput())
	if err != nil {
		return nil, err
	}
	switch c.text("fn") {
	case "html.convert":
		var h csv.HTMLConverter
		if _, hasClass := c.input["table_class"]; hasClass || c.text("table_id") != "" {
			h, err = h.Table(fixtureValue(c, "table_class", "table-csv-data"), c.text("table_id"))
			if err != nil {
				return nil, err
			}
		}
		h, err = h.Tr(c.text("tr_attr"))
		if err != nil {
			return nil, err
		}
		h, err = h.Td(c.text("td_attr"))
		if err != nil {
			return nil, err
		}
		out, err := h.Convert(r, c.strings("header_record"), c.strings("footer_record"))
		return fixtureObject{"html": out}, err
	case "json.convert":
		format, ok := map[string]csv.JsonFormat{
			"standard": csv.JsonFormatStandard, "ndjson": csv.JsonFormatNdJson,
			"ndjson_header": csv.JsonFormatNdJsonHeader, "ndjson_header_less": csv.JsonFormatNdJsonHeaderLess,
		}[fixtureValue(c, "format", "standard")]
		if !ok {
			return nil, fmt.Errorf("unknown JSON format %q", c.text("format"))
		}
		j := (csv.JsonConverter{}).Format(format)
		if c.flag("pretty") {
			j, err = j.PrettyPrint(fixtureValue(c, "indent_size", 4))
			if err != nil {
				return nil, err
			}
		}
		out, err := j.Encode(r)
		return fixtureObject{"json": out}, err
	default:
		return xmlFixture(c, r)
	}
}

func xmlFixture(c fixtureCase, r *csv.Reader) (fixtureObject, error) {
	var converter csv.XMLConverter
	var err error
	if root := c.text("root_element"); root != "" {
		converter, err = converter.RootElement(root)
		if err != nil {
			return nil, err
		}
	}
	if row := c.text("record_element"); row != "" {
		converter, err = converter.RecordElement(row, c.text("offset_attr"))
		if err != nil {
			return nil, err
		}
	}
	if _, ok := c.input["field_element"]; ok {
		converter, err = converter.FieldElement(fixtureValue(c, "field_element", (*string)(nil)), c.text("column_attr"))
		if err != nil {
			return nil, err
		}
	}
	if header := c.strings("check_supports_header"); header != nil {
		return fixtureObject{"supports_header": converter.SupportsHeader(header)}, nil
	}
	out, err := converter.Convert(r)
	// The PHP oracle serializes the root element rather than the document.
	root := strings.TrimSuffix(strings.TrimPrefix(out, xml.Header), "\n")
	return fixtureObject{"xml": root}, err
}

func bufferFixture(c fixtureCase) (fixtureObject, error) {
	b, err := csv.NewBuffer(c.strings("header")...)
	if err != nil {
		return nil, err
	}
	if err := addFixtureConsistency(c, b); err != nil {
		return nil, err
	}
	type operation struct {
		Op      string
		Offset  int
		Offsets []int
		Record  []string
		Records [][]string
	}
	for _, op := range fixtureValue(c, "ops", []operation(nil)) {
		switch op.Op {
		case "insert":
			_, err = b.Insert(op.Records...)
		case "update":
			changes := make(map[csv.ColumnRef]string, len(op.Record))
			for i, field := range op.Record {
				changes[csv.ColIndex(i)] = field
			}
			_, err = b.Update(func(row csv.Record) bool { return row.Offset == op.Offset }, changes)
		case "delete":
			b.Delete(func(row csv.Record) bool { return slices.Contains(op.Offsets, row.Offset) })
		case "truncate":
			b.Truncate()
		default:
			return nil, fmt.Errorf("unknown buffer operation %q", op.Op)
		}
		if err != nil {
			return nil, err
		}
	}
	out, err := fixtureTable(b)
	if err != nil {
		return nil, err
	}
	count, err := b.Count()
	out["count"], out["is_empty"] = count, count == 0
	return out, err
}

func checkFixtureError(c fixtureCase, expected json.RawMessage, err error) {
	var want struct{ Error, Message string }
	if decodeErr := json.Unmarshal(expected, &want); decodeErr != nil || want.Error == "" || want.Message == "" {
		c.t.Fatalf("%s: unexpected Go error %v, PHP output %s", c.id, err, expected)
	}
	sentinel := map[string]error{
		"InvalidArgument": csv.ErrInvalidArgument, "InvalidArgumentException": csv.ErrInvalidArgument,
		"SyntaxError": csv.ErrSyntax, "CannotInsertRecord": csv.ErrCannotInsertRecord,
		"FragmentNotFound": csv.ErrFragmentNotFound,
	}[want.Error]
	if sentinel == nil || !errors.Is(err, sentinel) {
		c.t.Fatalf("%s: Go error %v, want equivalent of PHP %s: %s", c.id, err, want.Error, want.Message)
	}
	// The package uses Go sentinels and Go diagnostics. Assert the specific
	// rejection too, since several unrelated errors share the same sentinel.
	details := map[string]string{
		"reader-header-duplicate-error":                   "duplicate column ",
		"reader-header-not-found-error":                   "header offset 5 does not exist",
		"reader-header-negative-offset-error":             "header offset must be nonnegative",
		"reader-invalid-delimiter-error":                  "delimiter must be one byte",
		"reader-invalid-enclosure-error":                  "enclosure must be one byte",
		"writer-quoting-non-numeric-dot-delimiter-error":  "numeric quoting cannot use a dot delimiter or enclosure",
		"writer-quoting-escape-only-empty-escape-error":   "escape-only quoting requires an escape byte",
		"writer-invalid-flush-threshold-error":            "flush threshold must be positive",
		"statement-invalid-offset-error":                  "statement offset must be nonnegative",
		"statement-invalid-limit-error":                   "statement limit must be at least -1",
		"escape-formula-invalid-multi-char-special-error": "formula triggers must be one byte",
		"http-headers-slash-filename-error":               "invalid download filename",
		"http-headers-backslash-filename-error":           "invalid download filename",
		"http-headers-crlf-content-type-error":            "invalid content type",
	}
	if sentinel == csv.ErrCannotInsertRecord {
		var rejected *csv.CannotInsertRecordError
		if !errors.As(err, &rejected) || rejected.Validator != "column_consistency" {
			c.t.Errorf("%s: Go error %v, want column_consistency validator failure", c.id, err)
		}
	} else if detail, ok := details[c.id]; ok {
		if !strings.HasPrefix(err.Error(), sentinel.Error()+": "+detail) {
			c.t.Errorf("%s: Go error %v, want diagnostic %q for PHP %q", c.id, err, detail, want.Message)
		}
	} else if sentinel != csv.ErrFragmentNotFound {
		c.t.Errorf("%s: missing Go diagnostic assertion for PHP %q", c.id, want.Message)
	}
}

func TestConformanceReaderRFC4180(t *testing.T) {
	runFixtures(t, "reader",
		"reader-basic-lf",
		"reader-basic-crlf-no-trailing-newline",
		"reader-quoting-commas-and-doubled-quotes",
		"reader-embedded-newlines-lf-and-crlf",
		"reader-utf8-multibyte-and-emoji",
	)
}

func TestConformanceReaderControls(t *testing.T) {
	runFixtures(t, "reader",
		"reader-custom-delimiter-semicolon",
		"reader-custom-delimiter-tab-and-single-quote-enclosure",
		"reader-escape-backslash-vs-rfc4180-empty",
		"reader-escape-rfc4180-backslash-literal",
		"reader-invalid-delimiter-error",
		"reader-invalid-enclosure-error",
	)
}

func TestConformanceReaderEmptyRecords(t *testing.T) {
	runFixtures(t, "reader",
		"reader-empty-records-skipped-by-default",
		"reader-empty-records-included",
		"reader-empty-fields-and-empty-input",
		"reader-completely-empty-input",
	)
}

func TestConformanceReaderMalformedRows(t *testing.T) {
	runFixtures(t, "reader",
		"reader-malformed-jagged-rows-with-header",
		"reader-malformed-unclosed-quote-at-eof",
		"reader-malformed-stray-quote-in-unquoted-field",
	)
}

func TestConformanceReaderHeaderMapping(t *testing.T) {
	runFixtures(t, "reader",
		"reader-header-offset-nonzero",
		"reader-custom-header-override",
		"reader-header-duplicate-error",
		"reader-header-not-found-error",
		"reader-header-negative-offset-error",
	)
}

func TestConformanceReaderAccessors(t *testing.T) {
	runFixtures(t, "reader",
		"reader-accessor-first",
		"reader-accessor-last",
		"reader-accessor-nth",
		"reader-accessor-nth-out-of-bounds",
		"reader-accessor-value-by-name-and-negative-index",
		"reader-accessor-fetch-column-by-name",
		"reader-accessor-fetch-pairs",
		"reader-accessor-count",
		"reader-accessor-chunk-by",
	)
}

func TestConformanceReaderTransforms(t *testing.T) {
	runFixtures(t, "reader",
		"reader-transform-map-header",
		"reader-transform-select-and-reorder",
		"reader-transform-select-all-except",
		"reader-transform-slice",
	)
}

func TestConformanceReaderChunkAndToString(t *testing.T) {
	runFixtures(t, "bom_charset",
		"reader-output-bom-replaces-input-bom",
	)
}

func TestConformanceWriterInsertAndQuoting(t *testing.T) {
	runFixtures(t, "writer",
		"writer-minimal-default",
		"writer-custom-delimiter-enclosure-crlf",
		"writer-invalid-flush-threshold-error",
		"writer-quoting-all",
		"writer-quoting-none",
		"writer-quoting-non-numeric",
		"writer-quoting-non-numeric-dot-delimiter-error",
		"writer-quoting-escape-only",
		"writer-quoting-escape-only-empty-escape-error",
	)
}

func TestConformanceWriterColumnConsistencyAndFormatters(t *testing.T) {
	runFixtures(t, "writer",
		"writer-column-consistency-auto-pass",
		"writer-column-consistency-auto-fail",
		"writer-column-consistency-fixed-fail",
		"writer-formatter-and-escape-formula",
	)
}

func TestConformanceEscapeFormula(t *testing.T) {
	runFixtures(t, "escape_formula",
		"escape-formula-default-triggers",
		"escape-formula-safe-values-unchanged",
		"escape-formula-leading-escape-char-doubled",
		"escape-formula-unescape-roundtrip",
		"escape-formula-custom-escape-and-special-chars",
		"escape-formula-invalid-multi-char-special-error",
	)
}

func TestConformanceBOMDetectAndEncoding(t *testing.T) {
	runFixtures(t, "bom_charset",
		"bom-detect-utf8",
		"bom-detect-utf16-be",
		"bom-detect-utf16-le",
		"bom-detect-utf32-be",
		"bom-detect-utf32-le-disambiguated-from-utf16-le",
		"bom-detect-none",
		"bom-encoding-utf8-alias",
		"bom-encoding-utf16-default-be",
		"bom-encoding-utf32-le",
		"bom-encoding-unknown",
	)
}

func TestConformanceBOMReaderAndWriter(t *testing.T) {
	runFixtures(t, "bom_charset",
		"reader-utf8-bom-skipped-before-quoted-header",
		"reader-utf8-bom-included-explicitly",
	)
	runFixtures(t, "writer",
		"writer-output-bom-utf8",
	)
}

func TestConformanceInfoDelimiterStats(t *testing.T) {
	runFixtures(t, "bom_charset",
		"info-delimiter-stats-semicolon-wins",
		"info-delimiter-stats-single-column-ignored",
	)
}

func TestConformanceCharsetConverter(t *testing.T) {
	runFixtures(t, "bom_charset",
		"charset-iso8859-1-to-utf8-stream",
		"charset-utf16le-bom-skip-to-utf8-stream",
		"charset-utf16be-bom-skip-to-utf8-stream",
		"charset-utf32le-bom-skip-to-utf8-stream",
		"charset-utf32be-bom-skip-to-utf8-stream",
		"charset-record-convert-utf8-to-iso8859-1",
	)
}

func TestConformanceSwapDelimiter(t *testing.T) {
	runFixtures(t, "bom_charset",
		"swap-delimiter-multibyte-read",
	)
}

func TestConformanceStatementQueries(t *testing.T) {
	runFixtures(t, "statement",
		"statement-offset-limit",
		"statement-invalid-offset-error",
		"statement-invalid-limit-error",
		"statement-where-equals-and-not-equals",
		"statement-where-or-and-xor-and-not",
		"statement-where-xor",
		"statement-where-ordering-and-between",
		"statement-where-not-between",
		"statement-where-in-and-not-in",
		"statement-where-string-ops",
		"statement-where-regexp-and-not-regexp",
		"statement-where-two-columns",
		"statement-where-offset",
		"comparison-aliases-eq",
		"comparison-aliases-neq",
		"comparison-aliases-not-contain",
		"comparison-aliases-unknown",
		"statement-order-by-multi-column",
		"statement-combined-pipeline",
		"statement-select-all-except",
	)
}

func TestConformanceHTTPDownloadHeaders(t *testing.T) {
	runFixtures(t, "converters_and_fragments",
		"http-headers-ascii-filename",
		"http-headers-utf8-filename",
		"http-headers-quotes-and-percent-filename",
		"http-headers-empty-filename",
		"http-headers-slash-filename-error",
		"http-headers-backslash-filename-error",
		"http-headers-crlf-content-type-error",
	)
}

func TestConformanceFragmentFinder(t *testing.T) {
	runFixtures(t, "converters_and_fragments",
		"fragment-row-range-and-list",
		"fragment-row-open-end",
		"fragment-col-range",
		"fragment-cell-range",
		"fragment-invalid-first-or-fail-error",
	)
}

func TestConformanceHTMLConverter(t *testing.T) {
	runFixtures(t, "converters_and_fragments",
		"html-convert-basic-with-header-footer-and-escaping",
	)
}

func TestConformanceJsonConverter(t *testing.T) {
	runFixtures(t, "converters_and_fragments",
		"json-convert-standard",
		"json-convert-ndjson",
		"json-convert-pretty-indent-2",
	)
}

func TestConformanceXMLConverter(t *testing.T) {
	runFixtures(t, "converters_and_fragments",
		"xml-convert-basic-and-escaping",
		"xml-supports-header-valid",
		"xml-supports-header-invalid",
	)
}

func TestConformanceBuffer(t *testing.T) {
	runFixtures(t, "converters_and_fragments",
		"buffer-insert-update-delete",
	)
}
