package csv

import (
	"bufio"
	"errors"
	"fmt"
	"io"
	"iter"
	"slices"
	"strings"
)

// ReaderOption configures a League CSV Reader before its first read.
type ReaderOption func(*Reader) error

// WithDelimiter configures League CSV Reader::setDelimiter.
func WithDelimiter(value string) ReaderOption {
	return func(r *Reader) error { return r.SetDelimiter(value) }
}

// WithEnclosure configures League CSV Reader::setEnclosure.
func WithEnclosure(value string) ReaderOption {
	return func(r *Reader) error { return r.SetEnclosure(value) }
}

// WithEscape configures League CSV Reader::setEscape.
func WithEscape(value string) ReaderOption {
	return func(r *Reader) error { return r.SetEscape(value) }
}

// WithHeaderOffset configures League CSV Reader::setHeaderOffset.
func WithHeaderOffset(offset int) ReaderOption {
	return func(r *Reader) error { return r.SetHeaderOffset(offset) }
}

// WithLimits configures parsing and buffering limits.
func WithLimits(limits Limits) ReaderOption {
	return func(r *Reader) error {
		if err := limits.validate(); err != nil {
			return err
		}
		r.limits = limits
		return nil
	}
}

// WithEmptyRecords configures League CSV Reader::includeEmptyRecords.
func WithEmptyRecords() ReaderOption {
	return func(r *Reader) error { r.IncludeEmptyRecords(); return nil }
}

// WithInputBOM configures League CSV Reader::includeInputBOM.
func WithInputBOM() ReaderOption { return func(r *Reader) error { r.IncludeInputBOM(); return nil } }

// Reader is a League CSV Reader. Buffered readers are replayable. Stream readers support one traversal.
type Reader struct {
	tableOps
	data                     string
	stream                   io.Reader
	streamBuffer             *bufio.Reader
	streamBOM                BOM
	streamBOMKnown           bool
	started, consumed        bool
	parser                   *csvParser
	dialect                  dialect
	limits                   Limits
	headerOffset             int
	header                   []string
	headerLoaded             bool
	headerErr                error
	streamErr                error
	prefix                   []Record
	includeEmpty, includeBOM bool
	outputBOM                BOM
	formatters               []Formatter
}

func newReader(opts []ReaderOption) (*Reader, error) {
	r := &Reader{dialect: defaultDialect(), limits: DefaultLimits(), headerOffset: -1}
	r.tableOps.data = r
	for _, opt := range opts {
		if err := opt(r); err != nil {
			return nil, err
		}
	}
	return r, nil
}

// NewReaderFromString implements League CSV Reader::fromString.
func NewReaderFromString(data string, opts ...ReaderOption) (*Reader, error) {
	r, err := newReader(opts)
	if err != nil {
		return nil, err
	}
	if n := r.limits.MaxInputBytes; n > 0 && int64(len(data)) > n {
		return nil, limitError("input bytes")
	}
	r.data = data
	return r, nil
}

// NewReaderFromBytes implements League CSV Reader::fromString for a byte slice.
func NewReaderFromBytes(data []byte, opts ...ReaderOption) (*Reader, error) {
	r, err := newReader(opts)
	if err != nil {
		return nil, err
	}
	if n := r.limits.MaxInputBytes; n > 0 && int64(len(data)) > n {
		return nil, limitError("input bytes")
	}
	r.data = string(data)
	return r, nil
}

// NewReaderFromReader buffers a League CSV Reader::from input under MaxInputBytes.
func NewReaderFromReader(input io.Reader, opts ...ReaderOption) (*Reader, error) {
	r, err := newReader(opts)
	if err != nil {
		return nil, err
	}
	if input == nil {
		return nil, ErrUnavailableStream
	}
	r.data, err = readString(input, r.limits.MaxInputBytes)
	if err != nil {
		return nil, err
	}
	return r, nil
}

func readString(input io.Reader, limit int64) (string, error) {
	var data strings.Builder
	source := io.Reader(progressReader{input})
	if limit > 0 {
		source = io.LimitReader(source, limit)
	}
	n, err := io.Copy(&data, source)
	if err != nil {
		return "", err
	}
	if limit > 0 && n == limit {
		buf := bufio.NewReaderSize(input, 16)
		if _, err := buf.ReadByte(); err == nil {
			return "", limitError("input bytes")
		} else if !errors.Is(err, io.EOF) {
			return "", err
		}
	}
	return data.String(), nil
}

// NewStreamReader implements single-pass League CSV Reader::fromStream without buffering the input.
func NewStreamReader(input io.Reader, opts ...ReaderOption) (*Reader, error) {
	r, err := newReader(opts)
	if err != nil {
		return nil, err
	}
	if input == nil {
		return nil, ErrUnavailableStream
	}
	r.stream = input
	return r, nil
}

