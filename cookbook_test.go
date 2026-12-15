package csv_test

import (
	"io"
	"strings"
	"testing"

	"github.com/bowerbird-si/laravel-go-csv"
)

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

func TestCookbookRecipes(t *testing.T) {
	t.Parallel()

	// Recipe 3: Windows-1252 semicolon CSV to UTF-8.
	win1252 := "name;price\nCaf\xe9;\x8012\n"
	records, err := readLegacySemicolonCSV(strings.NewReader(win1252))
	if err != nil {
		t.Fatalf("readLegacySemicolonCSV: %v", err)
	}
	if len(records) != 1 || records[0]["name"] != "Café" || records[0]["price"] != "€12" {
		t.Fatalf("unexpected transcoded records: %#v", records)
	}

	// Recipe 4: Statement query to NDJSON.
	ndjson, err := exportTopActiveNDJSON("name,status,score\nAlice,active,70\nBob,inactive,95\nCarol,active,90\nDave,active,85\n")
	if err != nil {
		t.Fatalf("exportTopActiveNDJSON: %v", err)
	}
	wantNDJSON := "{\"name\":\"Carol\",\"score\":\"90\"}\n{\"name\":\"Dave\",\"score\":\"85\"}\n"
	if ndjson != wantNDJSON {
		t.Fatalf("ndjson = %q, want %q", ndjson, wantNDJSON)
	}

	// Recipe 5: ColumnConsistency + HTML + XML report.
	csvText, htmlTable, xmlDoc, err := writeAndRenderReport(
		[]string{"item", "note"},
		[][]string{{"Widget", "A & B"}},
	)
	if err != nil {
		t.Fatalf("writeAndRenderReport: %v", err)
	}
	if !strings.Contains(csvText, `"A & B"`) {
		t.Fatalf("unexpected csvText: %q", csvText)
	}
	if !strings.Contains(htmlTable, `<table class="report-table" id="sales">`) || !strings.Contains(htmlTable, "A &amp; B") {
		t.Fatalf("unexpected htmlTable: %q", htmlTable)
	}
	if !strings.Contains(xmlDoc, "<report>") || !strings.Contains(xmlDoc, "A &amp; B") {
		t.Fatalf("unexpected xmlDoc: %q", xmlDoc)
	}
}
