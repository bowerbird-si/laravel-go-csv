# Troubleshooting

Diagnose common sentinel errors, streaming pitfalls, encoding mismatches, and spreadsheet formatting quirks in `laravel-go-csv`.

## Error reference

| Sentinel error | Typical cause | Fix |
| --- | --- | --- |
| `csv.ErrInvalidArgument` | Multi-byte delimiter/enclosure, `QuotingEscapeOnly` with empty escape, `QuotingNonNumeric` with `.` delimiter/enclosure, negative offset or limit `< -1`, invalid BOM, invalid download filename (`/`, `\`, CR/LF, NUL) or media type, or unsafe HTML attribute name | Check the wrapped error detail and pass valid single-byte controls, non-negative offsets, or a clean RFC 6266 filename without path separators. |
| `csv.ErrSyntax` | `HeaderOffset` points past EOF or to an empty record, or header contains duplicate column names | Verify the CSV has a non-empty unique header row at the configured offset, or supply explicit column names to `Records(header...)`. |
| `csv.ErrLimitExceeded` | Input exceeded `MaxFieldBytes`, `MaxRecordBytes`, `MaxFieldsPerRecord`, `MaxInputBytes`, `MaxSortRecords`, or `MaxRegexLength` | Reject adversarial uploads, switch from `FromUpload` to `StreamFromUpload` for large files, or raise the specific bound with `csv.WithLimits`. |
| `csv.ErrUnavailableStream` | Re-iterating a single-pass `NewStreamReader`, passing a `nil` reader/upload, calling `DelimiterStats` on a stream reader, or opening a non-regular file (FIFO, directory, socket) | Use `NewReaderFromReader`/`NewReaderFromString` when you need multiple passes, and pass regular files to `NewReaderFromPath` or `FromUpload`. |
| `csv.ErrCannotInsertRecord` | A `Writer` validator (such as `ColumnConsistency`) rejected a record, or the underlying `io.Writer` returned an error | Match with `errors.As(err, &insertErr)` on `*csv.CannotInsertRecordError` to inspect `insertErr.Validator`, `insertErr.Record`, and `insertErr.Cause`. |
| `csv.ErrFragmentNotFound` | `FragmentFinder.FindFirstOrFail` or `MatchingFirstOrFail` received an invalid RFC 7111 expression or matched zero rows | Validate the fragment expression (`row=`, `col=`, `cell=` with 1-based indices) or use `FindFirst` when an empty match is expected. |

## Frequent issues

### Excel displays accented UTF-8 characters incorrectly

**Cause:** Excel on Windows assumes the system ANSI code page unless a UTF-8 BOM is present at the start of the file.

**Fix:** Set `laravelcsv.WithOutputBOM(csv.BOMUTF8)` on `StreamDownload` (or `writer.SetOutputBOM(csv.BOMUTF8)` on `NewBufferWriter`) and `Content-Type: text/csv; charset=utf-8`.

### Exported cells have a leading apostrophe in machine-to-machine pipelines

**Cause:** `laravelcsv.StreamDownload` enables strict spreadsheet formula escaping by default to protect spreadsheet users.

**Fix:** Pass `laravelcsv.WithoutEscapeFormula()` for exports consumed by APIs or automated ETL jobs rather than spreadsheets.

### `StreamReader` fails on the second call to `Records()` or `Count()`

**Cause:** `NewStreamReader` and `laravelcsv.StreamFromUpload` read the underlying `io.Reader` in a single pass without buffering.

**Fix:** Process records in one loop, or use `NewReaderFromReader` / `laravelcsv.FromUpload` when multiple passes are required (bounded by `Limits.MaxInputBytes`).

### `DownloadJSON` fails with `JsonFormatNdJsonHeader`

**Cause:** `JsonFormatNdJsonHeader` writes the header array as the first NDJSON line and requires a non-empty header slice to be passed explicitly.

**Fix:** Pass the column names to `laravelcsv.DownloadJSON(filename, &conv, result, header...)`.

### `GOARCH=386` fails to compile `laravelcsv`

**Cause:** `laravelcsv` imports `go.laravel.com v0.3.0`, whose `pagination` package overflows 32-bit `int`.

**Fix:** Import only the root `github.com/bowerbird-si/laravel-go-csv` package on 32-bit targets; it uses only the Go standard library and passes `GOARCH=386` tests.