// NewReaderFromPath implements League CSV Reader::from for a trusted local regular file.
func NewReaderFromPath(path string, opts ...ReaderOption) (*Reader, error) {
	file, err := openInput(path)
	if err != nil {
		return nil, fmt.Errorf("%w: %w", ErrUnavailableStream, err)
	}
	defer file.Close()
	info, err := file.Stat()
	if err != nil {
		return nil, fmt.Errorf("%w: %w", ErrUnavailableStream, err)
	}
	if !info.Mode().IsRegular() {
		return nil, ErrUnavailableStream
	}
	return NewReaderFromReader(file, opts...)
}

func (r *Reader) configure(d dialect) error {
	if r.started {
		return ErrUnavailableStream
	}
	if err := d.validate(); err != nil {
		return err
	}
	r.dialect = d
	r.headerLoaded = false
	return nil
}

// SetDelimiter implements League CSV Reader::setDelimiter.
func (r *Reader) SetDelimiter(value string) error {
	d := r.dialect
	d.delimiter = value
	return r.configure(d)
}

// SetEnclosure implements League CSV Reader::setEnclosure.
func (r *Reader) SetEnclosure(value string) error {
	d := r.dialect
	d.enclosure = value
	return r.configure(d)
}

// SetEscape implements League CSV Reader::setEscape.
func (r *Reader) SetEscape(value string) error {
	d := r.dialect
	d.escape = value
	return r.configure(d)
}

// SetHeaderOffset implements League CSV Reader::setHeaderOffset. Use 0 for the first row.
func (r *Reader) SetHeaderOffset(offset int) error {
	if r.started {
		return ErrUnavailableStream
	}
	if offset < 0 {
		return invalid("header offset must be nonnegative")
	}
	r.headerOffset, r.headerLoaded = offset, false
	return nil
}

// ClearHeaderOffset implements League CSV Reader::setHeaderOffset(null).
// After clearing the offset, records are returned without column names.
func (r *Reader) ClearHeaderOffset() error {
	if r.started {
		return ErrUnavailableStream
	}
	r.headerOffset, r.headerLoaded = -1, false
	return nil
}

// SkipEmptyRecords implements League CSV Reader::skipEmptyRecords.
func (r *Reader) SkipEmptyRecords() { r.includeEmpty = false }

// IncludeEmptyRecords implements League CSV Reader::includeEmptyRecords.
func (r *Reader) IncludeEmptyRecords() { r.includeEmpty = true }

// SkipInputBOM implements League CSV Reader::skipInputBOM for subsequent reads.
func (r *Reader) SkipInputBOM() {
	if !r.started {
		r.includeBOM, r.headerLoaded = false, false
	}
}

// IncludeInputBOM implements League CSV Reader::includeInputBOM for subsequent reads.
func (r *Reader) IncludeInputBOM() {
	if !r.started {
		r.includeBOM, r.headerLoaded = true, false
	}
}

// SetOutputBOM implements League CSV Reader::setOutputBOM.
func (r *Reader) SetOutputBOM(bom BOM) error {
	if !validBOM(bom) {
		return invalid("unknown BOM")
	}
	r.outputBOM = bom
	return nil
}

// AddFormatter implements League CSV Reader::addFormatter.
func (r *Reader) AddFormatter(format Formatter) { r.formatters = append(r.formatters, format) }

// InputBOM implements League CSV Reader::getInputBOM. It reports BOMNone
// when the input has no byte-order mark and preserves the bytes for parsing.
func (r *Reader) InputBOM() (BOM, error) {
	if r.stream == nil {
		bom, _ := TryBOMFromSequence(r.data)
		return bom, nil
	}
	if !r.streamBOMKnown {
		if r.streamBuffer == nil {
			r.streamBuffer = bufio.NewReader(progressReader{r.stream})
		}
		bom, err := peekInputBOM(r.streamBuffer)
		if err != nil {
			return BOMNone, err
		}
		r.streamBOM, r.streamBOMKnown = bom, true
	}
	return r.streamBOM, nil
}

// OutputBOM implements League CSV Reader::getOutputBOM.
func (r *Reader) OutputBOM() BOM { return r.outputBOM }

