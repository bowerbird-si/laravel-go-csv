# Cookbook

Complete, compile-checked recipes for common CSV import, transcoding, query, validation, and Laravel for Go export tasks.

## 1. Stream an uploaded CSV into typed Go structs

**Goal:** Parse a multipart CSV upload one row at a time into Go structs with bounded field and record limits, without buffering the full upload in memory.

**Setup:** Import `github.com/bowerbird-si/laravel-go-csv` and `github.com/bowerbird-si/laravel-go-csv/laravelcsv` in a Laravel for Go handler that accepts a `*web.Upload`.

```go
type invoiceRow struct {
	Number string `csv:"number"`
	Total  int    `csv:"total"`
}

func parseUploadedInvoices(upload *web.Upload) ([]invoiceRow, error) {
	limits := csv.DefaultLimits()
	limits.MaxFieldBytes = 64 * 1024
	limits.MaxRecordBytes = 256 * 1024

	reader, closer, err := laravelcsv.StreamFromUpload(upload,
		csv.WithHeaderOffset(0),
		csv.WithEscape(""),
		csv.WithLimits(limits),
	)
	if err != nil {
		return nil, err
	}
	defer closer.Close()

	var rows []invoiceRow
	for row, err := range csv.DecodeRecords[invoiceRow](reader) {
		if err != nil {
			return nil, err
		}
		rows = append(rows, row)
	}
	return rows, nil
}
```

**How it works and pitfalls:** `StreamFromUpload` validates that the uploaded descriptor is a regular file on Unix before reading, and `NewStreamReader` reads record by record under `limits`. Always close `closer` when finished; if an upload exceeds `MaxFieldBytes` or `MaxRecordBytes`, iteration stops with `csv.ErrLimitExceeded`.

## 2. Stream an Excel-ready, formula-safe CSV export in Laravel for Go

**Goal:** Stream user-supplied rows as an Excel-compatible UTF-8 CSV download with a BOM, CRLF line endings, and strict spreadsheet formula-injection protection.

**Setup:** Import `laravelcsv` and return the `*web.Response` from a route handler.

```go
func exportMembersCSV(members [][]string) (*web.Response, error) {
	return laravelcsv.StreamDownload(
		"members-2026.csv",
		func(w *csv.Writer) error {
			if _, err := w.InsertOne([]string{"name", "note"}); err != nil {
				return err
			}
			_, err := w.InsertAll(members)
			return err
		},
		laravelcsv.WithOutputBOM(csv.BOMUTF8),
		laravelcsv.WithEndOfLine("\r\n"),
		laravelcsv.WithContentType("text/csv; charset=utf-8"),
	)
}
```

**How it works and pitfalls:** `StreamDownload` enables `csv.DefaultStrictEscapeFormula()` automatically, prefixing cells like `=SUM(A1:A2)` or `" +1+1"` with `'` before writing. Pass `laravelcsv.WithoutEscapeFormula()` only when the consumer is a machine pipeline rather than a spreadsheet application.

## 3. Transcode a Windows-1252 or UTF-16LE semicolon CSV to UTF-8

**Goal:** Read a legacy spreadsheet export encoded in Windows-1252 with `;` delimiters (or UTF-16LE with a BOM) and stream UTF-8 records.

**Setup:** Root package `csv` only (no third-party dependencies).

```go
func readLegacySemicolonCSV(raw io.Reader) ([]map[string]string, error) {
	conv, err := csv.NewCharsetConverter("Windows-1252", "UTF-8")
	if err != nil {
		return nil, err
	}
	reader, err := csv.NewStreamReader(
		conv.SkipBOM().NewReader(raw),
		csv.WithDelimiter(";"),
		csv.WithHeaderOffset(0),
		csv.WithEscape(""),
	)
	if err != nil {
		return nil, err
	}
	var out []map[string]string
	for rec, err := range reader.Records() {
		if err != nil {
			return nil, err
		}
		out = append(out, rec.Map())
	}
	return out, nil
}
```

**How it works and pitfalls:** Pass `"UTF-16"` or `"UTF-32"` as the input encoding to detect endianness automatically from the leading BOM. `SkipBOM()` strips the BOM before the CSV parser sees field 0.

## 4. Filter, sort, paginate, and export CSV rows as NDJSON

**Goal:** Query a CSV table with `Statement`, select specific columns, and stream newline-delimited JSON (`application/x-ndjson`).

**Setup:** Root package `csv`.

```go
func exportTopActiveNDJSON(input string) (string, error) {
	reader, err := csv.NewReaderFromString(input, csv.WithHeaderOffset(0), csv.WithEscape(""))
	if err != nil {
		return "", err
	}
	stmt := csv.NewStatement().
		AndWhere(csv.ColName("status"), csv.ComparisonEquals, "active").
		OrderByDesc(csv.ColName("score")).
		Offset(0).
		Limit(2).
		Select(csv.ColName("name"), csv.ColName("score"))

	result, err := stmt.Process(reader)
	if err != nil {
		return "", err
	}
	converter := (csv.JsonConverter{}).Format(csv.JsonFormatNdJson)
	return converter.Encode(result)
}
```

**How it works and pitfalls:** `Statement.OrderByDesc` sorts rows stably in memory up to `Limits.MaxSortRecords`. For `JsonFormatNdJsonHeader`, pass the header slice explicitly to `Encode(result, header...)`.

## 5. Enforce uniform column counts and render HTML or XML reports

**Goal:** Reject malformed rows with mismatched column counts while writing CSV, then render the validated table as an HTML table or XML document.

**Setup:** Root package `csv`.

```go
func writeAndRenderReport(header []string, rows [][]string) (csvText, htmlTable, xmlDoc string, err error) {
	writer := csv.NewBufferWriter()
	consistency, err := csv.NewColumnConsistency(len(header))
	if err != nil {
		return "", "", "", err
	}
	writer.AddValidator(consistency.Validate, "columns")
	if _, err := writer.InsertOne(header); err != nil {
		return "", "", "", err
	}
	if _, err := writer.InsertAll(rows); err != nil {
		return "", "", "", err
	}
	csvText, err = writer.ToString()
	if err != nil {
		return "", "", "", err
	}

	reader, err := csv.NewReaderFromString(csvText, csv.WithHeaderOffset(0))
	if err != nil {
		return "", "", "", err
	}
	htmlConv, err := (csv.HTMLConverter{}).Table("report-table", "sales")
	if err != nil {
		return "", "", "", err
	}
	htmlTable, err = htmlConv.Convert(reader, header)
	if err != nil {
		return "", "", "", err
	}
	xmlConv, err := (csv.XMLConverter{}).RootElement("report")
	if err != nil {
		return "", "", "", err
	}
	xmlDoc, err = xmlConv.Convert(reader)
	return csvText, htmlTable, xmlDoc, err
}
```

**How it works and pitfalls:** If any row has a different column count than `len(header)`, `InsertAll` stops immediately with `*csv.CannotInsertRecordError` (`Validator == "columns"`). Both `HTMLConverter` and `XMLConverter` escape cell contents and validate element and attribute names before rendering.
