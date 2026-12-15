# CSV security

Understand the trust boundaries, spreadsheet formula-injection protections, resource bounds, and HTTP header checks enforced by `laravel-go-csv`.

## Trust boundaries

Treat every uploaded or external CSV byte stream, download filename derived from user input, and user-supplied cell value as untrusted. Review the full threat model in [`design/threat-model.md`](../design/threat-model.md).

## Spreadsheet formula injection

`laravelcsv.StreamDownload` installs `csv.DefaultStrictEscapeFormula()` after the producer’s
formatters and before validators. Its default empty escape byte doubles embedded quotes.
With the guard enabled, use `QuotingMinimal`, `QuotingAll`, or `QuotingNonNumeric`
and LF or CRLF line endings. The guard locks the configured delimiter and enclosure.
Use the same dialect in the spreadsheet importer.
Pass `laravelcsv.WithoutEscapeFormula()` for machine-to-machine exports that require unchanged cell values.

The strict guard prefixes a cell with an apostrophe if it starts with a UTF-8 BOM or an apostrophe,
or if it encounters a formula trigger after leading Unicode whitespace, BOMs, or
U+200B, U+200C, U+200D, or U+2060. It treats `=`, `-`, `+`, `@`, tab, carriage return,
line feed, vertical tab, form feed, and `＝`, `－`, `＋`, `＠` as triggers. `UnescapeRecord`
recovers the original cell bytes. Use `StrictEscapeFormula("|")` to add a single-byte trigger.
Tests check boundaries and prefix preservation with Go’s RFC 4180 reader. Verify import behavior
with the spreadsheet applications and import settings your users rely on.

`laravelcsv.Download` streams an existing source verbatim. To prepare that source, install the
guard on the core writer and check both configuration errors.

```go
writer := csv.NewWriter(output)
if err := writer.SetEscape(""); err != nil {
	return err
}
if err := writer.SetFormulaGuard(csv.DefaultStrictEscapeFormula()); err != nil {
	return err
}
```

`csv.EscapeFormula{}` and `csv.NewEscapeFormula` provide the PHP-compatible first-byte behavior.

## Unbounded input and resource limits

`csv.DefaultLimits()` protects parsers, buffered readers, and queries against memory exhaustion from adversarial inputs (such as unclosed quoted fields spanning gigabytes or rows with millions of delimiters):

| Limit | Default | Protects against |
| --- | --- | --- |
| `MaxFieldBytes` | 10 MiB | Single unclosed or oversized field |
| `MaxRecordBytes` | 64 MiB | Oversized raw row |
| `MaxFieldsPerRecord` | 100,000 | Million-column delimiter bombs |
| `MaxInputBytes` | 256 MiB | Buffered input, tabular materialization, and encoded JSON rows |
| `MaxSortRecords` | 1,000,000 | Unbounded memory during `Statement.OrderBy*` |
| `MaxRegexLength` | 4,096 bytes | Oversized regex patterns in `ComparisonRegexp` |

Exceeding a limit returns `csv.ErrLimitExceeded`. `NewStreamReader` and
`laravelcsv.StreamFromUpload` enforce the parser’s per-field and per-record limits.
Resolving a non-zero header offset can buffer preceding records under `MaxInputBytes`.
Set an ingress request-size quota to cap the total size accepted by `StreamFromUpload`.
`Writer` buffers one serialized row at a time. The producer bounds row sizes independently
of parser `Limits`.

## File opens and upload safety

- On Unix, `NewReaderFromPath`, `laravelcsv.FromUpload`, and `laravelcsv.StreamFromUpload` open files with `O_NONBLOCK|O_CLOEXEC` and check `info.Mode().IsRegular()`, rejecting FIFOs, directories, sockets, and device nodes with `csv.ErrUnavailableStream`.
- Never pass untrusted user-controlled paths directly to `NewReaderFromPath`; allowlist paths in application code or accept multipart uploads through `*web.Upload`.

## HTTP downloads and markup conversion

- `csv.DownloadHeaders` rejects empty media types, `\r`, `\n`, and `\x00` in media types or filenames, and `/` or `\` in filenames. `laravelcsv` additionally validates RFC media-type syntax and sets `X-Content-Type-Options: nosniff` on every download and HTML response.
- `HTMLConverter` and `XMLConverter` escape all text nodes and attributes, validate element and attribute names, and reject unsafe HTML attributes (`on*`, `style`, `src`, `href`, etc.).
- `ComparisonRegexp` and `ComparisonNotRegexp` use Go's RE2 engine, which guarantees linear-time matching with no catastrophic backtracking.

## Reporting vulnerabilities

See the [security policy](../SECURITY.md) for reporting vulnerabilities privately.
