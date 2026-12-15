package csv

import (
	"bytes"
	"encoding/binary"
	"errors"
	"io"
	"strings"
	"unicode/utf16"
	"unicode/utf8"
)

type charset uint8

const (
	utf8Encoding charset = iota
	utf16Generic
	utf16BE
	utf16LE
	utf32Generic
	utf32BE
	utf32LE
	ascii
	latin1
	latin9
	windows1252
)

func parseCharset(name string) (charset, error) {
	switch strings.ToUpper(strings.NewReplacer("-", "", "_", "").Replace(strings.TrimSpace(name))) {
	case "UTF8":
		return utf8Encoding, nil
	case "UTF16":
		return utf16Generic, nil
	case "UTF16BE":
		return utf16BE, nil
	case "UTF16LE":
		return utf16LE, nil
	case "UTF32":
		return utf32Generic, nil
	case "UTF32BE":
		return utf32BE, nil
	case "UTF32LE":
		return utf32LE, nil
	case "ASCII", "USASCII":
		return ascii, nil
	case "ISO88591", "LATIN1":
		return latin1, nil
	case "ISO885915", "LATIN9":
		return latin9, nil
	case "WINDOWS1252", "CP1252":
		return windows1252, nil
	default:
		return 0, invalid("unsupported charset " + name)
	}
}

// CharsetConverter implements League CSV CharsetConverter using Go's standard library.
type CharsetConverter struct {
	from, to charset
	skipBOM  bool
}

// NewCharsetConverter creates a League CSV CharsetConverter for the named input and output encodings.
func NewCharsetConverter(from, to string) (CharsetConverter, error) {
	input, err := parseCharset(from)
	if err != nil {
		return CharsetConverter{}, err
	}
	output, err := parseCharset(to)
	if err != nil {
		return CharsetConverter{}, err
	}
	return CharsetConverter{from: input, to: output}, nil
}

// SkipBOM implements League CSV CharsetConverter's skip-BOM mode.
func (c CharsetConverter) SkipBOM() CharsetConverter { c.skipBOM = true; return c }

// NewReader applies the League CSV CharsetConverter as a read filter.
func (c CharsetConverter) NewReader(input io.Reader) io.Reader {
	return &filterReader{input: input, transform: (&transcoder{config: c}).transform}
}

// NewWriter applies the League CSV CharsetConverter as a write filter.
// Close emits any final incomplete sequence as a replacement character. It leaves out open.
func (c CharsetConverter) NewWriter(out io.Writer) io.WriteCloser {
	return &filterWriter{out: out, transform: (&transcoder{config: c}).transform}
}

// ConvertBytes implements League CSV CharsetConverter::convertString for bytes.
func (c CharsetConverter) ConvertBytes(data []byte) []byte {
	var result bytes.Buffer
	_ = (&transcoder{config: c}).transform(data, true, func(p []byte) error {
		_, _ = result.Write(p)
		return nil
	})
	return result.Bytes()
}

// ConvertString implements League CSV CharsetConverter::convertString.
func (c CharsetConverter) ConvertString(value string) string {
	return string(c.ConvertBytes([]byte(value)))
}

// ConvertRecord implements League CSV CharsetConverter::__invoke for positional records.
func (c CharsetConverter) ConvertRecord(record []string) []string {
	return transformRecord(record, c.ConvertString)
}

// ConvertMap implements League CSV CharsetConverter::__invoke for named records.
func (c CharsetConverter) ConvertMap(record map[string]string) map[string]string {
	out := make(map[string]string, len(record))
	for key, value := range record {
		out[c.ConvertString(key)] = c.ConvertString(value)
	}
	return out
}

type transcoder struct {
	config  CharsetConverter
	pending [4]byte
	n       int
	started bool
}

func (t *transcoder) next(final bool) (rune, int) {
	data := t.pending[:t.n]
	in := t.config.from
	switch in {
	case utf8Encoding:
		if !final && !utf8.FullRune(data) {
			return 0, 0
		}
		return utf8.DecodeRune(data)
	case utf16Generic, utf16BE, utf16LE:
		if len(data) < 2 {
			break
		}
		if in == utf16Generic {
			t.config.from = utf16BE
			if data[0] == 0xff && data[1] == 0xfe {
				t.config.from = utf16LE
			}
			if data[0] == 0xff && data[1] == 0xfe || data[0] == 0xfe && data[1] == 0xff {
				return -1, 2
			}
		}
		order := byteOrder(t.config.from)
		first := rune(order.Uint16(data))
		if first < 0xd800 || first > 0xdfff {
			return first, 2
		}
		if first >= 0xdc00 {
			return utf8.RuneError, 2
		}
		if len(data) < 4 {
			if final {
				return utf8.RuneError, 2
			}
			return 0, 0
		}
		second := rune(order.Uint16(data[2:]))
		if second < 0xdc00 || second > 0xdfff {
			return utf8.RuneError, 2
		}
		return utf16.DecodeRune(first, second), 4
	case utf32Generic, utf32BE, utf32LE:
		if len(data) < 4 {
			break
		}
		if in == utf32Generic {
			t.config.from = utf32BE
			bom, _ := TryBOMFromSequence(data)
			switch bom {
			case BOMUTF32BE:
				return -1, 4
			case BOMUTF32LE:
				t.config.from = utf32LE
				return -1, 4
			}
		}
		value := rune(byteOrder(t.config.from).Uint32(data))
		if !utf8.ValidRune(value) {
			value = utf8.RuneError
		}
		return value, 4
	default:
		return singleRune(in, data[0]), 1
	}
	if final {
		return utf8.RuneError, len(data)
	}
	return 0, 0
}

