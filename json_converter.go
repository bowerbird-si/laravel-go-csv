package csv

import (
	"fmt"
	"io"
	"iter"
	"strconv"
	"strings"
	"unicode/utf16"
	"unicode/utf8"
)

// JsonFormat is the League CSV JsonFormat enumeration.
type JsonFormat uint8

const (
	// JsonFormatStandard implements League CSV JsonFormat::Standard.
	JsonFormatStandard JsonFormat = iota
	// JsonFormatNdJson implements League CSV JsonFormat::NdJson.
	JsonFormatNdJson
	// JsonFormatNdJsonHeader implements League CSV JsonFormat::NdJsonHeader.
	JsonFormatNdJsonHeader
	// JsonFormatNdJsonHeaderLess implements League CSV JsonFormat::NdJsonHeaderLess.
	JsonFormatNdJsonHeaderLess
)

// JsonConverter implements League CSV JsonConverter. The zero value emits a JSON array.
type JsonConverter struct {
	format        JsonFormat
	indent, chunk int
	forceObject   bool
	formatter     func(Record) Record
}

// Format implements League CSV JsonConverter::format.
func (c JsonConverter) Format(format JsonFormat) JsonConverter { c.format = format; return c }

// OutputFormat returns the League CSV JsonFormat selected by [JsonConverter.Format].
// For example, a zero-value converter returns [JsonFormatStandard].
func (c JsonConverter) OutputFormat() JsonFormat { return c.format }

// PrettyPrint implements League CSV JsonConverter::withPrettyPrint.
func (c JsonConverter) PrettyPrint(indentSize int) (JsonConverter, error) {
	if indentSize < 1 {
		return c, invalid("JSON indentation must be positive")
	}
	c.indent = indentSize
	return c, nil
}

// ForceObject implements League CSV JsonConverter's JSON_FORCE_OBJECT flag.
func (c JsonConverter) ForceObject() JsonConverter { c.forceObject = true; return c }

// ChunkSize implements League CSV JsonConverter::chunkSize.
func (c JsonConverter) ChunkSize(size int) (JsonConverter, error) {
	if size < 1 {
		return c, invalid("JSON chunk size must be positive")
	}
	c.chunk = size
	return c, nil
}

// When implements League CSV JsonConverter::when. For example, pass false
// to skip the success callback and apply an optional failure callback.
func (c JsonConverter) When(condition bool, success func(JsonConverter) JsonConverter, failure ...func(JsonConverter) JsonConverter) JsonConverter {
	return when(c, condition, success, failure)
}

// Formatter implements League CSV JsonConverter::formatter.
func (c JsonConverter) Formatter(fn func(Record) Record) JsonConverter { c.formatter = fn; return c }

func appendJSONString(out *boundedText, value string) error {
	out.append("\"")
	const hex = "0123456789abcdef"
	escape := func(r rune) {
		encoded := [6]byte{'\\', 'u', hex[r>>12], hex[r>>8&15], hex[r>>4&15], hex[r&15]}
		out.append(string(encoded[:]))
	}
	for len(value) > 0 && out.err == nil {
		r, size := utf8.DecodeRuneInString(value)
		if r == utf8.RuneError && size == 1 {
			return fmt.Errorf("%w: invalid UTF-8 in JSON field", ErrSyntax)
		}
		switch r {
		case '"', '\\', '/':
			out.append("\\", value[:size])
		case '\b', '\f', '\n', '\r', '\t':
			i := strings.IndexRune("\b\f\n\r\t", r)
			out.append("\\", "bfnrt"[i:i+1])
		default:
			switch {
			case r < 32 || r >= 128 && r <= 0xffff:
				escape(r)
			case r > 0xffff:
				hi, lo := utf16.EncodeRune(r)
				escape(hi)
				escape(lo)
			default:
				out.append(value[:size])
			}
		}
		value = value[size:]
	}
	out.append("\"")
	return out.err
}

