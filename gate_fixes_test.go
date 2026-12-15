package csv

import (
	"bytes"
	stdcsv "encoding/csv"
	"errors"
	"io"
	"iter"
	"slices"
	"strconv"
	"strings"
	"testing"
)

func TestStrictSpreadsheetBOMAndUnicode(t *testing.T) {
	formula := DefaultStrictEscapeFormula()
	fields := []string{
		"\xEF\xBB\xBF=SUM(A1:A2)", "\xEF\xBB\xBF", "\xEF\xBB\xBFtext", "＝1+1",
		"\u200B=1+1", "\u00A0=1+1", "\u200C\u200D\u2060＠sum", " \ttext",
		" \vtext", "\u2003\ftext", "－1", "＋1", "'safe", " safe",
	}
	for _, bom := range []BOM{BOMNone, BOMUTF8} {
		w := NewBufferWriter()
		if err := w.SetEscape(""); err != nil {
			t.Fatal(err)
		}
		if err := w.SetFormulaGuard(formula); err != nil {
			t.Fatal(err)
		}
		if err := w.SetOutputBOM(bom); err != nil {
			t.Fatal(err)
		}
		if _, err := w.InsertOne(fields); err != nil {
			t.Fatal(err)
		}
		raw, err := w.ToString()
		if err != nil {
			t.Fatal(err)
		}
		body, ok := strings.CutPrefix(raw, string(bom))
		if !ok || strings.HasPrefix(body, string(BOMUTF8)) {
			t.Fatalf("unexpected leading BOM in %q", raw)
		}
		got, err := stdcsv.NewReader(strings.NewReader(body)).Read()
		if err != nil || len(got) != len(fields) {
			t.Fatalf("read got %q: %v", got, err)
		}
		for i, field := range fields {
			want := field
			if i < len(fields)-1 {
				want = "'" + field
			}
			if got[i] != want {
				t.Errorf("BOM %q, field %d = %q, want %q", bom, i, got[i], want)
			}
		}
		if original := formula.UnescapeRecord(got); !slices.Equal(original, fields) {
			t.Fatalf("round trip: %q, want %q", original, fields)
		}
	}
}

func TestHeaderTruncationBudget(t *testing.T) {
	fields := []string{"a", strings.Repeat("x", 4096), "z"}
	row := Record{Fields: fields, missing: []bool{false, true, false}}.withHeader([]string{"name"})
	if len(row.Fields) != 1 || cap(row.Fields) != 1 || &row.Fields[0] == &fields[0] {
		t.Fatalf("truncation retained original backing array: %#v", row.Fields)
	}
	const size = 104 + 16 + 1 + 16 + 1 // record, value descriptor and byte, header descriptor, missing flag
	data := gateTable{rows: []Record{row}, limits: Limits{MaxInputBytes: size}}
	if _, err := (tableOps{data}).AllRecords(); err != nil {
		t.Fatal(err)
	}
	data.limits.MaxInputBytes--
	if _, err := (tableOps{data}).AllRecords(); !errors.Is(err, ErrLimitExceeded) {
		t.Fatalf("AllRecords: %v", err)
	}
	for _, err := range (tableOps{data}).ChunkBy(1) {
		if !errors.Is(err, ErrLimitExceeded) {
			t.Fatalf("ChunkBy: %v", err)
		}
	}
}

type gateTable struct {
	rows   []Record
	header []string
	limits Limits
}

func (d gateTable) Header() ([]string, error) { return slices.Clone(d.header), nil }
func (d gateTable) tableLimits() Limits       { return d.limits }
func (d gateTable) Records(_ ...string) iter.Seq2[Record, error] {
	return func(yield func(Record, error) bool) {
		for _, row := range d.rows {
			if !yield(row, nil) {
				return
			}
		}
	}
}