func (t *transcoder) transform(data []byte, final bool, emit func([]byte) error) error {
	var output [4096]byte
	out := output[:0]
	for len(data) > 0 || final && t.n > 0 {
		if len(data) > 0 {
			n := copy(t.pending[t.n:], data)
			t.n += n
			data = data[n:]
		}
		for t.n > 0 {
			r, n := t.next(final && len(data) == 0)
			if n == 0 {
				break
			}
			copy(t.pending[:], t.pending[n:t.n])
			t.n -= n
			skip := r < 0 || !t.started && t.config.skipBOM && r == '\uFEFF'
			t.started = true
			if skip {
				continue
			}
			if len(out) > len(output)-4 {
				if err := emit(out); err != nil {
					return err
				}
				out = output[:0]
			}
			out = appendRune(out, t.config.to, r)
		}
	}
	if len(out) != 0 {
		return emit(out)
	}
	return nil
}

func byteOrder(enc charset) interface {
	binary.ByteOrder
	binary.AppendByteOrder
} {
	if enc == utf16LE || enc == utf32LE {
		return binary.LittleEndian
	}
	return binary.BigEndian
}

func appendRune(out []byte, enc charset, r rune) []byte {
	switch enc {
	case utf8Encoding:
		return utf8.AppendRune(out, r)
	case utf16Generic, utf16BE, utf16LE:
		order := byteOrder(enc)
		if r <= 0xffff {
			return order.AppendUint16(out, uint16(r))
		}
		high, low := utf16.EncodeRune(r)
		return order.AppendUint16(order.AppendUint16(out, uint16(high)), uint16(low))
	case utf32Generic, utf32BE, utf32LE:
		return byteOrder(enc).AppendUint32(out, uint32(r))
	default:
		return append(out, singleByte(enc, r))
	}
}

var latin9Bytes = [...]byte{0xa4, 0xa6, 0xa8, 0xb4, 0xb8, 0xbc, 0xbd, 0xbe}
var latin9Runes = [...]rune{'€', 'Š', 'š', 'Ž', 'ž', 'Œ', 'œ', 'Ÿ'}
var cp1252 = [...]rune{
	'€', '\u0081', '‚', 'ƒ', '„', '…', '†', '‡', 'ˆ', '‰', 'Š', '‹', 'Œ', '\u008d', 'Ž', '\u008f',
	'\u0090', '‘', '’', '“', '”', '•', '–', '—', '˜', '™', 'š', '›', 'œ', '\u009d', 'ž', 'Ÿ',
}

func singleRune(enc charset, b byte) rune {
	switch enc {
	case ascii:
		if b >= 128 {
			return utf8.RuneError
		}
	case latin9:
		for i, replaced := range latin9Bytes {
			if b == replaced {
				return latin9Runes[i]
			}
		}
	case windows1252:
		if b >= 0x80 && b < 0xa0 {
			return cp1252[b-0x80]
		}
	}
	return rune(b)
}

func singleByte(enc charset, r rune) byte {
	if r < 128 {
		return byte(r)
	}
	if r <= 255 && singleRune(enc, byte(r)) == r {
		return byte(r)
	}
	switch enc {
	case latin9:
		for i, value := range latin9Runes {
			if value == r {
				return latin9Bytes[i]
			}
		}
	case windows1252:
		for i, value := range cp1252 {
			if value == r {
				return byte(i + 0x80)
			}
		}
	}
	return '?'
}

type streamTransform func(data []byte, final bool, emit func([]byte) error) error

type filterReader struct {
	input     io.Reader
	transform streamTransform
	output    bytes.Buffer
	err       error
}

func (r *filterReader) Read(p []byte) (int, error) {
	if len(p) == 0 {
		return 0, nil
	}
	var input [4096]byte
	for empty := 0; r.output.Len() == 0 && r.err == nil; {
		n, readErr := r.input.Read(input[:])
		if readErr != nil {
			r.err = readErr
		}
		if n == 0 && readErr == nil {
			empty++
			if empty >= 100 {
				r.err = io.ErrNoProgress
			}
			continue
		}
		empty = 0
		if err := r.transform(input[:n], errors.Is(readErr, io.EOF), func(p []byte) error {
			_, _ = r.output.Write(p)
			return nil
		}); err != nil {
			r.err = err
		}
	}
	if r.output.Len() > 0 {
		return r.output.Read(p)
	}
	return 0, r.err
}

type filterWriter struct {
	out       io.Writer
	transform streamTransform
	err       error
	closed    bool
}

func (w *filterWriter) emit(p []byte) error {
	n, err := w.out.Write(p)
	if err == nil && n != len(p) {
		return io.ErrShortWrite
	}
	return err
}

func (w *filterWriter) Write(data []byte) (int, error) {
	if w.closed {
		return 0, io.ErrClosedPipe
	}
	if w.err == nil {
		w.err = w.transform(data, false, w.emit)
	}
	if w.err != nil {
		return 0, w.err
	}
	return len(data), nil
}

func (w *filterWriter) Close() error {
	if !w.closed && w.err == nil {
		w.err = w.transform(nil, true, w.emit)
	}
	w.closed = true
	return w.err
}
