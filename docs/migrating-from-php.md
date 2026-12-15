# Migrating from PHP

Map `league/csv` 9.31.1 classes, methods, and conventions to `laravel-go-csv`, and review every deliberate difference from PHP.

## Before and after

PHP (`league/csv` 9.31.1):

```php
$csv = Reader::fromString($input);
$csv->setHeaderOffset(0);
$csv->setEscape('');

$stmt = (new Statement())
    ->andWhere('status', '=', 'active')
    ->orderByDesc('score')
    ->offset(0)
    ->limit(10);

$records = $stmt->process($csv);
```

Go (`laravel-go-csv`):

```go
reader, err := csv.NewReaderFromString(input,
	csv.WithHeaderOffset(0),
	csv.WithEscape(""),
)
if err != nil {
	return err
}

stmt := csv.NewStatement().
	AndWhere(csv.ColName("status"), csv.ComparisonEquals, "active").
	OrderByDesc(csv.ColName("score")).
	Offset(0).
	Limit(10)

records, err := stmt.Process(reader)
```

## API mapping

| PHP (`league/csv` 9.31.1) | Go (`laravel-go-csv`) |
| --- | --- |
| `Reader::fromString($s)` | `csv.NewReaderFromString(s, opts...)` |
| `Reader::fromPath($path)` | `csv.NewReaderFromPath(path, opts...)` |
| `Reader::fromStream($stream)` | `csv.NewStreamReader(r, opts...)` or `csv.NewReaderFromReader(r, opts...)` |
| `setDelimiter` / `setEnclosure` / `setEscape` | `SetDelimiter` / `SetEnclosure` / `SetEscape` (or `With*` options) |
| `setHeaderOffset($n)` / `setHeaderOffset(null)` | `SetHeaderOffset(n)` / `ClearHeaderOffset()` |
| `getHeader()` / `getRecords($header)` | `Header()` / `Records(header...)` |
| `skipEmptyRecords()` / `includeEmptyRecords()` | `SkipEmptyRecords()` / `IncludeEmptyRecords()` |
| `getInputBOM()` / `skipInputBOM()` / `includeInputBOM()` | `InputBOM()` / `SkipInputBOM()` / `IncludeInputBOM()` |
| `setOutputBOM($bom)` / `getOutputBOM()` | `SetOutputBOM(bom)` / `OutputBOM()` |
| `first` / `last` / `nth` / `value` / `count` | `First` / `Last` / `Nth` / `Value` / `Count` |
| `fetchColumn` / `fetchPairs` / `chunkBy` | `FetchColumn` / `FetchPairs` / `ChunkBy` |
| `mapHeader` / `select` / `selectAllExcept` / `slice` | `MapHeader` / `Select` / `SelectAllExcept` / `Slice` |
| `Writer::fromString()` / `Writer::from($stream)` | `csv.NewBufferWriter()` / `csv.NewWriter(w)` |
| `insertOne` / `insertAll` / `setEndOfLine` / `setFlushThreshold` | `InsertOne` / `InsertAll` / `SetEndOfLine` / `SetFlushThreshold` |
| `setQuoting(Quoting::*)` | `SetQuoting(csv.QuotingMinimal\|All\|None\|NonNumeric\|EscapeOnly)` |
| `ColumnConsistency` / `addValidator` / `addFormatter` | `csv.NewColumnConsistency(n)` / `AddValidator` / `AddFormatter` |
| `EscapeFormula` | `csv.EscapeFormula{}` / `csv.NewEscapeFormula(...)` / `csv.DefaultStrictEscapeFormula()` |
| `Bom::tryFromSequence` / `Bom::tryFromEncoding` | `csv.TryBOMFromSequence` / `csv.TryBOMFromEncoding` |
| `Info::getDelimiterStats` | `csv.DelimiterStats(reader, delimiters, limit)` |
| `CharsetConverter` / `SwapDelimiter` | `csv.NewCharsetConverter(from, to)` / `csv.NewSwapDelimiter(multi, single)` |
| `Statement` / `Comparison` / `Criteria` / `MultiSort` | `csv.NewStatement()` / `csv.Comparison*` / `csv.Criteria*` / `csv.MultiSort` |
| `FragmentFinder` / `matching*` | `csv.FragmentFinder{}` / `Matching` / `MatchingFirst` / `MatchingFirstOrFail` |
| `HTMLConverter` / `XMLConverter` / `JsonConverter` | `csv.HTMLConverter{}` / `csv.XMLConverter{}` / `csv.JsonConverter{}` |
| `Buffer` | `csv.NewBuffer(...)` |
| `HttpHeaders::forFileDownload` / `download()` | `csv.DownloadHeaders(filename, contentType)` / `laravelcsv.Download` / `laravelcsv.StreamDownload` |
| `getRecordsAsObject($class)` | `csv.DecodeRecords[T](td, header...)` |