func TestCellFragmentBudgetAndFindFirst(t *testing.T) {
	header := make([]string, 512)
	for i := range header {
		header[i] = strconv.Itoa(i)
	}
	data := gateTable{
		rows: []Record{{Fields: []string{"first"}, Header: header}}, header: header,
		limits: Limits{MaxInputBytes: 16 << 10},
	}
	finder := FragmentFinder{}
	expression := "cell=99,1;1,1" + strings.Repeat(";1,1", 50)
	if _, err := finder.FindAll(expression, data); !errors.Is(err, ErrLimitExceeded) {
		t.Fatalf("FindAll: %v", err)
	}
	got, err := finder.FindFirstOrFail(expression, data)
	if err != nil {
		t.Fatal(err)
	}
	row, err := got.First()
	if err != nil || !slices.Equal(row.Fields, []string{"first"}) {
		t.Fatalf("first fragment row = %v, %v", row, err)
	}
	if _, err := finder.FindFirstOrFail(expression+";1,999", data); !errors.Is(err, ErrFragmentNotFound) {
		t.Fatalf("invalid later column: %v", err)
	}
	if _, err := finder.FindFirstOrFail(expression+";bad", data); !errors.Is(err, ErrFragmentNotFound) {
		t.Fatalf("invalid later expression: %v", err)
	}
	results, err := finder.FindAll("cell=1,1;1,1", data)
	if err != nil || len(results) != 2 {
		t.Fatalf("two narrow fragments with shared header: %v (%v)", results, err)
	}
}

func TestJsonConverterWideRowsRespectBudget(t *testing.T) {
	header, fields := make([]string, 4096), make([]string, 4096)
	for i := range header {
		header[i], fields[i] = "key"+strconv.Itoa(i), "\x00😀"
	}
	// Hitting the budget must stop encoding before inspecting this distant cell.
	fields[len(fields)-1] = "\xff"
	data := gateTable{rows: []Record{{Header: header, Fields: fields}}, limits: Limits{MaxInputBytes: 128}}
	for _, indent := range []int{0, 64} {
		converter := JsonConverter{}
		if indent > 0 {
			var err error
			converter, err = converter.PrettyPrint(indent)
			if err != nil {
				t.Fatal(err)
			}
		}
		if encoded, err := converter.Encode(data); encoded != "" || !errors.Is(err, ErrLimitExceeded) {
			t.Errorf("indent %d: Encode = %q, %v", indent, encoded, err)
		}
		var out bytes.Buffer
		if n, err := converter.Save(data, &out); n != 1 || out.String() != "[" || !errors.Is(err, ErrLimitExceeded) {
			t.Errorf("indent %d: Save = %d, %q, %v", indent, n, out.String(), err)
		}
	}
}

func TestWideHeaderShortRows(t *testing.T) {
	const width, count = 2048, 200
	names := make([]string, width)
	for i := range names {
		names[i] = "col" + strconv.Itoa(i)
	}
	body := strings.Join(names, ",") + "\n" + strings.Repeat("a\n", count)
	opts := []ReaderOption{WithHeaderOffset(0), WithLimits(Limits{MaxInputBytes: 32 << 10})}
	r := mustReader(t, body, opts...)
	if _, err := r.Header(); err != nil {
		t.Fatal(err)
	}
	// Both readers parse the same bytes, but only one maps the wide header.
	// Mapping it should add no per-row allocation.
	unnamed := mustReader(t, body)
	allocations := func(reader *Reader, expected int) float64 {
		return testing.AllocsPerRun(3, func() {
			if n, err := reader.Count(); n != expected || err != nil {
				t.Fatalf("Count = %d, %v", n, err)
			}
		})
	}
	if got, want := allocations(r, count), allocations(unnamed, count+1); got > want {
		t.Fatalf("wide Count allocated %.0f times, want at most %.0f", got, want)
	}
	read := 0
	for row, err := range r.Records() {
		if err != nil {
			t.Fatal(err)
		}
		if len(row.Fields) != 1 || len(row.missing) != 0 || len(row.Header) != width {
			t.Fatalf("short row representation: %d fields, %d flags, %d header names",
				len(row.Fields), len(row.missing), len(row.Header))
		}
		if _, present := row.FieldAt(-1); present {
			t.Fatal("last column should be missing")
		}
		read++
	}
	if read != count {
		t.Fatalf("iterated %d rows, want %d", read, count)
	}
}

