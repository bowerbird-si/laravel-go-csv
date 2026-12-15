package laravelcsv

import (
	"bufio"
	"fmt"
	"io"
	"mime"
	"net/http"
	"reflect"
	"slices"
	"strings"

	"go.laravel.com/web"

	"github.com/bowerbird-si/laravel-go-csv"
)

const csvContentType = "text/csv"

// ByteSource writes a League CSV download body. Both [*csv.Reader] and a
// buffered [*csv.Writer] implement it.
type ByteSource interface {
	WriteTo(io.Writer) (int64, error)
}

// Download streams a League CSV reader or buffered writer as text/csv.
// An empty filename omits Content-Disposition. See [ExampleDownload].
func Download(filename string, src ByteSource) (*web.Response, error) {
	return DownloadWithContentType(filename, csvContentType, src)
}

// DownloadWithContentType streams a League CSV export with explicit media type,
// like League CSV HttpHeaders::forFileDownload. For example, use
// "text/csv; charset=utf-8" to declare the export's encoding.
func DownloadWithContentType(filename, contentType string, src ByteSource) (*web.Response, error) {
	if isNil(src) {
		return nil, fmt.Errorf("%w: nil download source", csv.ErrInvalidArgument)
	}
	return streamResponse(filename, contentType, func(w io.Writer) error {
		_, err := src.WriteTo(w)
		return err
	})
}

// StreamOption overrides the League CSV settings for a [StreamDownload] call.
type StreamOption func(*streamConfig)

type streamConfig struct {
	Config
	flushThreshold *int
	contentType    string
}

// WithDelimiter overrides League CSV Writer::setDelimiter, for example ";".
func WithDelimiter(value string) StreamOption {
	return func(c *streamConfig) { c.Delimiter = value }
}

// WithEnclosure overrides League CSV Writer::setEnclosure, for example "'".
func WithEnclosure(value string) StreamOption {
	return func(c *streamConfig) { c.Enclosure = value }
}

// WithEscape overrides League CSV Writer::setEscape. An empty value disables
// the proprietary escape byte.
func WithEscape(value string) StreamOption {
	return func(c *streamConfig) { c.Escape = value }
}

// WithEndOfLine overrides League CSV Writer::setEndOfLine, for example "\r\n".
func WithEndOfLine(value string) StreamOption {
	return func(c *streamConfig) { c.EndOfLine = value }
}

// WithQuoting overrides the League CSV quoting mode, for example [csv.QuotingAll].
func WithQuoting(value csv.Quoting) StreamOption {
	return func(c *streamConfig) { c.Quoting = value }
}

// WithOutputBOM overrides League CSV Writer::setOutputBOM. It writes the marker
// as-is, so use [csv.BOMUTF8] for UTF-8 data.
func WithOutputBOM(value csv.BOM) StreamOption {
	return func(c *streamConfig) { c.OutputBOM = value }
}

// WithEscapeFormula installs a League CSV EscapeFormula formatter. Pass
// csv.EscapeFormula{} to use an apostrophe prefix.
func WithEscapeFormula(value csv.EscapeFormula) StreamOption {
	return func(c *streamConfig) {
		c.EscapeFormulas = true
		c.FormulaEscape = value
	}
}

// WithoutEscapeFormula disables League CSV EscapeFormula for this stream.
// Use it for machine-to-machine exports that require unchanged cell values.
func WithoutEscapeFormula() StreamOption {
	return func(c *streamConfig) { c.EscapeFormulas = false }
}

// WithFlushThreshold sets League CSV Writer::setFlushThreshold to a positive
// number of rows. The stream also flushes when its byte buffer fills.
func WithFlushThreshold(rows int) StreamOption {
	return func(c *streamConfig) { c.flushThreshold = &rows }
}

// WithContentType overrides the media type used by League CSV download
// headers, for example "text/csv; charset=utf-8".
func WithContentType(value string) StreamOption {
	return func(c *streamConfig) { c.contentType = value }
}

// StreamDownload exports League CSV rows as produce writes them. Options and
// headers are checked before produce runs. See [ExampleStreamDownload].
func StreamDownload(filename string, produce func(w *csv.Writer) error, opts ...StreamOption) (*web.Response, error) {
	return From(nil).StreamDownload(filename, produce, opts...)
}

// StreamDownload streams League CSV rows using the application's writer
// settings. Options override those defaults in order.
func (s *Service) StreamDownload(filename string, produce func(w *csv.Writer) error, opts ...StreamOption) (*web.Response, error) {
	if produce == nil {
		return nil, fmt.Errorf("%w: nil CSV producer", csv.ErrInvalidArgument)
	}
	cfg := streamConfig{Config: s.config, contentType: csvContentType}
	for _, opt := range opts {
		if opt == nil {
			return nil, fmt.Errorf("%w: nil CSV stream option", csv.ErrInvalidArgument)
		}
		opt(&cfg)
	}
	w, err := cfg.writer(io.Discard)
	if err != nil {
		return nil, err
	}
	if err := w.SetFlushThreshold(cfg.flushThreshold); err != nil {
		return nil, err
	}

	return streamResponse(filename, cfg.contentType, func(out io.Writer) error {
		if cfg.flushThreshold != nil {
			out = bufio.NewWriter(out)
		}
		w, err := cfg.writer(out)
		if err != nil {
			return err
		}
		if err := w.SetFlushThreshold(cfg.flushThreshold); err != nil {
			return err
		}
		if cfg.OutputBOM != csv.BOMNone {
			n, err := io.WriteString(out, string(cfg.OutputBOM))
			if err != nil {
				return err
			}
			if n != cfg.OutputBOM.Length() {
				return io.ErrShortWrite
			}
		}
		if err := produce(w); err != nil {
			return err
		}
		return w.Flush()
	})
}

