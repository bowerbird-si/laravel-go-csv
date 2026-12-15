# CSV security

Understand the trust boundaries, spreadsheet formula-injection protections, resource bounds, and HTTP header checks enforced by `laravel-go-csv`.

## Trust boundaries

Treat every uploaded or external CSV byte stream, download filename derived from user input, and user-supplied cell value as untrusted. Review the full threat model in [`design/threat-model.md`](../design/threat-model.md).

## Spreadsheet formula injection

Spreadsheet applications can evaluate cells starting with `=`, `+`, `-`, `@`, tab (`\t`), carriage return (`\r`), or leading whitespace followed by a formula trigger.

- **`laravelcsv.StreamDownload`** applies `csv.DefaultStrictEscapeFormula()` automatically so untrusted rows are neutralized before reaching spreadsheet users. Pass `laravelcsv.WithoutEscapeFormula()` only for raw machine-to-machine exports.
- **`laravelcsv.Download`** streams bytes already prepared by its `ByteSource`, so attach a formula escaper while building the writer before calling `Download`.
- **Core `csv.Writer`** does not enable formula escaping by default (matching `league/csv` 9.31.1). Attach the strict formatter before writing spreadsheet exports:

```go
formulas := csv.DefaultStrictEscapeFormula()
writer := csv.NewWriter(output)
writer.AddFormatter(formulas.EscapeRecord)
```

`csv.DefaultStrictEscapeFormula()` prefixes cells whose first non-ASCII-whitespace byte is a formula trigger (`=`, `-`, `+`, `@`, `\t`, `\r`, `\n`), cells starting with `\n`, `\v`, or `\f`, and cells starting with the escape prefix (`'`) so `UnescapeRecord` can recover the original cell losslessly. Use `csv.StrictEscapeFormula("|")` to add extra single-byte triggers. Use `csv.EscapeFormula{}` or `csv.NewEscapeFormula` when you need exact `league/csv` 9.31.1 first-byte trigger behaviour.

## Unbounded input and resource limits

`csv.DefaultLimits()` protects parsers, buffered readers, and queries against memory exhaustion from adversarial inputs (such as unclosed quoted fields spanning gigabytes or rows with millions of delimiters):

| Limit | Default | Protects against |
| --- | --- | --- |
| `MaxFieldBytes` | 10 MiB | Single unclosed or oversized field |
| `MaxRecordBytes` | 64 MiB | Oversized raw row |
| `MaxFieldsPerRecord` | 100,000 | Million-column delimiter bombs |
| `MaxInputBytes` | 256 MiB | Buffered `NewReaderFromReader`, `NewReaderFromPath`, `FromUpload`, and `ToString` |
| `MaxSortRecords` | 1,000,000 | Unbounded memory during `Statement.OrderBy*` |
| `MaxRegexLength` | 4,096 bytes | Oversized regex patterns in `ComparisonRegexp` |

Exceeding any limit fails closed with `csv.ErrLimitExceeded`. Prefer `NewStreamReader` and `laravelcsv.StreamFromUpload` for large uploads so memory stays proportional to a single record.

## File opens and upload safety

- On Unix, `NewReaderFromPath`, `laravelcsv.FromUpload`, and `laravelcsv.StreamFromUpload` open files with `O_NONBLOCK|O_CLOEXEC` and check `info.Mode().IsRegular()`, rejecting FIFOs, directories, sockets, and device nodes with `csv.ErrUnavailableStream`.
- Never pass untrusted user-controlled paths directly to `NewReaderFromPath`; allowlist paths in application code or accept multipart uploads through `*web.Upload`.

## HTTP downloads and markup conversion

- `csv.DownloadHeaders` rejects empty media types, `\r`, `\n`, and `\x00` in media types or filenames, and `/` or `\` in filenames. `laravelcsv` additionally validates RFC media-type syntax and sets `X-Content-Type-Options: nosniff` on every download and HTML response.
- `HTMLConverter` and `XMLConverter` escape all text nodes and attributes, validate element and attribute names, and reject unsafe HTML attributes (`on*`, `style`, `src`, `href`, etc.).
- `ComparisonRegexp` and `ComparisonNotRegexp` use Go's RE2 engine, which guarantees linear-time matching with no catastrophic backtracking.

## Reporting vulnerabilities

See the [security policy](../SECURITY.md) for reporting vulnerabilities privately.
