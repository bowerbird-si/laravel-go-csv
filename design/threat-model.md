# Threat model

`laravel-go-csv` parses untrusted CSV uploads and streams, queries and transforms tabular records, converts records to CSV, HTML, XML, and JSON, and writes HTTP download headers and streamed responses in Laravel for Go.

## Trust boundaries

| Trusted | Untrusted |
| --- | --- |
| Application configuration (delimiter, enclosure, escape, quoting mode, `Limits`, `EscapeFormula` configuration, header offsets, `Statement` queries written by application code) | Uploaded or imported CSV byte streams, filenames from user input, cell values originating from end users or external feeds |
| Trusted local file paths passed explicitly by server code | Malformed CSV syntax (unclosed quotes, huge lines, millions of columns, NUL bytes, invalid UTF-8/UTF-16/UTF-32 sequences, split multibyte sequences, mixed line endings) |
| Server-controlled HTTP response status and headers | User-supplied download filenames, user-supplied query regex patterns, or cell values rendered into spreadsheets, HTML tables, or XML |

Adversaries:

- An external user uploading or submitting CSV rows containing spreadsheet formulas (`=CMD|...`, `+1+1`, `-2+3`, `@SUM(...)`, `\t=...`, `\r=...`) designed to execute when an administrator opens an exported CSV in Excel, LibreOffice Calc, or Google Sheets.
- A remote uploader submitting an adversarial CSV payload: an unclosed quoted field spanning gigabytes, a single record with millions of empty delimiters (`,,,,...`), a file with a huge total size, or an input that triggers excessive memory materialization during sorting or buffering.
- An attacker supplying crafted download filenames or content types containing CR/LF (`\r`, `\n`), NUL (`\x00`), path separators (`/`, `\`), or quotes to inject HTTP headers or break `Content-Disposition` parsing.
- An attacker supplying a crafted RFC 7111 fragment expression or query regex pattern designed to cause catastrophic backtracking (ReDoS), integer overflow on huge 1-based row/column numbers, or out-of-memory allocation.
- An attacker supplying cell values containing HTML/XML metacharacters (`<`, `>`, `&`, `"`, `'`) or invalid XML/HTML element or attribute names when exporting via `HTMLConverter` or `XMLConverter`.

## Assets

- **Spreadsheet consumer safety:** protected exports preserve cell boundaries, enforce valid UTF-8 fields and ASCII delimiters, and prefix known formula triggers. Cell-level escaping via `EscapeFormula.EscapeRecord` restores original bytes through `UnescapeRecord`; the writer's first-row `sep=` directive safeguard under `SetFormulaGuard` is a one-way export safeguard not reversed by `UnescapeRecord`.
- **Server memory and CPU availability:** parsing and tabular operations enforce `Limits`. Charset and delimiter filters process chunks, query regular expressions use RE2, and downloads buffer one serialized CSV row at a time.
- **HTTP response integrity:** download headers must never allow CR/LF/NUL header injection or path traversal characters in `Content-Disposition` filenames, and Laravel download responses must set `X-Content-Type-Options: nosniff`.
- **Output markup integrity:** `HTMLConverter` and `XMLConverter` must properly escape all text nodes and attribute values and validate element/attribute names before emitting markup.
- **Worker availability on file opens:** opening files on Unix must not block indefinitely on FIFOs or non-regular special files.

## Threats and mitigations

| Threat | Mitigation | Where |
| --- | --- | --- |
| CSV / spreadsheet formula injection (`=`, `+`, `-`, `@`, `sep=`, and spreadsheet control bytes) | The default core formatter guards the first byte as in `league/csv` 9.31.1. Strict escaping guards any leading UTF-8 BOM and checks for ASCII and full-width triggers after skipping Unicode whitespace and specified zero-width characters. Both escape the prefix itself so `UnescapeRecord` recovers the original cells. `Writer.SetFormulaGuard` additionally enforces double-quote enclosure, ASCII delimiters, valid UTF-8 fields (blocking raw non-UTF-8 BOM injection at byte zero), UTF-8 or no output BOM, and one-way first-row `sep=` neutralization across single- and multi-field records. Independent RFC 4180 parsing tests verify output boundaries and prefix preservation. Laravel installs the strict guard after producer formatters, with doubled quotes and minimal, all, or non-numeric quoting. | `escape_formula.go`, `writer.go`, `laravelcsv/` |
| Memory exhaustion from huge fields, huge records, or unclosed quotes | `Limits` enforces finite defaults on every parser and stream reader: `MaxFieldBytes` (10 MiB), `MaxRecordBytes` (64 MiB), `MaxFieldsPerRecord` (100,000), `MaxInputBytes` (256 MiB for buffered reads), and `MaxSortRecords` (1,000,000 for `Statement.OrderBy`). Exceeding any limit fails closed with `ErrLimitExceeded`. `NewStreamReader` is single-pass and resolving a non-zero header offset can buffer preceding records under `MaxInputBytes`. `StreamFromUpload` enforces per-record limits and relies on the request ingress for a total body quota. The writer buffers each serialized row and the caller bounds row sizes. | `limits.go`, `parser.go`, `reader.go`, `statement.go` |
| Blocking worker goroutines on FIFOs or special files | On Unix, `NewReaderFromPath` and `laravelcsv.FromUpload` open files with `O_NONBLOCK\|O_CLOEXEC` and validate `fstat` (`Mode().IsRegular()`) before reading, rejecting FIFOs, directories, sockets, and device nodes with `ErrUnavailableStream`. | `file_unix.go`, `file_other.go`, `laravelcsv/upload.go` |
| HTTP header injection or path separators in download filenames | `DownloadHeaders` rejects empty `contentType`, any `\r`, `\n`, or `\x00` in `contentType` or `filename`, and `/` or `\` in `filename`. It produces RFC 6266 `Content-Disposition` with an ASCII fallback and lowercase percent-encoded `filename*=UTF-8''...`. `laravelcsv` additionally sets `X-Content-Type-Options: nosniff`. | `headers.go`, `laravelcsv/response.go` |
| ReDoS or huge regex memory consumption in `Statement` queries | `ComparisonRegexp` and `ComparisonNotRegexp` use Go's stdlib `regexp` (RE2, linear-time O(n), no catastrophic backtracking) and reject patterns exceeding `Limits.MaxRegexLength` (default 4096 bytes) or invalid regex syntax. | `query.go` |
| Integer overflow or huge slice allocation in RFC 7111 `FragmentFinder` | `FragmentFinder` parses 1-based positions strictly with overflow checks, clamps column ranges to the actual column count (`nbColumns`), and rejects invalid ranges without allocating unbounded slices. | `fragment.go` |
| XSS or XML injection in `HTMLConverter` / `XMLConverter` | All text content and attribute values are escaped using HTML/XML escaping; table `id` rejects whitespace; HTML/XML element and attribute names are validated against strict XML Name grammar before emission; `HTMLConverter.Tr` and `HTMLConverter.Td` additionally reject attributes that can run scripts or load resources (`on*`, `style`, `src`, `href`, etc.). | `converters.go` |
| Malformed multibyte sequences or split runes in `CharsetConverter` | `CharsetConverter` handles UTF-8, UTF-16BE/LE, UTF-32BE/LE, ASCII, ISO-8859-1, ISO-8859-15, and Windows-1252 in pure Go stdlib with bounded chunk tail buffering and deterministic replacement on invalid bytes, without panicking on truncated input. | `charset.go` |
| Parser crashes or infinite loops on adversarial CSV, BOM, fragment, or header inputs | Native Go fuzz targets cover CSV record parsing (RFC 4180 and escape modes), `EscapeFormula` round-trip invariants, `CharsetConverter` transcoding, `FragmentFinder` expression parsing, `DownloadHeaders`, `BOM` detection, delimiter swapping across chunk boundaries, and strict formula exports with committed seed corpora. | `fuzz_test.go`, `testdata/fuzz/` |

## Assumptions

- Set an empty escape byte and install `DefaultStrictEscapeFormula` using `SetFormulaGuard` on a core writer for spreadsheet exports. The Laravel adapter applies it to `StreamDownload` automatically. Machine-to-machine callers can use `WithoutEscapeFormula()` to retain raw cells. A direct `Download` streams the source bytes, so enable the guard when building its source. Verify how target spreadsheet applications import the resulting dialect.
- Applications calling `NewReaderFromPath` are responsible for path authorization (never passing untrusted user paths directly without allowlisting).
- `Statement` queries using user-supplied column names or values still rely on application-level authorization for which columns/rows a caller is permitted to read.

## Pre-release verification

Before releasing, run the independent `review-port` audit, the independent security review, all conformance and security tests, and the Go fuzz targets over their seed corpora.
