package csv

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"iter"
	"regexp"
	"slices"
	"strings"
)

// Quoting corresponds to the League CSV Quoting enum.
type Quoting uint8

const (
	// QuotingMinimal implements League CSV Quoting::Minimal, the PHP fputcsv mode.
	QuotingMinimal Quoting = iota
	// QuotingAll implements League CSV Quoting::All.
	QuotingAll
	// QuotingNone implements League CSV Quoting::None.
	QuotingNone
	// QuotingNonNumeric implements League CSV Quoting::NonNumeric.
	QuotingNonNumeric
	// QuotingEscapeOnly implements League CSV Quoting::EscapeOnly.
	QuotingEscapeOnly
)

// Formatter is the League CSV record formatter hook.
type Formatter func([]string) []string

// Validator is the League CSV record validator hook.
type Validator func([]string) bool

type namedValidator struct {
	name     string
	validate Validator
}

// Writer is a League CSV Writer. Use NewWriter for a stream or NewBufferWriter for an exportable buffer.
type Writer struct {
	out                   io.Writer
	buffer                *bytes.Buffer
	dialect               dialect
	quoting               Quoting
	eol                   string
	bom                   BOM
	threshold, sinceFlush int
	formatters            []Formatter
	validators            []namedValidator
}

// NewWriter implements League CSV Writer::from for an output stream.
func NewWriter(out io.Writer) *Writer { return &Writer{out: out, dialect: defaultDialect(), eol: "\n"} }

// NewBufferWriter corresponds to League CSV Writer::fromString with an empty document.
func NewBufferWriter() *Writer {
	buffer := new(bytes.Buffer)
	w := NewWriter(buffer)
	w.buffer = buffer
	return w
}

func (w *Writer) configure(d dialect, q Quoting) error {
	if err := d.validate(); err != nil {
		return err
	}
	switch q {
	case QuotingMinimal, QuotingAll, QuotingNone:
	case QuotingNonNumeric:
		if d.delimiter == "." || d.enclosure == "." {
			return invalid("numeric quoting cannot use a dot delimiter or enclosure")
		}
	case QuotingEscapeOnly:
		if d.escape == "" {
			return invalid("escape-only quoting requires an escape byte")
		}
	default:
		return invalid("unknown quoting mode")
	}
	w.dialect, w.quoting = d, q
	return nil
}

// SetDelimiter implements League CSV Writer::setDelimiter.
func (w *Writer) SetDelimiter(value string) error {
	d := w.dialect
	d.delimiter = value
	return w.configure(d, w.quoting)
}

// SetEnclosure implements League CSV Writer::setEnclosure.
func (w *Writer) SetEnclosure(value string) error {
	d := w.dialect
	d.enclosure = value
	return w.configure(d, w.quoting)
}

// SetEscape implements League CSV Writer::setEscape.
func (w *Writer) SetEscape(value string) error {
	d := w.dialect
	d.escape = value
	return w.configure(d, w.quoting)
}

// SetQuoting implements League CSV Writer::setQuoting.
func (w *Writer) SetQuoting(value Quoting) error { return w.configure(w.dialect, value) }

// SetEndOfLine implements League CSV Writer::setEndOfLine.
func (w *Writer) SetEndOfLine(value string) { w.eol = value }

// EndOfLine implements League CSV Writer::getEndOfLine.
func (w *Writer) EndOfLine() string { return w.eol }

// SetOutputBOM implements League CSV Writer::setOutputBOM for buffered exports.
func (w *Writer) SetOutputBOM(bom BOM) error {
	if !validBOM(bom) {
		return invalid("unknown BOM")
	}
	w.bom = bom
	return nil
}

// SetFlushThreshold implements League CSV Writer::setFlushThreshold.
func (w *Writer) SetFlushThreshold(threshold *int) error {
	n := 0
	if threshold != nil {
		n = *threshold
		if n < 1 {
			return invalid("flush threshold must be positive")
		}
	}
	if w.threshold != n {
		if err := w.Flush(); err != nil {
			return err
		}
		w.threshold = n
	}
	return nil
}

// Flush flushes an underlying stream that supports Flush.
func (w *Writer) Flush() error {
	if flusher, ok := w.out.(interface{ Flush() error }); ok {
		if err := flusher.Flush(); err != nil {
			return err
		}
	}
	w.sinceFlush = 0
	return nil
}

// AddFormatter implements League CSV Writer::addFormatter.
func (w *Writer) AddFormatter(formatter Formatter) {
	w.formatters = append(w.formatters, formatter)
}

// AddValidator implements League CSV Writer::addValidator, replacing an existing name in place.
func (w *Writer) AddValidator(validator Validator, name string) {
	for i := range w.validators {
		if w.validators[i].name == name {
			w.validators[i].validate = validator
			return
		}
	}
	w.validators = append(w.validators, namedValidator{name, validator})
}

// InsertOne implements League CSV Writer::insertOne.
func (w *Writer) InsertOne(fields []string) (int, error) {
	if len(w.formatters) > 0 || len(w.validators) > 0 {
		fields = slices.Clone(fields)
	}
	for _, format := range w.formatters {
		fields = format(fields)
	}
	for _, validator := range w.validators {
		if !validator.validate(fields) {
			return 0, &CannotInsertRecordError{Validator: validator.name, Record: fields}
		}
	}
	if w.out == nil {
		return 0, &CannotInsertRecordError{Record: fields, Cause: ErrUnavailableStream}
	}
	var row strings.Builder
	for i, field := range fields {
		if i > 0 {
			row.WriteString(w.dialect.delimiter)
		}
		w.writeField(&row, field)
	}
	row.WriteString(w.eol)
	n, err := writeString(w.out, row.String())
	if err == nil && w.threshold > 0 {
		w.sinceFlush++
		if w.sinceFlush >= w.threshold {
			err = w.Flush()
		}
	}
	if err != nil {
		return n, &CannotInsertRecordError{Record: slices.Clone(fields), Cause: err}
	}
	return n, nil
}

