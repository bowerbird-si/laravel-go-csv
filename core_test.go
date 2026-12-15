package csv

import (
	"bufio"
	"bytes"
	"errors"
	"io"
	"math"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"
	"testing/iotest"
)

func mustReader(t *testing.T, data string, opts ...ReaderOption) *Reader {
	t.Helper()
	r, err := NewReaderFromString(data, opts...)
	if err != nil {
		t.Fatal(err)
	}
	return r
}

func rowsOf(t *testing.T, data TabularData) []Record {
	t.Helper()
	var rows []Record
	for row, err := range data.Records() {
		if err != nil {
			t.Fatal(err)
		}
		rows = append(rows, row)
	}
	return rows
}

func TestParserDialectAndOffsets(t *testing.T) {
	data := "\xef\xbb\xbf\"a,b\";z\r\n\r\n  \"x\r\ny\rz\n\";last\n\"m\\\"n\";\n\"unclosed"
	for _, stream := range []bool{false, true} {
		opts := []ReaderOption{WithDelimiter(";"), WithEmptyRecords()}
		r := mustReader(t, data, opts...)
		if stream {
			var err error
			r, err = NewStreamReader(iotest.OneByteReader(strings.NewReader(data)), opts...)
			if err != nil {
				t.Fatal(err)
			}
		}
		rows := rowsOf(t, r)
		want := [][]string{{"a,b", "z"}, {}, {"x\r\ny\rz\n", "last"}, {"m\\\"n", ""}, {"unclosed"}}
		if len(rows) != len(want) {
			t.Fatalf("got %d rows: %#v", len(rows), rows)
		}
		for i, row := range rows {
			if row.Offset != i || !reflect.DeepEqual(row.Fields, want[i]) {
				t.Errorf("stream=%t row %d: %#v", stream, i, row)
			}
		}
	}
	r := mustReader(t, "a\n\nb\n")
	if got := rowsOf(t, r)[1].Offset; got != 2 {
		t.Errorf("physical offset = %d, want 2", got)
	}
	r = mustReader(t, "'a''b'|z\n", WithDelimiter("|"), WithEscape("'"), WithEnclosure("'"))
	if got := rowsOf(t, r)[0].Fields; !slices.Equal(got, []string{"a'b", "z"}) {
		t.Errorf("custom controls: %q", got)
	}
	r = mustReader(t, string(BOMUTF8)+"\"a,b\"\n", WithInputBOM())
	if got := rowsOf(t, r)[0].Fields; !slices.Equal(got, []string{string(BOMUTF8) + "\"a", "b\""}) {
		t.Errorf("retained BOM: %q", got)
	}
}

func TestHeaderMappingAndStream(t *testing.T) {
	r, err := NewStreamReader(strings.NewReader("before,1\nname,count,other\nafter,2\n"),
		WithHeaderOffset(1))
	if err != nil {
		t.Fatal(err)
	}
	header, err := r.Header()
	if err != nil || !slices.Equal(header, []string{"name", "count", "other"}) {
		t.Fatalf("header %v: %v", header, err)
	}
	rows := rowsOf(t, r)
	if len(rows) != 2 || rows[0].Offset != 0 || rows[1].Offset != 2 || rows[1].NullableMap()["other"] != nil {
		t.Fatalf("rows: %#v", rows)
	}
	if _, ok := rows[1].Field("unknown"); ok {
		t.Fatal("unknown field marked present")
	}
	if _, err := r.First(); !errors.Is(err, ErrUnavailableStream) {
		t.Fatalf("second stream traversal: %v", err)
	}
	r = mustReader(t, "x,x\na,b\n", WithHeaderOffset(0))
	if _, err := r.Header(); !errors.Is(err, ErrSyntax) {
		t.Fatalf("duplicate header: %v", err)
	}
	rows = nil
	for row, err := range r.Records("first", "second") {
		if err != nil {
			t.Fatal(err)
		}
		rows = append(rows, row)
	}
	if len(rows) != 1 || rows[0].Map()["second"] != "b" {
		t.Fatalf("override failed: %#v", rows)
	}
}