func TestBufferIncrementalBudget(t *testing.T) {
	const rowSize = 104 + 16 + 1
	buffer, err := BufferFrom(gateTable{
		header: []string{"name"}, limits: Limits{MaxInputBytes: 3 * rowSize},
	})
	if err != nil {
		t.Fatal(err)
	}
	for _, field := range []string{"a", "b", "c"} {
		if n, err := buffer.Insert([]string{field}); n != 1 || err != nil {
			t.Fatalf("Insert %q: %d, %v", field, n, err)
		}
	}
	if _, err := buffer.Insert([]string{"d"}); !errors.Is(err, ErrLimitExceeded) {
		t.Fatalf("full Insert: %v", err)
	}
	all := func(Record) bool { return true }
	if _, err := buffer.Update(all, map[ColumnRef]string{ColName("name"): "wide"}); !errors.Is(err, ErrLimitExceeded) {
		t.Fatalf("oversized Update: %v", err)
	}
	first, err := buffer.First()
	if err != nil || first.Fields[0] != "a" || buffer.usedBytes != 3*rowSize {
		t.Fatalf("failed update changed buffer: %v, %v, used %d", first, err, buffer.usedBytes)
	}
	if n := buffer.Delete(func(row Record) bool { return row.Offset == 1 }); n != 1 || buffer.usedBytes != 2*rowSize {
		t.Fatalf("Delete: %d, used %d", n, buffer.usedBytes)
	}
	update := func(row Record) bool { return row.Offset == 0 }
	if n, err := buffer.Update(update, map[ColumnRef]string{ColIndex(0): "longer"}); n != 1 || err != nil || buffer.usedBytes != 2*rowSize+5 {
		t.Fatalf("Update: %d, %v, used %d", n, err, buffer.usedBytes)
	}
	buffer.Truncate()
	if buffer.usedBytes != 0 {
		t.Fatalf("Truncate left %d bytes", buffer.usedBytes)
	}
	if n, err := buffer.Insert([]string{"e"}, []string{"f"}, []string{"g"}); n != 3 || err != nil {
		t.Fatalf("Insert after Truncate: %d, %v", n, err)
	}
}

func TestHTMLConverterRejectsActiveAttributes(t *testing.T) {
	for _, name := range []string{"src", "HREF", "srcdoc", "action", "formaction", "xlink:href", "style", "onload"} {
		for _, set := range []func(string) (HTMLConverter, error){(HTMLConverter{}).Tr, (HTMLConverter{}).Td} {
			if _, err := set(name); !errors.Is(err, ErrInvalidArgument) {
				t.Errorf("accepted %q: %v", name, err)
			}
		}
	}
}

func TestExplicitHeaderOverridePastEOF(t *testing.T) {
	input := "a,b\nrow,ok\n"
	buffered := mustReader(t, input, WithHeaderOffset(10))
	stream, err := NewStreamReader(strings.NewReader(input), WithHeaderOffset(10))
	if err != nil {
		t.Fatal(err)
	}
	for _, reader := range []*Reader{buffered, stream} {
		var values []string
		for row, err := range reader.Records("renamed") {
			if err != nil {
				t.Fatal(err)
			}
			value, _ := row.Field("renamed")
			values = append(values, value)
		}
		if !slices.Equal(values, []string{"a", "row"}) {
			t.Fatalf("override returned %q", values)
		}
	}
}