## Differences from PHP

Every deliberate divergence recorded in [`parity.toml`](../parity.toml):

1. **Bounded resource limits (`reader.limits`):** Go readers, buffers, and queries enforce `DefaultLimits()` (`MaxFieldBytes`, `MaxRecordBytes`, `MaxFieldsPerRecord`, `MaxInputBytes`, `MaxSortRecords`, `MaxRegexLength`) instead of PHP's unbounded defaults. Pass `csv.WithLimits(csv.UnlimitedLimits())` only for trusted offline files.
2. **Strict formula escaping on web streams (`escape_formula.strict`):** `csv.EscapeFormula{}` and `csv.NewEscapeFormula` match `league/csv` 9.31.1 byte for byte. `csv.DefaultStrictEscapeFormula()` also handles leading UTF-8 BOMs, ignorable characters before a trigger, and full-width formula operators. See [the trigger rules](security.md#spreadsheet-formula-injection). `laravelcsv.StreamDownload` installs the guard by default and requires an empty escape byte plus a quoting mode that preserves cell boundaries. Pass `laravelcsv.WithoutEscapeFormula()` for raw machine-to-machine exports.
3. **Composable Go I/O wrappers instead of PHP stream filters (`stream.php_filters`):** Go has no `php_user_filter` registry. Compose `CharsetConverter.NewReader`/`NewWriter`, `SwapDelimiter.NewReader`/`NewWriter`, and `Writer.SetQuoting` directly around `io.Reader` and `io.Writer`.
4. **Go struct decoding instead of PHP reflection attributes (`serializer.denormalizer`):** Use `csv.DecodeRecords[T]` with `csv:"column"` struct tags and `encoding.TextUnmarshaler` instead of PHP `#[MapCell]`/`#[MapRecord]` attributes, and `csv.TypeFormatter` for scalar slices. Use `csv.NewTypeFormatter("yes", "no", "NULL")` to customize boolean and null text.
5. **Simplified static column type inference (`schema.inference`):** `InferSchema` classifies columns into Go `FieldType` constants rather than PHP's runtime `Schema\*Field` evaluator classes.
6. **No PHP RDBMS result handles (`rdbms.result`):** `PDOStatement`, `mysqli_result`, `PgSql\Result`, and `SQLite3Result` do not exist in Go. Scan rows from `database/sql`, pass values through `TypeFormatter` if needed, and build a `ResultSet` or `Buffer`.

7. **First non-empty cell selection (`fragment.finder`).** `FindFirst` and `FindFirstOrFail` skip empty cell selections. PHP checks the first valid cell selection for records.

## Migration traps

- **Go's `encoding/csv` differs from `league/csv`:** `laravel-go-csv` uses a custom parser and writer matching PHP `league/csv` 9.31.1, including quoting spaces in `QuotingMinimal` (PHP `fputcsv`), preserving physical line offsets when skipping empty rows, and keeping rows before a non-zero `header_offset`.
- **HTML attribute allowlist:** `HTMLConverter.Tr` and `HTMLConverter.Td` reject attributes that can execute scripts or load external resources (such as `onclick`, `style`, `src`, `href`).
- **Query regex engine:** `ComparisonRegexp` and `ComparisonNotRegexp` use Go RE2 (no backreferences or lookarounds; linear-time matching).

- **Charset coverage.** `CharsetConverter` supports UTF-8, UTF-16, UTF-32, ASCII, ISO-8859-1, ISO-8859-15, and Windows-1252. For other PHP mbstring encodings such as SJIS, transcode to a supported encoding before parsing.