func TestLimitsAndOptions(t *testing.T) {
	for _, test := range []struct {
		input  string
		limits Limits
	}{
		{`"abcdefgh`, Limits{MaxFieldBytes: 4}},
		{"a,b,c", Limits{MaxFieldsPerRecord: 2}},
		{`"abcdefghijklmnop"`, Limits{MaxRecordBytes: 6}},
	} {
		r, err := NewStreamReader(strings.NewReader(test.input), WithLimits(test.limits))
		if err != nil {
			t.Fatal(err)
		}
		if _, err := r.First(); !errors.Is(err, ErrLimitExceeded) {
			t.Errorf("%q: %v", test.input, err)
		}
	}
	for _, opt := range []ReaderOption{WithDelimiter("é"), WithEnclosure(""), WithEscape("xx"), WithHeaderOffset(-2)} {
		if _, err := NewReaderFromString("a", opt); !errors.Is(err, ErrInvalidArgument) {
			t.Errorf("invalid reader option: %v", err)
		}
	}
	for _, data := range []string{"123", "1234"} {
		_, err := NewReaderFromReader(strings.NewReader(data), WithLimits(Limits{MaxInputBytes: 3}))
		if errors.Is(err, ErrLimitExceeded) != (len(data) == 4) {
			t.Errorf("limit %q: %v", data, err)
		}
	}
}

func TestReaderPathAndRawExport(t *testing.T) {
	dir := t.TempDir()
	if _, err := NewReaderFromPath(dir); !errors.Is(err, ErrUnavailableStream) {
		t.Fatalf("directory: %v", err)
	}
	file := filepath.Join(dir, "table.csv")
	if err := os.WriteFile(file, []byte(string(BOMUTF8)+"one,two\n"), 0600); err != nil {
		t.Fatal(err)
	}
	r, err := NewReaderFromPath(file)
	if err != nil {
		t.Fatal(err)
	}
	if err := r.SetOutputBOM(BOMUTF16BE); err != nil {
		t.Fatal(err)
	}
	var out bytes.Buffer
	n, err := r.WriteTo(&out)
	want := string(BOMUTF16BE) + "one,two\n"
	if err != nil || n != int64(len(want)) || out.String() != want {
		t.Fatalf("raw output %q, %d: %v", out.String(), n, err)
	}
	var sizes []int
	for chunk, err := range r.Chunk(3) {
		if err != nil {
			t.Fatal(err)
		}
		sizes = append(sizes, len(chunk))
	}
	if !slices.Equal(sizes, []int{2, 3, 3, 2}) {
		t.Errorf("chunk sizes %v", sizes)
	}
}

func TestDelimiterStatsPreservesSettings(t *testing.T) {
	r := mustReader(t, "c1;c2\na,b;c\n", WithHeaderOffset(0), WithDelimiter(";"))
	stats, err := DelimiterStats(r, []string{",", ";", ",,", ","}, -1)
	if err != nil || !reflect.DeepEqual(stats, map[string]int{",": 3, ";": 6, ",,": 0}) {
		t.Fatalf("stats %v: %v", stats, err)
	}
	header, err := r.Header()
	if err != nil || !slices.Equal(header, []string{"c1", "c2"}) {
		t.Fatalf("settings changed: %q %v", header, err)
	}
}