func (r *Reader) input(raw bool) (*bufio.Reader, error) {
	if r.stream != nil && (r.consumed || raw && r.started) {
		return nil, ErrUnavailableStream
	}
	bom, err := r.InputBOM()
	if err != nil {
		return nil, err
	}
	var buf *bufio.Reader
	if r.stream != nil {
		r.started = true
		buf = r.streamBuffer
	} else {
		buf = bufio.NewReader(strings.NewReader(r.data))
	}
	if !r.includeBOM && bom != BOMNone {
		_, _ = buf.Discard(bom.Length())
	}
	return buf, nil
}

func peekInputBOM(buf *bufio.Reader) (BOM, error) {
	for size := 1; size <= 4; size++ {
		prefix, err := buf.Peek(size)
		if err != nil && !errors.Is(err, io.EOF) {
			return BOMNone, err
		}
		if len(prefix) == 0 {
			return BOMNone, nil
		}
		candidate, _ := TryBOMFromSequence(prefix)
		if err != nil {
			return candidate, nil
		}
		longer := false
		for _, bom := range knownBOMs {
			if len(bom) > size && strings.HasPrefix(string(bom), string(prefix)) {
				longer = true
				break
			}
		}
		if !longer {
			return candidate, nil
		}
	}
	return BOMNone, nil
}

type progressReader struct{ input io.Reader }

func (p progressReader) Read(data []byte) (int, error) {
	for range 100 {
		n, err := p.input.Read(data)
		if n > 0 || err != nil || len(data) == 0 {
			return n, err
		}
	}
	return 0, io.ErrNoProgress
}

func (r *Reader) newParser() (*csvParser, error) {
	if r.stream != nil && r.parser != nil {
		return r.parser, nil
	}
	in, err := r.input(false)
	if err != nil {
		return nil, err
	}
	p := &csvParser{input: in, dialect: r.dialect, limits: r.limits}
	if r.stream != nil {
		r.parser = p
	}
	return p, nil
}

func (r *Reader) tableLimits() Limits { return r.limits }

// Header implements League CSV Reader::getHeader.
func (r *Reader) Header() ([]string, error) {
	header, err := r.sourceHeader()
	return slices.Clone(header), err
}

func (r *Reader) sourceHeader() ([]string, error) {
	if r.headerOffset == -1 {
		return nil, nil
	}
	if !r.headerLoaded {
		r.header, r.headerErr = r.loadHeader()
		r.headerLoaded = true
	}
	return r.header, r.headerErr
}

func (r *Reader) loadHeader() ([]string, error) {
	if r.consumed {
		return nil, ErrUnavailableStream
	}
	p, err := r.newParser()
	if err != nil {
		return nil, err
	}
	remaining := budget(r.limits)
	for {
		fields, err := p.read()
		if errors.Is(err, io.EOF) {
			return nil, fmt.Errorf("%w: header offset %d does not exist", ErrSyntax, r.headerOffset)
		}
		if err != nil {
			if r.stream != nil {
				r.streamErr = err
			}
			return nil, err
		}
		if p.offset == r.headerOffset {
			p.offset++
			if len(fields) == 0 || p.offset == 1 && len(fields) == 1 && fields[0] == "" {
				return nil, fmt.Errorf("%w: empty header record", ErrSyntax)
			}
			return fields, validateHeader(fields)
		}
		if r.stream != nil {
			if max := r.limits.MaxInputBytes; max > 0 && p.readBytes > max {
				r.streamErr = limitError("stream header prefix bytes")
				return nil, r.streamErr
			}
			row := Record{Offset: p.offset, Fields: fields}
			if err := accountRecord(&remaining, row); err != nil {
				r.streamErr = err
				return nil, err
			}
			r.prefix = append(r.prefix, row)
		}
		p.offset++
	}
}

func (r *Reader) records(override []string, useHeader, public bool) iter.Seq2[Record, error] {
	return func(yield func(Record, error) bool) {
		header := override
		if r.consumed {
			yield(Record{}, ErrUnavailableStream)
			return
		}
		if r.streamErr != nil {
			yield(Record{}, r.streamErr)
			return
		}
		if useHeader {
			var err error
			header, err = r.sourceHeader()
			if err != nil {
				yield(Record{}, err)
				return
			}
		} else if public {
			if err := validateHeader(header); err != nil {
				yield(Record{}, err)
				return
			}
		}
		for row, err := range r.rawRecords() {
			if err != nil {
				yield(Record{}, err)
				return
			}
			row = row.withHeader(header)
			if public {
				row.Header = slices.Clone(header)
			}
			if len(r.formatters) > 0 {
				present := len(row.Fields)
				row.Fields = row.paddedFields()
				if present < len(row.Fields) {
					row.missing = make([]bool, len(row.Fields))
					for i := present; i < len(row.Fields); i++ {
						row.missing[i] = true
					}
				}
				for _, format := range r.formatters {
					row.Fields = format(row.Fields)
				}
			}
			if !yield(row, nil) {
				return
			}
		}
	}
}

