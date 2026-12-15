# Reading and writing

Configure CSV dialects, streaming versus buffered readers, BOM and charset conversion, delimiter swapping, writer quoting modes, formatters, and validators.

## Streaming versus buffered readers

Choose the constructor that matches how you will traverse the CSV document:

| Constructor | Traversal | Memory | Use when |
| --- | --- | --- | --- |
| `NewStreamReader(r, opts...)` | Single-pass | O(1) per record (nonzero `headerOffset` buffers earlier rows up to `MaxInputBytes`) | Large imports, HTTP request bodies, pipes |
| `NewReaderFromString(s, opts...)` | Replayable | Buffers string | In-memory documents and repeated queries |
| `NewReaderFromBytes(b, opts...)` | Replayable | Buffers bytes | Small byte slices |
| `NewReaderFromReader(r, opts...)` | Replayable | Bounded by `Limits.MaxInputBytes` | Streams that need multiple passes or `DelimiterStats` |
| `NewReaderFromPath(path, opts...)` | Replayable | Bounded by `Limits.MaxInputBytes` | Trusted local regular files |

Calling `Records()` a second time on a `NewStreamReader` returns `ErrUnavailableStream`. On Unix, `NewReaderFromPath` opens files with `O_NONBLOCK|O_CLOEXEC` and rejects FIFOs, directories, sockets, and device nodes with `ErrUnavailableStream`.

## CSV dialect controls

`laravel-go-csv` matches `league/csv` 9.31.1 and PHP's `fgetcsv`/`fputcsv` rather than Go's `encoding/csv` defaults:

- **Delimiter:** single byte, default `,` (`SetDelimiter` / `WithDelimiter`).
- **Enclosure:** single byte, default `"` (`SetEnclosure` / `WithEnclosure`).
- **Escape:** single byte or empty string, default `\` (`SetEscape` / `WithEscape`). Pass `""` for pure RFC 4180 quoting where only doubled enclosures (`""`) escape an enclosure inside a quoted field.

Invalid control lengths fail with `ErrInvalidArgument`.

## Header offsets and empty records

- By default, `Reader` has no header (`headerOffset == -1`) and skips empty lines (`SkipEmptyRecords()`).
- Call `IncludeEmptyRecords()` (or `WithEmptyRecords()`) to emit empty lines as zero-length `Record.Fields`. Even when empty lines are skipped, `Record.Offset` preserves the original zero-based physical record offset in the file.
- Call `SetHeaderOffset(n)` (or `WithHeaderOffset(n)`) to treat record `n` as the header row. Like PHP `league/csv`, a non-zero header offset skips only the header record itself and still yields records at earlier offsets. Call `ClearHeaderOffset()` to unset the header offset.
- Duplicate header names or a missing/empty header record fail with `ErrSyntax`.
- Pass custom column names to `Records("a", "b")` to override the header without mutating the reader. Missing trailing cells are exposed as absent via `Record.Field(name)` / `Record.NullableMap()`, and as `""` via `Record.Map()`.

## BOM handling and charset conversion

`BOM` detects and constructs all five Unicode byte order marks (`BOMUTF32LE`, `BOMUTF32BE`, `BOMUTF16BE`, `BOMUTF16LE`, `BOMUTF8`), checking 4-byte prefixes before 2-byte prefixes so UTF-32LE is never misidentified as UTF-16LE.

- `Reader` skips any input BOM by default (`SkipInputBOM()`) so a quoted first header immediately following a BOM parses as quoted. Call `IncludeInputBOM()` (or `WithInputBOM()`) to preserve the leading BOM bytes.
- Call `InputBOM()` to inspect the detected input BOM and `SetOutputBOM(bom)` / `OutputBOM()` to prepend a BOM on `ToString`, `Chunk`, and `WriteTo`.
- `CharsetConverter` converts between UTF-8, UTF-16, UTF-16BE, UTF-16LE, UTF-32, UTF-32BE, UTF-32LE, ASCII, ISO-8859-1, ISO-8859-15, and Windows-1252 using only the Go standard library:

```go
conv, err := csv.NewCharsetConverter("Windows-1252", "UTF-8")
if err != nil {
	return err
}
reader, err := csv.NewStreamReader(conv.NewReader(rawInput), csv.WithHeaderOffset(0))
```

When the input encoding is generic `UTF-16` or `UTF-32`, `CharsetConverter` inspects the leading BOM to determine endianness and strips the BOM automatically. Call `SkipBOM()` on `CharsetConverter` to strip any input BOM during streaming conversion.

## Detecting and swapping delimiters

- `DelimiterStats(reader, []string{",", ";", "\t"}, 10)` counts multi-column rows and their fields (matching PHP `Info::getDelimiterStats` recursive counts) without mutating the reader's active delimiter or header offset.
- `SwapDelimiter` translates multi-byte delimiters safely across chunk boundaries via `NewReader` and `NewWriter`.

## Writing CSV documents

Use `NewWriter(w)` to write directly to an `io.Writer`, or `NewBufferWriter()` to build an exportable document that supports `ToString()`, `Chunk(size)`, `WriteTo(w)`, and `SetOutputBOM(bom)`.

### Quoting modes

`Writer.SetQuoting` supports all five `league/csv` 9.31.1 quoting modes:

| Mode | Behaviour |
| --- | --- |
| `QuotingMinimal` (default) | Matches PHP `fputcsv`: quotes fields containing the delimiter, enclosure, non-empty escape byte, `\n`, `\r`, `\t`, or ASCII space `' '`. |
| `QuotingAll` | Encloses every field and doubles embedded enclosures. |
| `QuotingNone` | Joins fields with the delimiter without quoting. |
| `QuotingNonNumeric` | Leaves PHP-numeric fields unquoted (rejecting `[\x00\t\n\r\v\f]`) and quotes all others. Fails with `ErrInvalidArgument` if delimiter or enclosure is `.`. |
| `QuotingEscapeOnly` | Escapes delimiter, escape byte, `\r` (`<escape>r`), and `\n` (`<escape>n`) without enclosures. Fails with `ErrInvalidArgument` if escape is empty. |

### Formatters, validators, and flush thresholds

- `SetEndOfLine("\r\n")` configures the row terminator (default `"\n"`).
- `SetFlushThreshold(&n)` flushes an underlying `Flush() error` writer every `n` rows (`n >= 1`; `nil` disables periodic flushes).
- `AddFormatter` transforms each record before validation and writing (for example `csv.DefaultStrictEscapeFormula().EscapeRecord`).
- `AddValidator(fn, name)` validates each formatted record before writing. A failing validator returns `*CannotInsertRecordError` wrapping `ErrCannotInsertRecord` with the failing validator name and rejected record.
- `NewColumnConsistency(count)` returns a validator enforcing a fixed column count (`count >= 0`) or learning the column count from the first inserted record (`count == -1`).
- `TypeFormatter` formats `nil`, `bool`, `int`, `float64`, `string`, and `fmt.Stringer` values into strings, rejecting `NaN` and `Inf` floats with `ErrInvalidArgument`.