func TestWriterModesAndValidation(t *testing.T) {
	for _, test := range []struct {
		quoting Quoting
		fields  []string
		want    string
	}{
		{QuotingMinimal, []string{"a b", "a\tb", `x\"y`, `x"y`}, "\"a b\",\"a\tb\",\"x\\\"y\",\"x\"\"y\"\r\n"},
		{QuotingAll, []string{"1", `x\"y`}, "\"1\",\"x\\\"\"y\"\r\n"},
		{QuotingNone, []string{"a,b", "q"}, "a,b,q\r\n"},
		{QuotingNonNumeric, []string{"1e2", ".4", " 3 ", "4\t", "NaN"}, "1e2,.4, 3 ,\"4\t\",\"NaN\"\r\n"},
		{QuotingEscapeOnly, []string{"a,b\\c\rd\ne"}, "a\\,b\\\\c\\rd\\ne\r\n"},
	} {
		w := NewBufferWriter()
		w.SetEndOfLine("\r\n")
		if err := w.SetQuoting(test.quoting); err != nil {
			t.Fatal(err)
		}
		if _, err := w.InsertOne(test.fields); err != nil {
			t.Fatal(err)
		}
		if got, err := w.ToString(); err != nil || got != test.want {
			t.Errorf("mode %d: got %q want %q (%v)", test.quoting, got, test.want, err)
		}
	}
	var buf bytes.Buffer
	out := bufio.NewWriter(&buf)
	w := NewWriter(out)
	n := 2
	if err := w.SetFlushThreshold(&n); err != nil {
		t.Fatal(err)
	}
	w.AddFormatter((EscapeFormula{}).EscapeRecord)
	consistency, err := NewColumnConsistency(-1)
	if err != nil {
		t.Fatal(err)
	}
	w.AddValidator(consistency.Validate, "columns")
	for _, row := range [][]string{{"=x"}, {"plain"}} {
		if _, err := w.InsertOne(row); err != nil {
			t.Fatal(err)
		}
	}
	if buf.String() != "'=x\nplain\n" {
		t.Fatalf("flush threshold: %q", buf.String())
	}
	var insert *CannotInsertRecordError
	if _, err := w.InsertOne([]string{"too", "many"}); !errors.As(err, &insert) ||
		insert.Validator != "columns" || !errors.Is(err, ErrCannotInsertRecord) {
		t.Fatalf("validator error: %v", err)
	}
	if err := w.SetEscape(""); err != nil {
		t.Fatal(err)
	}
	if err := w.SetQuoting(QuotingEscapeOnly); !errors.Is(err, ErrInvalidArgument) {
		t.Fatalf("escape-only: %v", err)
	}
	if err := w.SetDelimiter("."); err != nil {
		t.Fatal(err)
	}
	if err := w.SetQuoting(QuotingNonNumeric); !errors.Is(err, ErrInvalidArgument) {
		t.Fatalf("nonnumeric: %v", err)
	}
	want := []string{"", "1", "0", "12", "1.25"}
	got, err := TypeFormatter([]any{nil, true, false, 12, 1.25})
	if err != nil || !slices.Equal(got, want) {
		t.Fatalf("format %v: %v", got, err)
	}
	if _, err := TypeFormatter([]any{math.Inf(1)}); !errors.Is(err, ErrInvalidArgument) {
		t.Fatalf("infinite float: %v", err)
	}
}

