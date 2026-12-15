package csv

import (
	"iter"
	"slices"
)

// Buffer implements League CSV Buffer as an in-memory table.
type Buffer struct {
	tableOps
	header     []string
	rows       []Record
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
	left := budget(b.limits)
	for row, err := range data.Records() {
		if err != nil {
			return nil, err
		}
		if err := accountRecord(&left, row); err != nil {
			return nil, err
		}
		if len(b.rows) >= int(^uint(0)>>1) {
			return nil, limitError("buffered records")
		}
		row.Offset = len(b.rows)
		row.Header = nil
		b.rows = append(b.rows, row.clone())
	}
	b.next = len(b.rows)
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

// Insert implements League CSV Buffer::insert and applies the batch atomically.
func (b *Buffer) Insert(records ...[]string) (int, error) {
	if len(records) == 0 {
		return 0, &CannotInsertRecordError{Validator: "@buffer_record_validation_on_insert"}
	}
	left := budget(b.limits)
	for _, row := range b.rows {
		if err := accountRecord(&left, row); err != nil {
			return 0, err
		}
	}
	next := b.next
	rows := make([]Record, 0, len(records))
	for _, fields := range records {
		fields = slices.Clone(fields)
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
		row := Record{Offset: next, Fields: slices.Clone(fields)}
		if err := accountRecord(&left, row); err != nil {
			return 0, err
		}
		rows = append(rows, row)
		next++
	}
	b.rows = append(b.rows, rows...)
	b.next = next
	return len(rows), nil
}

// Update implements League CSV Buffer::update with column references.
func (b *Buffer) Update(where Predicate, fields map[ColumnRef]string) (int, error) {
	for col := range fields {
		if err := col.validate(b.header); err != nil {
			return 0, err
		}
	}
	left := budget(b.limits)
	rows := slices.Clone(b.rows)
	count := 0
	for i, row := range rows {
		if where(row.clone().withHeader(slices.Clone(b.header))) {
			updated := row.clone().withHeader(b.header)
			width := max(len(updated.Fields), len(b.header))
			for col, value := range fields {
				index := col.at(b.header, width)
				if index < 0 || index >= width {
					return 0, invalid("unknown update column")
				}
				updated.Fields[index] = value
				if index < len(updated.missing) {
					updated.missing[index] = false
				}
			}
			if err := b.validate(updated.Fields); err != nil {
				return 0, err
			}
			updated.Header = nil
			rows[i] = updated
			count++
		}
		if err := accountRecord(&left, rows[i]); err != nil {
			return 0, err
		}
	}
	b.rows = rows
	return count, nil
}

// Delete implements League CSV Buffer::delete, preserving the offsets of retained records.
func (b *Buffer) Delete(where Predicate) int {
	before := len(b.rows)
	b.rows = slices.DeleteFunc(b.rows, func(row Record) bool {
		return where(row.clone().withHeader(slices.Clone(b.header)))
	})
	return before - len(b.rows)
}

// Truncate implements League CSV Buffer::truncate.
func (b *Buffer) Truncate() { b.rows, b.next = nil, 0 }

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
		n, err := writer.InsertOne(row.Fields)
		total += int64(n)
		if err != nil {
			return total, err
		}
	}
	return total, writer.Flush()
}
