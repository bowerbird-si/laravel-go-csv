package csv

import (
	"iter"
	"math"
	"slices"
)

// Buffer implements League CSV Buffer as an in-memory table.
type Buffer struct {
	tableOps
	header     []string
	rows       []Record
	usedBytes  int64
	next       int
	limits     Limits
	formatters []Formatter
	validators []namedValidator
}

// NewBuffer implements League CSV Buffer::__construct.
func NewBuffer(header ...string) (*Buffer, error) {
	if err := validateHeader(header); err != nil {
		return nil, err
	}
	b := &Buffer{header: slices.Clone(header), limits: DefaultLimits()}
	b.tableOps.data = b
	return b, nil
}

// BufferFrom implements League CSV Buffer::from for tabular data.
func BufferFrom(data TabularData) (*Buffer, error) {
	header, err := data.Header()
	if err != nil {
		return nil, err
	}
	b, err := NewBuffer(header...)
	if err != nil {
		return nil, err
	}
	b.limits = dataLimits(data)
	left := b.byteLimit()
	for row, err := range sourceRecords(data, header) {
		if err != nil {
			return nil, err
		}
		row.Header = nil
		if err := accountRecord(&left, row); err != nil {
			return nil, err
		}
		if len(b.rows) >= int(^uint(0)>>1) {
			return nil, limitError("buffered records")
		}
		row.Offset = len(b.rows)
		b.rows = append(b.rows, row.clone())
	}
	b.next = len(b.rows)
	b.usedBytes = b.byteLimit() - left
	return b, nil
}

// Header implements League CSV Buffer::getHeader.
func (b *Buffer) Header() ([]string, error) { return slices.Clone(b.header), nil }

// Records implements League CSV Buffer::getRecords.
func (b *Buffer) Records(header ...string) iter.Seq2[Record, error] {
	if len(header) == 0 {
		header = b.header
	}
	header = slices.Clone(header)
	return func(yield func(Record, error) bool) {
		if err := validateHeader(header); err != nil {
			yield(Record{}, err)
			return
		}
		for _, row := range b.rows {
			if !yield(row.clone().withHeader(slices.Clone(header)), nil) {
				return
			}
		}
	}
}

func (b *Buffer) tableLimits() Limits { return b.limits }

// AddFormatter implements League CSV Buffer::addFormatter.
func (b *Buffer) AddFormatter(formatter Formatter) { b.formatters = append(b.formatters, formatter) }

// AddValidator implements League CSV Buffer::addValidator.
func (b *Buffer) AddValidator(validator Validator, name string) {
	for i := range b.validators {
		if b.validators[i].name == name {
			b.validators[i].validate = validator
			return
		}
	}
	b.validators = append(b.validators, namedValidator{name, validator})
}

func (b *Buffer) validate(fields []string) error {
	for _, validator := range b.validators {
		if !validator.validate(fields) {
			return &CannotInsertRecordError{Validator: validator.name, Record: fields}
		}
	}
	return nil
}

func (b *Buffer) byteLimit() int64 {
	if b.limits.MaxInputBytes > 0 {
		return b.limits.MaxInputBytes
	}
	return math.MaxInt64
}

func bufferRecordBytes(row Record) int64 {
	left := int64(math.MaxInt64)
	_ = accountRecord(&left, row) // A retained row was already charged on insertion.
	return math.MaxInt64 - left
}

// Insert implements League CSV Buffer::insert and applies the batch atomically.
func (b *Buffer) Insert(records ...[]string) (int, error) {
	if len(records) == 0 {
		return 0, &CannotInsertRecordError{Validator: "@buffer_record_validation_on_insert"}
	}
	left := b.byteLimit() - b.usedBytes
	next := b.next
	var rows []Record
	for _, fields := range records {
		if len(b.formatters) > 0 || len(b.validators) > 0 {
			fields = slices.Clone(fields)
		}
		for _, format := range b.formatters {
			fields = format(fields)
		}
		if len(b.header) > 0 && len(b.header) != len(fields) {
			return 0, &CannotInsertRecordError{Validator: "@buffer_record_validation_on_insert", Record: fields}
		}
		if err := b.validate(fields); err != nil {
			return 0, err
		}
		if next == int(^uint(0)>>1) {
			return 0, limitError("record offset")
		}
		row := Record{Offset: next, Fields: fields}
		if err := accountRecord(&left, row); err != nil {
			return 0, err
		}
		row.Fields = slices.Clone(fields)
		rows = append(rows, row)
		next++
	}
	b.rows = append(b.rows, rows...)
	b.next = next
	b.usedBytes = b.byteLimit() - left
	return len(rows), nil
}