func TestMissingCellPHPOrdering(t *testing.T) {
	r := mustReader(t, "name,score\nAlpha,10\nBeta\nGamma,2\n", WithHeaderOffset(0))
	for _, tc := range []struct {
		reference               any
		ge, le, gt, lt, between bool
	}{
		{0, true, true, false, false, true},
		{0.0, true, true, false, false, true},
		{"0", false, true, false, true, false},
		{-1, false, true, false, true, false},
	} {
		for _, test := range []struct {
			op    string
			value any
			want  bool
		}{
			{">=", tc.reference, tc.ge}, {"<=", tc.reference, tc.le},
			{">", tc.reference, tc.gt}, {"<", tc.reference, tc.lt},
			{"BETWEEN", []any{tc.reference, 10}, tc.between},
			{"NBETWEEN", []any{tc.reference, 10}, !tc.between},
		} {
			result, err := (Statement{}).AndWhere(ColName("score"), test.op, test.value).Process(r)
			if err != nil {
				t.Fatal(err)
			}
			found := false
			for row, err := range result.Records() {
				if err != nil {
					t.Fatal(err)
				}
				name, _ := row.Field("name")
				found = found || name == "Beta"
			}
			if found != test.want {
				t.Errorf("missing %s %T(%v): got %v, want %v", test.op, tc.reference, tc.reference, found, test.want)
			}
		}
	}
}

func TestStatementWhen(t *testing.T) {
	testWhen(t, (Statement{}).When,
		func(s Statement) Statement { return s.Offset(1) },
		func(s Statement) Statement { return s.Offset(2) },
		func(s Statement) int { return s.offset }, 1, 2)
}

func TestHTMLConverterWhen(t *testing.T) {
	testWhen(t, (HTMLConverter{}).When,
		func(c HTMLConverter) HTMLConverter { c, _ = c.Tr("data-row"); return c },
		func(c HTMLConverter) HTMLConverter { c, _ = c.Tr("data-index"); return c },
		func(c HTMLConverter) string { return c.rowAttr }, "data-row", "data-index")
}

func TestXMLConverterWhen(t *testing.T) {
	testWhen(t, (XMLConverter{}).When,
		func(c XMLConverter) XMLConverter { c, _ = c.RootElement("orders"); return c },
		func(c XMLConverter) XMLConverter { c, _ = c.RootElement("items"); return c },
		func(c XMLConverter) string { return c.root }, "orders", "items")
}

func TestJsonConverterWhen(t *testing.T) {
	testWhen(t, (JsonConverter{}).When,
		func(c JsonConverter) JsonConverter { return c.Format(JsonFormatNdJson) },
		func(c JsonConverter) JsonConverter { return c.Format(JsonFormatNdJsonHeader) },
		JsonConverter.OutputFormat, JsonFormatNdJson, JsonFormatNdJsonHeader)
}

func testWhen[T any, V comparable](t *testing.T, when func(bool, func(T) T, ...func(T) T) T, yes, no func(T) T, get func(T) V, wantYes, wantNo V) {
	t.Helper()
	if got := get(when(true, yes, no)); got != wantYes {
		t.Errorf("true branch = %v, want %v", got, wantYes)
	}
	if got := get(when(false, yes, no)); got != wantNo {
		t.Errorf("false branch = %v, want %v", got, wantNo)
	}
}

func TestTypeFormatterConfiguration(t *testing.T) {
	custom := NewTypeFormatter("yes", "no", "NULL")
	input := []any{true, false, nil, 12, 1.5, "plain"}
	if got, err := custom.Format(input); err != nil || !slices.Equal(got, []string{"yes", "no", "NULL", "12", "1.5", "plain"}) {
		t.Errorf("configured TypeFormatter = %q, %v", got, err)
	}
	if got, err := TypeFormatter(input[:3]); err != nil || !slices.Equal(got, []string{"1", "0", ""}) {
		t.Errorf("default TypeFormatter = %q, %v", got, err)
	}
	if got, err := custom.Encode(nil); got != "NULL" || err != nil {
		t.Errorf("Encode(nil) = %q, %v", got, err)
	}
}