func TestBOMCharsetAndSwap(t *testing.T) {
	if bom, ok := TryBOMFromSequence([]byte("\xff\xfe\x00\x00a")); !ok || bom != BOMUTF32LE {
		t.Fatalf("BOM = %q", bom)
	}
	for _, name := range []string{"UTF-8", "UTF-16", "UTF-16BE", "UTF-16LE", "UTF-32", "UTF-32BE", "UTF-32LE"} {
		encode, err := NewCharsetConverter("utf8", name)
		if err != nil {
			t.Fatal(err)
		}
		decode, err := NewCharsetConverter(name, "utf8")
		if err != nil {
			t.Fatal(err)
		}
		text := "a€😀"
		encoded := encode.ConvertString(text)
		output, err := io.ReadAll(decode.NewReader(iotest.OneByteReader(strings.NewReader(encoded))))
		if err != nil || string(output) != text {
			t.Fatalf("%s reader: %q %v", name, output, err)
		}
		var buf bytes.Buffer
		writer := decode.NewWriter(&buf)
		for i := range len(encoded) {
			if _, err := writer.Write([]byte{encoded[i]}); err != nil {
				t.Fatal(err)
			}
		}
		if err := writer.Close(); err != nil || buf.String() != text {
			t.Fatalf("%s writer: %q %v", name, buf.String(), err)
		}
	}
	for _, test := range []struct{ encoding, bytes, decoded string }{
		{"UTF-16", "\xff\xfea\x00", "a"},
		{"UTF-16LE", "\xff\xfea\x00\x00\xd8", "a�"},
		{"UTF-32", "\xff\xfe\x00\x00a\x00\x00\x00", "a"},
		{"LATIN1", "\xe9", "é"},
		{"LATIN9", "\xa4", "€"},
		{"CP1252", "\x80\x93\x94", "€“”"},
		{"ASCII", "a\xff", "a�"},
	} {
		c, err := NewCharsetConverter(test.encoding, "utf8")
		if err != nil {
			t.Fatal(err)
		}
		if got := c.SkipBOM().ConvertString(test.bytes); got != test.decoded {
			t.Errorf("%s: %q, want %q", test.encoding, got, test.decoded)
		}
	}
	swap, err := NewSwapDelimiter("aba", ",")
	if err != nil {
		t.Fatal(err)
	}
	output, err := io.ReadAll(swap.NewReader(iotest.OneByteReader(strings.NewReader("aababaXab"))))
	if err != nil || string(output) != "a,baXab" {
		t.Fatalf("swap: %q %v", output, err)
	}
	var outputWriter bytes.Buffer
	w := swap.NewWriter(&outputWriter)
	if _, err := io.WriteString(w, "a,b"); err != nil {
		t.Fatal(err)
	}
	if err := w.Close(); err != nil || outputWriter.String() != "aabab" {
		t.Fatalf("write swap: %q %v", outputWriter.String(), err)
	}
}

func TestFormulaAndDownloadHeaders(t *testing.T) {
	f, err := NewEscapeFormula("'", "\n", "|")
	if err != nil {
		t.Fatal(err)
	}
	fields := []string{"", "'hello", "'=x", "=x", "\tword", "|x", "\nx", "plain"}
	want := []string{"", "''hello", "''=x", "'=x", "'\tword", "'|x", "'\nx", "plain"}
	if got := f.EscapeRecord(fields); !slices.Equal(got, want) || !slices.Equal(f.UnescapeRecord(got), fields) {
		t.Fatalf("formula round trip: %q", got)
	}
	h, err := DownloadHeaders("résumé 100%.csv", "text/csv")
	if err != nil {
		t.Fatal(err)
	}
	if got := h.Get("Content-Disposition"); got != "attachment; filename=\"rsum 100.csv\"; filename*=UTF-8''r%c3%a9sum%c3%a9%20100%25.csv" {
		t.Errorf("disposition: %q", got)
	}
	for _, bad := range []string{"a/b", "a\\b", "a\r", "a\n", "a\x00"} {
		if _, err := DownloadHeaders(bad, "text/csv"); !errors.Is(err, ErrInvalidArgument) {
			t.Errorf("%q: %v", bad, err)
		}
	}
	if _, err := DownloadHeaders("a", "text/csv\x00"); !errors.Is(err, ErrInvalidArgument) {
		t.Errorf("content type: %v", err)
	}
}

func TestParserOverlappingControlsAndCarriageReturns(t *testing.T) {
	r := mustReader(t, ",a,,b,\n", WithDelimiter(","), WithEnclosure(","))
	if got := rowsOf(t, r)[0].Fields; !slices.Equal(got, []string{"a,b"}) {
		t.Errorf("overlapping delimiter and enclosure: %q", got)
	}
	r = mustReader(t, "a\r\rb\r\r\n", WithDelimiter("\r"))
	if got := rowsOf(t, r)[0].Fields; !slices.Equal(got, []string{"a", "", "b", ""}) {
		t.Errorf("carriage-return delimiter: %q", got)
	}
	r = mustReader(t, "x\r\r,y\r\r\r\n")
	if got := rowsOf(t, r)[0].Fields; !slices.Equal(got, []string{"x\r", "y\r"}) {
		t.Errorf("carriage-return trimming: %q", got)
	}
}