// Update implements League CSV Buffer::update with column references.
func (b *Buffer) Update(where Predicate, fields map[ColumnRef]string) (int, error) {
	type edit struct {
		column ColumnRef
		value  string
	}
	edits := make([]edit, 0, len(fields))
	for column, value := range fields {
		if err := column.validate(b.header); err != nil {
			return 0, err
		}
		if len(b.header) > 0 {
			column = ColIndex(column.at(b.header, len(b.header)))
		}
		edits = append(edits, edit{column, value})
	}

	// Set aside the storage of rows being replaced before charging the new
	// rows. A batch can grow individual rows while shrinking the buffer.
	left := b.byteLimit() - b.usedBytes
	var matches []int
	for i, row := range b.rows {
		if where(row.clone().withHeader(slices.Clone(b.header))) {
			left += bufferRecordBytes(row)
			matches = append(matches, i)
		}
	}

	var updates []Record
	replacements := make(map[int]string, len(edits))
	for _, i := range matches {
		clear(replacements)
		row := b.rows[i]
		oldWidth := len(row.Fields)
		columnCount := max(oldWidth, len(b.header))
		width, missing := oldWidth, len(row.missing)
		for _, edit := range edits {
			index := edit.column.at(b.header, columnCount)
			if index < 0 || index >= columnCount {
				return 0, invalid("unknown update column")
			}
			replacements[index] = edit.value
			width = max(width, index+1)
		}
		if len(b.validators) > 0 {
			width = columnCount
		}
		if width > oldWidth {
			missing = max(missing, width-1)
			if _, present := replacements[width-1]; !present {
				missing = width
			}
		}

		available := left
		if err := accountRecordLayout(&left, width, 0, missing, len(row.columnIndices)); err != nil {
			return 0, err
		}
		for j := range width {
			value, replaced := replacements[j]
			if !replaced && j < oldWidth {
				value = row.Fields[j]
			}
			if err := accountBytes(&left, int64(len(value)), "buffered records"); err != nil {
				return 0, err
			}
		}

		values, absent := make([]string, width), make([]bool, missing)
		copy(values, row.Fields)
		copy(absent, row.missing)
		for j := oldWidth; j < len(absent); j++ {
			absent[j] = true
		}
		for j, value := range replacements {
			values[j] = value
			if j < len(absent) {
				absent[j] = false
			}
		}
		row.Fields, row.missing = values, absent
		if len(b.validators) > 0 {
			if err := b.validate(row.Fields); err != nil {
				return 0, err
			}
			// A validator may modify the slice, as on insertion.
			left = available
			if err := accountRecord(&left, row); err != nil {
				return 0, err
			}
			row.Fields = slices.Clone(row.Fields)
		}
		updates = append(updates, row)
	}
	for i, index := range matches {
		b.rows[index] = updates[i]
	}
	b.usedBytes = b.byteLimit() - left
	return len(matches), nil
}

// Delete implements League CSV Buffer::delete, preserving the offsets of retained records.
func (b *Buffer) Delete(where Predicate) int {
	before := len(b.rows)
	b.rows = slices.DeleteFunc(b.rows, func(row Record) bool {
		if !where(row.clone().withHeader(slices.Clone(b.header))) {
			return false
		}
		b.usedBytes -= bufferRecordBytes(row)
		return true
	})
	return before - len(b.rows)
}

// Truncate implements League CSV Buffer::truncate.
func (b *Buffer) Truncate() { b.rows, b.next, b.usedBytes = nil, 0, 0 }

// To implements League CSV Buffer::to.
func (b *Buffer) To(writer *Writer, includeHeader bool) (int64, error) {
	var total int64
	if includeHeader && len(b.header) > 0 {
		n, err := writer.InsertOne(b.header)
		total += int64(n)
		if err != nil {
			return total, err
		}
	}
	for row, err := range b.Records() {
		if err != nil {
			return total, err
		}
		n, err := writer.InsertOne(row.paddedFields())
		total += int64(n)
		if err != nil {
			return total, err
		}
	}
	return total, writer.Flush()
}