// DownloadJSON streams League CSV JsonConverter::save output. For example, a
// converter configured with [csv.JsonFormatNdJson] uses application/x-ndjson.
func DownloadJSON(filename string, converter *csv.JsonConverter, td csv.TabularData, header ...string) (*web.Response, error) {
	if converter == nil || isNil(td) {
		return nil, fmt.Errorf("%w: nil JSON converter or tabular data", csv.ErrInvalidArgument)
	}
	c := *converter
	var contentType string
	switch c.OutputFormat() {
	case csv.JsonFormatStandard:
		contentType = "application/json; charset=utf-8"
	case csv.JsonFormatNdJsonHeader:
		if len(header) == 0 {
			return nil, fmt.Errorf("%w: NDJSON header must be explicitly supplied", csv.ErrInvalidArgument)
		}
		contentType = "application/x-ndjson; charset=utf-8"
	case csv.JsonFormatNdJson, csv.JsonFormatNdJsonHeaderLess:
		contentType = "application/x-ndjson; charset=utf-8"
	default:
		return nil, fmt.Errorf("%w: unknown JSON format", csv.ErrInvalidArgument)
	}
	header = slices.Clone(header)
	return streamResponse(filename, contentType, func(w io.Writer) error {
		_, err := c.Save(td, w, header...)
		return err
	})
}

// DownloadXML renders League CSV XMLConverter::convert output with optional
// indentation. Use formatOutput=true to indent the rows and fields.
func DownloadXML(filename string, converter *csv.XMLConverter, td csv.TabularData, formatOutput bool) (*web.Response, error) {
	if converter == nil || isNil(td) {
		return nil, fmt.Errorf("%w: nil XML converter or tabular data", csv.ErrInvalidArgument)
	}
	headers, err := downloadHeaders(filename, "application/xml; charset=utf-8")
	if err != nil {
		return nil, err
	}
	convert := converter.Convert
	if formatOutput {
		convert = converter.ConvertFormatted
	}
	body, err := convert(td)
	if err != nil {
		return nil, err
	}
	return withHeaders(web.Text(body), headers), nil
}

// HTMLResponse renders a League CSV HTMLConverter::convert table. Pass nil
// for header and footer to render only the data rows.
func HTMLResponse(converter *csv.HTMLConverter, td csv.TabularData, header, footer []string) (*web.Response, error) {
	if converter == nil || isNil(td) {
		return nil, fmt.Errorf("%w: nil HTML converter or tabular data", csv.ErrInvalidArgument)
	}
	body, err := converter.Convert(td, header, footer)
	if err != nil {
		return nil, err
	}
	return web.HTML(body).WithHeader("X-Content-Type-Options", "nosniff"), nil
}

// Download streams a League CSV reader or buffered writer. The source supplies
// the complete body, including any BOM and formula escaping.
func (*Service) Download(filename string, src ByteSource) (*web.Response, error) {
	return Download(filename, src)
}

// DownloadWithContentType streams a League CSV export with explicit media type.
func (*Service) DownloadWithContentType(filename, contentType string, src ByteSource) (*web.Response, error) {
	return DownloadWithContentType(filename, contentType, src)
}

// DownloadJSON streams a League CSV JsonConverter export.
func (*Service) DownloadJSON(filename string, converter *csv.JsonConverter, td csv.TabularData, header ...string) (*web.Response, error) {
	return DownloadJSON(filename, converter, td, header...)
}

// DownloadXML renders a League CSV XMLConverter export.
func (*Service) DownloadXML(filename string, converter *csv.XMLConverter, td csv.TabularData, formatOutput bool) (*web.Response, error) {
	return DownloadXML(filename, converter, td, formatOutput)
}

// HTMLResponse renders a League CSV HTMLConverter table.
func (*Service) HTMLResponse(converter *csv.HTMLConverter, td csv.TabularData, header, footer []string) (*web.Response, error) {
	return HTMLResponse(converter, td, header, footer)
}

func streamResponse(filename, contentType string, produce func(io.Writer) error) (*web.Response, error) {
	headers, err := downloadHeaders(filename, contentType)
	if err != nil {
		return nil, err
	}
	return withHeaders(web.Stream(produce), headers), nil
}

func downloadHeaders(filename, contentType string) (http.Header, error) {
	headers, err := csv.DownloadHeaders(filename, contentType)
	if err != nil {
		return nil, err
	}
	mediaType, _, err := mime.ParseMediaType(contentType)
	control := strings.IndexFunc(contentType, func(r rune) bool {
		return (r < ' ' && r != '\t') || r == 0x7f
	})
	if err != nil || !strings.Contains(mediaType, "/") || control != -1 {
		return nil, fmt.Errorf("%w: invalid download media type", csv.ErrInvalidArgument)
	}
	headers.Set("Content-Type", contentType)
	headers.Set("X-Content-Type-Options", "nosniff")
	return headers, nil
}

func withHeaders(res *web.Response, headers http.Header) *web.Response {
	for key, values := range headers {
		res.Header[key] = values
	}
	return res
}

func isNil(value any) bool {
	v := reflect.ValueOf(value)
	switch v.Kind() {
	case reflect.Invalid:
		return true
	case reflect.Chan, reflect.Func, reflect.Map, reflect.Pointer, reflect.Slice:
		return v.IsNil()
	default:
		return false
	}
}