// InsertAll implements League CSV Writer::insertAll.
func (w *Writer) InsertAll(records [][]string) (int64, error) {
	var total int64
	for _, fields := range records {
		n, err := w.InsertOne(fields)
		total += int64(n)
		if err != nil {
			return total, err
		}
	}
	return total, w.Flush()
}

var numericPattern = regexp.MustCompile(`^[ \t\r\n\v\f]*[+-]?(?:[0-9]+(?:\.[0-9]*)?|\.[0-9]+)(?:[eE][+-]?[0-9]+)?[ \t\r\n\v\f]*$`)

func (w *Writer) writeField(row *strings.Builder, field string) {
	d := w.dialect
	switch w.quoting {
	case QuotingNone:
		row.WriteString(field)
		return
	case QuotingEscapeOnly:
		for i := range len(field) {
			switch field[i] {
			case '\r':
				row.WriteString(d.escape + "r")
			case '\n':
				row.WriteString(d.escape + "n")
			default:
				if field[i] == d.delimiter[0] || field[i] == d.escape[0] {
					row.WriteString(d.escape)
				}
				row.WriteByte(field[i])
			}
		}
		return
	case QuotingMinimal:
		if !strings.ContainsAny(field, "\n\r\t ") && strings.IndexByte(field, d.delimiter[0]) < 0 &&
			strings.IndexByte(field, d.enclosure[0]) < 0 && (d.escape == "" || strings.IndexByte(field, d.escape[0]) < 0) {
			row.WriteString(field)
			return
		}
	case QuotingNonNumeric:
		if !strings.ContainsAny(field, "\x00\t\n\r\v\f") && numericPattern.MatchString(field) {
			row.WriteString(field)
			return
		}
	}
	row.WriteString(d.enclosure)
	protected := false
	for i := range len(field) {
		b := field[i]
		isEscape := w.quoting == QuotingMinimal && d.escape != "" && b == d.escape[0]
		if b == d.enclosure[0] && !protected && !isEscape {
			row.WriteByte(b)
		}
		row.WriteByte(b)
		protected = isEscape
	}
	row.WriteString(d.enclosure)
}

// ToString implements League CSV Writer::toString for a buffered writer.
func (w *Writer) ToString() (string, error) {
	if w.buffer == nil {
		return "", ErrUnavailableStream
	}
	return string(w.bom) + w.buffer.String(), nil
}

// Chunk implements League CSV Writer::chunk for a buffered writer.
func (w *Writer) Chunk(size int) iter.Seq2[[]byte, error] {
	return func(yield func([]byte, error) bool) {
		if w.buffer == nil {
			yield(nil, ErrUnavailableStream)
			return
		}
		rawChunks(bytes.NewReader(w.buffer.Bytes()), w.bom, size)(yield)
	}
}

// WriteTo implements League CSV Writer::download's underlying stream copy.
func (w *Writer) WriteTo(out io.Writer) (int64, error) { return writeChunks(out, w.Chunk(8192)) }

func writeString(out io.Writer, value string) (int, error) {
	n, err := io.WriteString(out, value)
	if err == nil && n != len(value) {
		err = io.ErrShortWrite
	}
	return n, err
}

func writeChunks(out io.Writer, chunks iter.Seq2[[]byte, error]) (int64, error) {
	var total int64
	for chunk, err := range chunks {
		if err != nil {
			return total, err
		}
		n, err := out.Write(chunk)
		total += int64(n)
		if err != nil {
			return total, err
		}
		if n != len(chunk) {
			return total, io.ErrShortWrite
		}
	}
	return total, nil
}

// ColumnConsistency implements League CSV ColumnConsistency.
type ColumnConsistency struct{ count int }

// NewColumnConsistency fixes the expected column count or auto-learns it when count is -1.
func NewColumnConsistency(count int) (*ColumnConsistency, error) {
	if count < -1 {
		return nil, invalid("column count must be at least -1")
	}
	return &ColumnConsistency{count}, nil
}

// Validate implements League CSV ColumnConsistency::__invoke.
func (c *ColumnConsistency) Validate(fields []string) bool {
	if c.count == -1 {
		c.count = len(fields)
	}
	return c.count == len(fields)
}

// Count implements League CSV ColumnConsistency::getColumnCount.
func (c *ColumnConsistency) Count() int { return c.count }

// TypeFormatter implements League CSV TypeFormatter::__invoke for scalar values.
func TypeFormatter(record []any) ([]string, error) {
	out := make([]string, len(record))
	for i, value := range record {
		switch v := value.(type) {
		case nil:
		case bool:
			if v {
				out[i] = "1"
			} else {
				out[i] = "0"
			}
		case float32, float64:
			number, err := json.Marshal(v)
			if err != nil {
				return nil, invalid("non-finite float")
			}
			out[i] = string(number)
		case string, int, int8, int16, int32, int64, uint, uint8, uint16, uint32, uint64, fmt.Stringer:
			out[i] = fmt.Sprint(v)
		default:
			return nil, invalid("unsupported record field type")
		}
	}
	return out, nil
}