func jsonRow(row Record, positional, forceObject bool, indent string, out *boundedText) error {
	object := forceObject || len(row.Header) > 0 && !positional
	start, end := "[", "]"
	if object {
		start, end = "{", "}"
	}
	out.append(start)
	for i := 0; i < row.width() && out.err == nil; i++ {
		if i > 0 {
			out.append(",")
		}
		if indent != "" {
			out.append("\n", indent, indent)
		}
		if object {
			key := strconv.Itoa(i)
			if !positional {
				key = row.nameAt(i)
			}
			if err := appendJSONString(out, key); err != nil {
				return err
			}
			out.append(":")
			if indent != "" {
				out.append(" ")
			}
		}
		if value, ok := row.FieldAt(i); ok {
			if err := appendJSONString(out, value); err != nil {
				return err
			}
		} else {
			out.append("null")
		}
	}
	if indent != "" && row.width() > 0 {
		out.append("\n", indent)
	}
	out.append(end)
	return out.err
}

// Convert implements League CSV JsonConverter::convert as a sequence of encoded chunks.
func (c JsonConverter) Convert(data TabularData, header ...string) iter.Seq2[[]byte, error] {
	header = append([]string(nil), header...)
	return func(yield func([]byte, error) bool) {
		if c.format > JsonFormatNdJsonHeaderLess {
			yield(nil, invalid("unknown JSON format"))
			return
		}
		limits := dataLimits(data)
		if c.indent > 1<<20 || limits.MaxInputBytes > 0 && int64(c.indent) > limits.MaxInputBytes {
			yield(nil, limitError("JSON indentation"))
			return
		}
		chunkSize := c.chunk
		if chunkSize == 0 {
			chunkSize = 500
		}
		standard := c.format == JsonFormatStandard
		positional := c.format == JsonFormatNdJsonHeader || c.format == JsonFormatNdJsonHeaderLess
		start, end := "[", "]"
		if c.forceObject {
			start, end = "{", "}"
		}
		indent := strings.Repeat(" ", c.indent)
		var count, inChunk int
		var chunk strings.Builder
		flush := func() bool {
			proceed := chunk.Len() == 0 || yield([]byte(chunk.String()), nil)
			chunk.Reset()
			inChunk = 0
			return proceed
		}
		emit := func(row Record) bool {
			out := boundedText{limit: limits.MaxInputBytes}
			rowIndent := ""
			if standard {
				if count > 0 {
					out.append(",")
				}
				if indent != "" {
					rowIndent = indent
					out.append("\n", indent)
				}
				if c.forceObject {
					out.append(strconv.Quote(strconv.Itoa(count)), ":")
					if indent != "" {
						out.append(" ")
					}
				}
			}
			if err := jsonRow(row, positional, c.forceObject, rowIndent, &out); err != nil {
				yield(nil, err)
				return false
			}
			if !standard {
				out.append("\n")
			}
			encoded, err := out.result()
			if err != nil {
				yield(nil, err)
				return false
			}
			if max := limits.MaxInputBytes; max > 0 && int64(len(encoded)) > max-int64(chunk.Len()) && !flush() {
				return false
			}
			chunk.WriteString(encoded)
			count++
			inChunk++
			return inChunk < chunkSize || flush()
		}
		if standard && !yield([]byte(start), nil) {
			return
		}
		if c.format == JsonFormatNdJsonHeader {
			if len(header) == 0 {
				yield(nil, invalid("NDJSON header must be explicitly supplied"))
				return
			}
			if !emit(Record{Fields: header}) {
				return
			}
		}
		for row, err := range data.Records() {
			if err != nil {
				yield(nil, err)
				return
			}
			if c.formatter != nil {
				row = c.formatter(row)
			}
			if !emit(row) {
				return
			}
		}
		if !flush() {
			return
		}
		if standard {
			if indent != "" && count > 0 {
				end = "\n" + end
			}
			yield([]byte(end), nil)
		}
	}
}

// Encode implements League CSV JsonConverter::encode and bounds the buffered output size.
func (c JsonConverter) Encode(data TabularData, header ...string) (string, error) {
	b := boundedText{limit: dataLimits(data).MaxInputBytes}
	for chunk, err := range c.Convert(data, header...) {
		if err != nil {
			return "", err
		}
		b.append(string(chunk))
		if b.err != nil {
			return "", b.err
		}
	}
	return b.result()
}

// Save implements League CSV JsonConverter::save for an io.Writer.
func (c JsonConverter) Save(data TabularData, output io.Writer, header ...string) (int64, error) {
	return writeChunks(output, c.Convert(data, header...))
}
