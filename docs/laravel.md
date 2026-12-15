# Laravel integration

Integrate `laravel-go-csv` with Laravel for Go `v0.3.0` for application-wide CSV defaults, formula-safe streaming downloads, JSON/XML/HTML exports, and bounded multipart upload parsing.

## Package registration and configuration

Import `github.com/bowerbird-si/laravel-go-csv/laravelcsv` and register `laravelcsv.New()` in `laravel.Options.Packages`:

```go
app, err := laravel.New(laravel.Options{
	Packages: []laravel.Package{
		laravelcsv.New(func(cfg *laravelcsv.Config) {
			cfg.Delimiter = ";"
			cfg.EndOfLine = "\r\n"
			cfg.OutputBOM = csv.BOMUTF8
		}),
	},
})
```

`DefaultConfig()` sets:

| Field | Default | Meaning |
| --- | --- | --- |
| `Delimiter` | `","` | Field separator |
| `Enclosure` | `"\""` | Field quote byte |
| `Escape` | `""` | Double embedded enclosure bytes |
| `EndOfLine` | `"\n"` | Row terminator |
| `Quoting` | `csv.QuotingMinimal` | Writer quoting mode |
| `OutputBOM` | `csv.BOMNone` | Optional leading BOM on streamed downloads |
| `EscapeFormulas` | `true` | Applies formula-injection escaping on `StreamDownload` |
| `FormulaEscape` | `csv.DefaultStrictEscapeFormula()` | Strict formula escaper used when `EscapeFormulas` is true |
| `Limits` | `csv.DefaultLimits()` | Bounds for upload parsing and buffering |

Invalid configuration (such as a multi-byte delimiter, empty `EndOfLine`, negative limits, or `QuotingEscapeOnly` with an empty escape byte) fails `Register` at application startup.

Inside route handlers, retrieve the configured service with `laravelcsv.From(r)` or read the config directly with `laravelcsv.ConfigFrom(r)`. Calling top-level helpers like `laravelcsv.StreamDownload` uses `DefaultConfig()`.

## Streaming CSV downloads

### `StreamDownload`

`StreamDownload(filename, produce, opts...)` streams rows directly to the HTTP response via `web.Stream` without buffering the whole CSV in memory:

- Validates all options and RFC 6266 download headers before starting the stream.
- Sets `Content-Type: text/csv`, `Content-Disposition` (with ASCII fallback and `filename*=UTF-8''...` when needed), `Content-Transfer-Encoding: binary`, `Content-Description: File Transfer`, and `X-Content-Type-Options: nosniff`.
- Applies the [strict formula guard](security.md#spreadsheet-formula-injection) after the producer’s formatters and before validation. Protected streams require an empty escape byte and `QuotingMinimal`, `QuotingAll`, or `QuotingNonNumeric`, and LF or CRLF line endings. The producer uses the configured delimiter and enclosure. Pass `laravelcsv.WithoutEscapeFormula()` for machine-to-machine pipelines that require raw cell values.

Available `StreamOption` overrides:

- `WithDelimiter`, `WithEnclosure`, `WithEscape`, `WithEndOfLine`, `WithQuoting`
- `WithOutputBOM`, `WithFlushThreshold`, `WithContentType`
- `WithEscapeFormula(csv.EscapeFormula)`, `WithoutEscapeFormula()`

The writer buffers one serialized row at a time. Size producer output independently of the parser’s `Limits` settings.

### `Download` and `DownloadWithContentType`

`Download(filename, src)` streams an existing `ByteSource` (such as a `*csv.Reader` or buffered `*csv.Writer`). Because `Download` streams pre-built bytes verbatim, install `SetFormulaGuard` while building the source if the download is intended for spreadsheet users.

## JSON, XML, and HTML responses

- `DownloadJSON(filename, converter, td, header...)` streams `application/json; charset=utf-8` (for `JsonFormatStandard`) or `application/x-ndjson; charset=utf-8` (for NDJSON formats) with validated download headers and `nosniff`.
- `DownloadXML(filename, converter, td, formatOutput)` returns an `application/xml; charset=utf-8` download response.
- `HTMLResponse(converter, td, header, footer)` returns a `text/html; charset=utf-8` `*web.Response` with `X-Content-Type-Options: nosniff`.

## Parsing uploaded CSV files

Use `FromUpload` or `StreamFromUpload` with a `*web.Upload` bound from a multipart request:

- `FromUpload(upload, opts...)` validates that `upload` is non-nil and points to a regular file (`O_NONBLOCK|O_CLOEXEC` + `fstat` on Unix), reads it under `Limits.MaxInputBytes`, closes the descriptor, and returns a replayable `*csv.Reader`.
- `StreamFromUpload(upload, opts...)` validates the file descriptor and returns a single-pass streaming `*csv.Reader` plus an `io.Closer` so multi-megabyte uploads can be processed row by row without buffering the entire file. Always `defer closer.Close()`. The stream enforces limits per field and per record. Set a total multipart body limit at ingress. Resolving a non-zero header offset can buffer earlier records under `MaxInputBytes`.

## 32-bit build note

The root `csv` package builds and tests cleanly on `GOARCH=386`. The `laravelcsv` adapter imports `go.laravel.com v0.3.0`, whose `pagination` subpackage overflows 32-bit `int`, so `laravelcsv` targets 64-bit platforms.
