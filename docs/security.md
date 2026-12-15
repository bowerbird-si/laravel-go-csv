# CSV security

CSV files opened in a spreadsheet can contain cells that start with a formula. Attach the
`EscapeFormula` formatter before exporting untrusted values to spreadsheet users.

The writer applies the formatter before encoding the record.

```go
var formulas csv.EscapeFormula
writer := csv.NewWriter(output)
writer.AddFormatter(formulas.EscapeRecord)
```

The default triggers are `=`, `-`, `+`, `@`, tab and carriage return. Add single-byte triggers
for the spreadsheet clients you support. For example, `csv.NewEscapeFormula("'", "\n", "|")`
includes line feed and the pipe character. The formatter also escapes cells that already begin
with its prefix so an importer can reverse the transformation with `UnescapeRecord`.

Use `NewStreamReader` for single-pass imports. `DefaultLimits` sets finite bounds for parsed fields,
records, column counts, buffered input and sorting. Treat `ErrLimitExceeded` as a failed import.
File paths passed to `NewReaderFromPath` should come from trusted application code.

See the [security policy](../SECURITY.md) for reporting vulnerabilities.

Use Go's regular expression syntax for query patterns. Query pattern length and sort size
are bounded by `MaxRegexLength` and `MaxSortRecords`. For downloads, use `DownloadHeaders`
to validate the filename and content type before writing response headers.