type failingReader struct{ err error }

func (r *failingReader) Read([]byte) (int, error) {
	err := r.err
	r.err = io.EOF
	return 0, err
}

func TestStreamPropagatesReadErrors(t *testing.T) {
	failure := errors.New("read failed")
	input := &failingReader{failure}
	r, err := NewStreamReader(input)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := r.First(); !errors.Is(err, failure) {
		t.Fatalf("BOM probing masked read error: %v", err)
	}

	r, err = NewStreamReader(io.MultiReader(strings.NewReader("a"), &failingReader{io.ErrUnexpectedEOF}))
	if err != nil {
		t.Fatal(err)
	}
	var out strings.Builder
	if n, err := r.WriteTo(&out); n != 1 || out.String() != "a" || !errors.Is(err, io.ErrUnexpectedEOF) {
		t.Fatalf("raw read did not preserve source error: %d %q %v", n, out.String(), err)
	}
}

func TestStrictEscapeFormula(t *testing.T) {
	formulas, err := StrictEscapeFormula("|")
	if err != nil {
		t.Fatal(err)
	}
	for _, field := range []string{
		" =CMD|' /C calc'!A0", "  +1+1", "\n=1+1", "\ttext", "\rtext",
		"\ntext", "\vtext", "\ftext", " \t\r\n\v\f@SUM(1+1)", "  |pipe", "'normal",
	} {
		escaped := formulas.EscapeField(field)
		if escaped != "'"+field || formulas.UnescapeField(escaped) != field {
			t.Errorf("field %q escaped to %q and unescaped to %q", field, escaped, formulas.UnescapeField(escaped))
		}
	}
	for _, field := range []string{"", "hello", " leading text", "   ", " 'normal"} {
		if got := formulas.EscapeField(field); got != field || formulas.UnescapeField(got) != field {
			t.Errorf("safe field %q changed to %q", field, got)
		}
	}
	for _, trigger := range []string{"", "||", "é", "'"} {
		if _, err := StrictEscapeFormula(trigger); !errors.Is(err, ErrInvalidArgument) {
			t.Errorf("strict trigger %q: got %v, want ErrInvalidArgument", trigger, err)
		}
	}
}

func TestReaderBOMInspectionPreservesStream(t *testing.T) {
	for _, include := range []bool{false, true} {
		r, err := NewStreamReader(strings.NewReader(string(BOMUTF8) + "a,b\n1,2\n"))
		if err != nil {
			t.Fatal(err)
		}
		if include {
			r.IncludeInputBOM()
		}
		if bom, err := r.InputBOM(); err != nil || bom != BOMUTF8 {
			t.Fatalf("included %v: initial BOM = %q, %v", include, bom, err)
		}
		if err := r.SetHeaderOffset(0); err != nil {
			t.Fatal(err)
		}
		header, err := r.Header()
		first := "a"
		if include {
			first = string(BOMUTF8) + first
		}
		if err != nil || !slices.Equal(header, []string{first, "b"}) {
			t.Fatalf("included %v: header = %q, %v", include, header, err)
		}
		if rows := rowsOf(t, r); len(rows) != 1 || !slices.Equal(rows[0].Fields, []string{"1", "2"}) {
			t.Fatalf("included %v: records = %#v", include, rows)
		}
		if bom, err := r.InputBOM(); err != nil || bom != BOMUTF8 {
			t.Fatalf("included %v: final BOM = %q, %v", include, bom, err)
		}
	}
	r := mustReader(t, "a,b\n1,2\n", WithHeaderOffset(0))
	if err := r.ClearHeaderOffset(); err != nil {
		t.Fatal(err)
	}
	if rows := rowsOf(t, r); len(rows) != 2 || len(rows[0].Header) != 0 {
		t.Fatalf("cleared header: records = %#v", rows)
	}
}
