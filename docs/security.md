# CSV security

CSV cells can act as spreadsheet formulas. Use strict formula escaping when exporting untrusted
values to spreadsheet users.

`laravelcsv.StreamDownload` applies strict escaping by default. Use
`laravelcsv.WithoutEscapeFormula()` for machine-to-machine streams that require raw cell values.
For a core writer, install the formatter before writing records.

```go
formulas := csv.DefaultStrictEscapeFormula()
writer := csv.NewWriter(output)
writer.AddFormatter(formulas.EscapeRecord)
```

The strict formatter checks for formula triggers after leading ASCII whitespace and also guards
cells that start with line feed, vertical tab, or form feed. For example, it adds an apostrophe to
`" =1+1"` and preserves `" leading text"`. Use `csv.StrictEscapeFormula("|")` to add a single-byte
trigger. The formatter doubles existing apostrophe prefixes so `UnescapeRecord` can recover the
original cells.

The zero-value `csv.EscapeFormula` uses league/csv's original first-byte triggers `=`, `-`, `+`, `@`,
tab and carriage return. `Download` streams the bytes already supplied by its source, so apply
escaping while preparing that source for spreadsheet downloads.

Use `NewStreamReader` for single-pass imports. `DefaultLimits` sets finite bounds for parsed fields,
records, column counts, buffered input and sorting. Treat `ErrLimitExceeded` as a failed import.
File paths passed to `NewReaderFromPath` should come from trusted application code.

See the [security policy](../SECURITY.md) for reporting vulnerabilities.

Use Go's regular expression syntax for query patterns. Query pattern length and sort size
are bounded by `MaxRegexLength` and `MaxSortRecords`. For downloads, use `DownloadHeaders`
to validate the filename and content type before writing response headers.
