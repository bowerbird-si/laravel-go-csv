package csv

import (
	"bytes"
	"encoding/json"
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

// Formatter implements League CSV JsonConverter::formatter.
func (c JsonConverter) Formatter(fn func(Record) Record) JsonConverter { c.formatter = fn; return c }

func appendJSONString(out *strings.Builder, value string) error {
	if !utf8.ValidString(value) {
		return fmt.Errorf("%w: invalid UTF-8 in JSON field", ErrSyntax)
	}
	out.WriteByte('"')
	const hex = "0123456789abcdef"
	escape := func(r rune) {
		out.WriteString("\\u")
		out.WriteByte(hex[r>>12])
		out.WriteByte(hex[r>>8&15])
		out.WriteByte(hex[r>>4&15])
		out.WriteByte(hex[r&15])
	}
	for _, r := range value {
		switch r {
		case '"', '\\', '/':
			out.WriteByte('\\')
			out.WriteRune(r)
		case '\b', '\f', '\n', '\r', '\t':
			out.WriteByte('\\')
			out.WriteByte("bfnrt"[strings.IndexRune("\b\f\n\r\t", r)])
		default:
			switch {
			case r < 32 || r >= 128 && r <= 0xffff:
				escape(r)
			case r > 0xffff:
				hi, lo := utf16.EncodeRune(r)
				escape(hi)
				escape(lo)
			default:
				out.WriteRune(r)
			}
		}
	}
	out.WriteByte('"')
	return nil
}

func jsonRow(row Record, positional, forceObject bool) (string, error) {
	object := forceObject || len(row.Header) > 0 && !positional
	start, end := byte('['), byte(']')
	if object {
		start, end = '{', '}'
	}
	var out strings.Builder
	out.WriteByte(start)
	for i := range row.width() {
		if i > 0 {
			out.WriteByte(',')
		}
		if object {
			key := strconv.Itoa(i)
			if !positional {
				key = row.nameAt(i)
			}
			if err := appendJSONString(&out, key); err != nil {
				return "", err
			}
			out.WriteByte(':')
		}
		if value, ok := row.FieldAt(i); ok {
			if err := appendJSONString(&out, value); err != nil {
				return "", err
			}
		} else {
			out.WriteString("null")
		}
	}
	out.WriteByte(end)
	return out.String(), nil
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
			encoded, err := jsonRow(row, positional, c.forceObject)
			if err != nil {
				yield(nil, err)
				return false
			}
			prefix, suffix := "", "\n"
			if standard {
				suffix = ""
				if c.forceObject {
					encoded = strconv.Quote(strconv.Itoa(count)) + ":" + encoded
				}
				if count > 0 {
					prefix = ","
				}
				if indent != "" {
					prefix += "\n" + indent
					var pretty bytes.Buffer
					if c.forceObject {
						encoded = "{" + encoded + "}"
						err = json.Indent(&pretty, []byte(encoded), "", indent)
						if err == nil {
							encoded = strings.TrimSuffix(strings.TrimPrefix(pretty.String(), "{\n"+indent), "\n}")
						}
					} else {
						err = json.Indent(&pretty, []byte(encoded), indent, indent)
						if err == nil {
							encoded = pretty.String()
						}
					}
					if err != nil {
						yield(nil, err)
						return false
					}
				}
			}
			rowBytes := int64(len(prefix)) + int64(len(encoded)) + int64(len(suffix))
			if max := limits.MaxInputBytes; max > 0 {
				if rowBytes > max {
					yield(nil, limitError("JSON row bytes"))
					return false
				}
				if rowBytes > max-int64(chunk.Len()) && !flush() {
					return false
				}
			}
			chunk.WriteString(prefix)
			chunk.WriteString(encoded)
			chunk.WriteString(suffix)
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