func TestParserLimitsExactBoundaries(t *testing.T) {
	for _, tc := range []struct {
		name, at, above string
		limits          Limits
	}{
		{"field bytes", "abc\n", "abcd\n", Limits{MaxFieldBytes: 3}},
		{"record bytes", "a,b\n", "aa,b\n", Limits{MaxRecordBytes: 4}},
		{"fields per record", "a,b\n", "a,b,c\n", Limits{MaxFieldsPerRecord: 2}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			for _, input := range []string{tc.at, tc.above} {
				reader, err := NewStreamReader(strings.NewReader(input), WithLimits(tc.limits))
				if err != nil {
					t.Fatal(err)
				}
				n, err := reader.Count()
				if input == tc.at && (err != nil || n != 1) || input == tc.above && !errors.Is(err, ErrLimitExceeded) {
					t.Errorf("input %q: Count = %d, %v", input, n, err)
				}
			}
		})
	}
}

func TestCellFindFirstStreamStopsAtSelection(t *testing.T) {
	input := io.MultiReader(strings.NewReader("name,value\nfirst,1\n"), forbiddenFragmentRead{t})
	source, err := NewStreamReader(input, WithHeaderOffset(0))
	if err != nil {
		t.Fatal(err)
	}
	result, err := source.MatchingFirst("cell=1,1;20,1")
	if err != nil || result == nil {
		t.Fatalf("MatchingFirst = %v, %v", result, err)
	}
	row, err := result.First()
	if err != nil || !slices.Equal(row.Fields, []string{"first"}) {
		t.Fatalf("First = %v, %v", row, err)
	}
}

type forbiddenFragmentRead struct{ t *testing.T }

func (r forbiddenFragmentRead) Read([]byte) (int, error) {
	r.t.Fatal("stream read beyond the first matching selection")
	return 0, io.EOF
}

func TestFormulaGuardSepDirectiveAndDialectRestrictions(t *testing.T) {
	for _, firstCell := range []string{"sep=;", "SEP=,", "  sep=|", "\xEF\xBB\xBFsep=;"} {
		w := NewBufferWriter()
		if err := w.SetEscape(""); err != nil {
			t.Fatal(err)
		}
		if err := w.SetFormulaGuard(DefaultStrictEscapeFormula()); err != nil {
			t.Fatal(err)
		}
		if _, err := w.InsertOne([]string{firstCell}); err != nil {
			t.Fatal(err)
		}
		if _, err := w.InsertOne([]string{"sep=;"}); err != nil {
			t.Fatal(err)
		}
		out, err := w.ToString()
		if err != nil {
			t.Fatal(err)
		}
		rows, err := stdcsv.NewReader(strings.NewReader(out)).ReadAll()
		if err != nil {
			t.Fatalf("encoding/csv parse %q: %v", out, err)
		}
		if len(rows) != 2 || !strings.HasPrefix(rows[0][0], "'") {
			t.Fatalf("firstCell %q produced rows %q, want apostrophe-prefixed first row", firstCell, rows)
		}
		if rows[1][0] != "sep=;" {
			t.Fatalf("second row = %q, want literal sep=;", rows[1][0])
		}
	}

	// Non-double-quote enclosure and non-UTF-8 BOM are rejected under SetFormulaGuard.
	w := NewBufferWriter()
	_ = w.SetEscape("")
	_ = w.SetEnclosure("'")
	if err := w.SetFormulaGuard(DefaultStrictEscapeFormula()); !errors.Is(err, ErrInvalidArgument) {
		t.Fatalf("single-quote enclosure error = %v, want ErrInvalidArgument", err)
	}
	w2 := NewBufferWriter()
	_ = w2.SetEscape("")
	_ = w2.SetOutputBOM(BOMUTF16LE)
	if err := w2.SetFormulaGuard(DefaultStrictEscapeFormula()); !errors.Is(err, ErrInvalidArgument) {
		t.Fatalf("UTF-16LE BOM before guard error = %v, want ErrInvalidArgument", err)
	}
	w3 := NewBufferWriter()
	_ = w3.SetEscape("")
	if err := w3.SetFormulaGuard(DefaultStrictEscapeFormula()); err != nil {
		t.Fatal(err)
	}
	if err := w3.SetOutputBOM(BOMUTF16BE); !errors.Is(err, ErrInvalidArgument) {
		t.Fatalf("UTF-16BE BOM after guard error = %v, want ErrInvalidArgument", err)
	}

	// Multi-field row whose delimiter forms a sep= directive is neutralized.
	w4 := NewBufferWriter()
	_ = w4.SetEscape("")
	if err := w4.SetFormulaGuard(DefaultStrictEscapeFormula()); err != nil {
		t.Fatal(err)
	}
	if _, err := w4.InsertOne([]string{"sep=", ""}); err != nil {
		t.Fatal(err)
	}
	out4, err := w4.ToString()
	if err != nil {
		t.Fatal(err)
	}
	if !strings.HasPrefix(out4, "'sep=,") {
		t.Fatalf("multi-field sep= output = %q, want apostrophe-prefixed", out4)
	}

	// Raw invalid UTF-8 / non-UTF-8 BOM bytes in guarded fields are rejected.
	w5 := NewBufferWriter()
	_ = w5.SetEscape("")
	if err := w5.SetFormulaGuard(DefaultStrictEscapeFormula()); err != nil {
		t.Fatal(err)
	}
	if _, err := w5.InsertOne([]string{"\xFF\xFE=1+1"}); !errors.Is(err, ErrInvalidArgument) {
		t.Fatalf("raw UTF-16LE BOM field error = %v, want ErrInvalidArgument", err)
	}
	w6 := NewBufferWriter()
	_ = w6.SetEscape("")
	_ = w6.SetDelimiter("\x80")
	if err := w6.SetFormulaGuard(DefaultStrictEscapeFormula()); !errors.Is(err, ErrInvalidArgument) {
		t.Fatalf("non-ASCII delimiter under guard error = %v, want ErrInvalidArgument", err)
	}
}