// rawRecords iterates the data rows before applying a header or formatting.
func (r *Reader) rawRecords() iter.Seq2[Record, error] {
	return func(yield func(Record, error) bool) {
		p, err := r.newParser()
		if err != nil {
			yield(Record{}, err)
			return
		}
		emit := func(row Record) bool {
			return row.Offset == r.headerOffset || len(row.Fields) == 0 && !r.includeEmpty || yield(row, nil)
		}
		if r.stream != nil {
			r.consumed = true
			prefix := r.prefix
			r.prefix = nil
			for _, row := range prefix {
				if !emit(row) {
					return
				}
			}
		}
		for {
			fields, err := p.read()
			if errors.Is(err, io.EOF) {
				return
			}
			if err != nil {
				yield(Record{}, err)
				return
			}
			row := Record{Offset: p.offset, Fields: fields}
			p.offset++
			if !emit(row) {
				return
			}
		}
	}
}

// Records implements League CSV Reader::getRecords. An optional header overrides column names.
func (r *Reader) Records(header ...string) iter.Seq2[Record, error] {
	return r.records(slices.Clone(header), len(header) == 0, true)
}

// Count implements League CSV recordCount without header mapping or formatter callbacks.
func (r *Reader) Count() (int, error) {
	if r.consumed {
		return 0, ErrUnavailableStream
	}
	if _, err := r.sourceHeader(); err != nil {
		return 0, err
	}
	count := 0
	for _, err := range r.rawRecords() {
		if err != nil {
			return 0, err
		}
		count++
	}
	return count, nil
}

// ToString implements League CSV Reader::toString with the configured buffer limit.
func (r *Reader) ToString() (string, error) {
	var out strings.Builder
	for chunk, err := range r.Chunk(8192) {
		if err != nil {
			return "", err
		}
		if max := r.limits.MaxInputBytes; max > 0 && int64(len(chunk)) > max-int64(out.Len()) {
			return "", limitError("output bytes")
		}
		out.Write(chunk)
	}
	return out.String(), nil
}

// Chunk implements League CSV Reader::chunk. The output BOM is yielded first as its own chunk.
func (r *Reader) Chunk(size int) iter.Seq2[[]byte, error] {
	return func(yield func([]byte, error) bool) {
		if size < 1 {
			yield(nil, invalid("chunk size must be positive"))
			return
		}
		input, err := r.input(true)
		if err != nil {
			yield(nil, err)
			return
		}
		if r.stream != nil {
			r.consumed = true
		}
		rawChunks(input, r.outputBOM, size)(yield)
	}
}

// WriteTo writes the raw League CSV document with the configured output BOM.
func (r *Reader) WriteTo(out io.Writer) (int64, error) { return writeChunks(out, r.Chunk(8192)) }

func rawChunks(input io.Reader, bom BOM, size int) iter.Seq2[[]byte, error] {
	return func(yield func([]byte, error) bool) {
		if size < 1 {
			yield(nil, invalid("chunk size must be positive"))
			return
		}
		if bom != BOMNone && !yield(bom.Bytes(), nil) {
			return
		}
		buf := make([]byte, size)
		source := progressReader{input}
		used := 0
		for {
			n, err := source.Read(buf[used:])
			used += n
			if used == size || err != nil {
				if (used > 0 || errors.Is(err, io.EOF)) && !yield(slices.Clone(buf[:used]), nil) {
					return
				}
				used = 0
			}
			if err != nil {
				if !errors.Is(err, io.EOF) {
					yield(nil, err)
				}
				return
			}
		}
	}
}

// DelimiterStats implements League CSV Info::getDelimiterStats without modifying the reader.
func DelimiterStats(r *Reader, delimiters []string, limit int) (map[string]int, error) {
	if r.stream != nil {
		return nil, ErrUnavailableStream
	}
	if limit < -1 {
		return nil, invalid("limit must be at least -1")
	}
	result := make(map[string]int, len(delimiters))
	for _, delimiter := range delimiters {
		if _, seen := result[delimiter]; seen {
			continue
		}
		result[delimiter] = 0
		if len(delimiter) != 1 || limit == 0 {
			continue
		}
		copy := *r
		copy.headerOffset = -1
		copy.dialect.delimiter = delimiter
		var seen int
		for row, err := range copy.Records() {
			if err != nil {
				return nil, err
			}
			if len(row.Fields) > 1 {
				result[delimiter] += 1 + len(row.Fields)
			}
			seen++
			if seen == limit {
				break
			}
		}
	}
	return result, nil
}