func TestStreamFailedHeaderLookupPreservesErrorOnOverride(t *testing.T) {
	reader, err := NewStreamReader(
		strings.NewReader("a\nb\nc\nd\n"),
		WithHeaderOffset(10),
		WithLimits(Limits{MaxInputBytes: 150}),
	)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := reader.Header(); !errors.Is(err, ErrLimitExceeded) {
		t.Fatalf("Header() error = %v, want ErrLimitExceeded", err)
	}
	for _, err := range reader.Records("renamed") {
		if !errors.Is(err, ErrLimitExceeded) {
			t.Fatalf("Records(override) after failed Header() error = %v, want ErrLimitExceeded", err)
		}
		return
	}
	t.Fatal("Records(override) yielded no error after failed streaming Header()")
}

func TestHeaderlessCellFindFirstStopsAtSelection(t *testing.T) {
	input := io.MultiReader(strings.NewReader("first,1\n"), forbiddenFragmentRead{t})
	source, err := NewStreamReader(input)
	if err != nil {
		t.Fatal(err)
	}
	result, err := source.MatchingFirst("cell=1,1;20,1")
	if err != nil || result == nil {
		t.Fatalf("MatchingFirst = %v, %v", result, err)
	}
	row, err := result.First()
	if err != nil || !slices.Equal(row.Fields, []string{"first"}) {
		t.Fatalf("First = %v, %v", row, err)
	}
}

func TestBufferUpdateDetachesValidatorSlice(t *testing.T) {
	buf, err := NewBuffer("name")
	if err != nil {
		t.Fatal(err)
	}
	var retained []string
	buf.AddValidator(func(fields []string) bool {
		retained = fields
		return true
	}, "capture")
	if _, err := buf.Insert([]string{"ok"}); err != nil {
		t.Fatal(err)
	}
	if _, err := buf.Update(func(Record) bool { return true }, map[ColumnRef]string{ColName("name"): "updated"}); err != nil {
		t.Fatal(err)
	}
	retained[0] = "mutated-outside-budget"
	row, err := buf.First()
	if err != nil {
		t.Fatal(err)
	}
	if got, _ := row.Field("name"); got != "updated" {
		t.Fatalf("stored field mutated via retained validator slice: got %q, want %q", got, "updated")
	}
}
