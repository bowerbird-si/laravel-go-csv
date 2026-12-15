package csv

import (
	"bytes"
	"encoding/json"
	"encoding/xml"
	"errors"
	"reflect"
	"slices"
	"strings"
	"testing"
)

func TestTableOperations(t *testing.T) {
	r := mustReader(t, "key,value,tail\na,\nb,2,c\nd\n", WithHeaderOffset(0))
	if n, err := r.Count(); n != 3 || err != nil {
		t.Fatalf("count %d %v", n, err)
	}
	if row, err := r.Last(); row.Offset != 3 || err != nil {
		t.Fatalf("last %#v %v", row, err)
	}
	if v, ok, err := r.Value(ColName("value")); v != "" || !ok || err != nil {
		t.Fatalf("value %q %v %v", v, ok, err)
	}
	var column []string
	for value, err := range r.FetchColumn(ColIndex(1)) {
		if err != nil {
			t.Fatal(err)
		}
		column = append(column, value)
	}
	if !slices.Equal(column, []string{"", "2"}) {
		t.Errorf("column %q", column)
	}
	var pairs []Pair
	for pair, err := range r.FetchPairs(ColName("key"), ColName("value")) {
		if err != nil {
			t.Fatal(err)
		}
		pairs = append(pairs, pair)
	}
	if len(pairs) != 3 || pairs[2].Key != "d" || pairs[2].Value != nil || pairs[0].Value == nil {
		t.Errorf("pairs %#v", pairs)
	}
	var counts []int
	for chunk, err := range r.ChunkBy(2) {
		if err != nil {
			t.Fatal(err)
		}
		counts = append(counts, len(chunk))
	}
	if !slices.Equal(counts, []int{2, 1}) {
		t.Errorf("chunks %v", counts)
	}
	if ok, err := r.Exists(func(row Record) bool { return row.Offset == 2 }); !ok || err != nil {
		t.Fatalf("exists %v %v", ok, err)
	}
	projected, err := r.SelectAllExcept(ColName("value"))
	if err != nil {
		t.Fatal(err)
	}
	row := rowsOf(t, projected)[1]
	if !reflect.DeepEqual(row.Map(), map[string]string{"key": "b", "tail": "c"}) {
		t.Fatalf("projection %#v", row)
	}
	renamed, err := r.MapHeader([]string{"name", "number"})
	if err != nil || rowsOf(t, renamed)[1].Map()["name"] != "b" {
		t.Fatalf("header mapping: %v", err)
	}
}

func TestStatementFiltersSortAndProjection(t *testing.T) {
	r := mustReader(t, "id,rank,alt\nz,20,20\na,3,7\nb,3,3\nc,10,5\n", WithHeaderOffset(0))
	base := NewStatement().AndWhere(ColName("rank"), "GT", 2)
	query := base.AndWhereColumn(ColName("rank"), ComparisonEquals, ColName("alt")).
		OrWhereOffset("is", 4).OrderByAsc(ColName("rank")).OrderByDesc(ColName("id")).
		Offset(1).Limit(2).Select(ColIndex(-1), ColName("id"))
	result, err := query.Process(r)
	if err != nil {
		t.Fatal(err)
	}
	rows := rowsOf(t, result)
	if len(rows) != 2 || rows[0].Offset != 4 || rows[1].Offset != 1 ||
		!slices.Equal(rows[0].Fields, []string{"5", "c"}) {
		t.Fatalf("statement result: %#v", rows)
	}
	baseResult, err := base.Process(r)
	if err != nil || len(rowsOf(t, baseResult)) != 4 {
		t.Fatalf("base changed: %v", err)
	}
	cols, err := NewStatement().AndWhereColumn(ColIndex(1), "BETWEEN", []ColumnRef{ColIndex(1), ColIndex(2)}).Process(r)
	if err != nil || len(rowsOf(t, cols)) != 3 {
		t.Fatalf("column range: %v", err)
	}
	for _, tc := range []struct {
		op                 string
		subject, reference any
		want               bool
	}{
		{"EQ", "1", 1, false}, {"<>", "1", 1, true}, {"GREATER THAN", "20", "3", true},
		{"GTE", "2", "2", true}, {"LT", "1", "2", true}, {"LESSER THAN OR EQUAL", "3", "2", false},
		{"NOT_BETWEEN", 1, []int{2, 3}, true}, {"IN", 3, []int{1, 3}, true},
		{"NOT IN", "3", []int{1, 3}, true}, {"CONTAINS", "abcd", "bc", true},
		{"DOES NOT CONTAIN", "abcd", "ef", true}, {"START WITH", "abcd", "ab", true},
		{"END WITH", "abcd", "cd", true}, {"REGEXP", "ABC", "/^a/i", true},
		{"NOT REGEXP", "ABC", "^[a-z]", true},
	} {
		op, err := ComparisonFromOperator(tc.op)
		if err != nil {
			t.Fatal(err)
		}
		if got, err := op.Compare(tc.subject, tc.reference); got != tc.want || err != nil {
			t.Errorf("%s: got %v, want %v (%v)", tc.op, got, tc.want, err)
		}
	}
	limits := DefaultLimits()
	limits.MaxRegexLength, limits.MaxSortRecords = 4, 2
	r = mustReader(t, "a\nb\nc\n", WithLimits(limits))
	if _, err := (Statement{}).AndWhere(ColIndex(0), "regexp", "abcdef").Process(r); !errors.Is(err, ErrLimitExceeded) {
		t.Errorf("regex limit: %v", err)
	}
	if _, err := (Statement{}).AndWhere(ColIndex(0), "regexp", "(x").Process(r); !errors.Is(err, ErrInvalidArgument) {
		t.Errorf("invalid regex: %v", err)
	}
	if _, err := (Statement{}).OrderByAsc(ColIndex(0)).Process(r); !errors.Is(err, ErrLimitExceeded) {
		t.Errorf("sort limit: %v", err)
	}
}

func TestCriteriaTruthTables(t *testing.T) {
	yes := func(Record) bool { return true }
	no := func(Record) bool { return false }
	for i, criterion := range []Criteria{
		CriteriaAll(yes, yes), CriteriaAny(no, yes), CriteriaNone(no, no), CriteriaXany(yes, no, yes, yes),
		CriteriaAll(yes).And(yes), CriteriaAll(no).Or(yes), CriteriaAll(no).Not(no),
		CriteriaAll(yes).AndNot(no), CriteriaAll(no).OrNot(no), CriteriaAll(no).Xor(yes), CriteriaAll(no).XorNot(no),
	} {
		if !criterion(Record{}) {
			t.Errorf("criterion %d false", i)
		}
	}
	if CriteriaXany(yes, yes)(Record{}) || CriteriaAll(no, yes)(Record{}) {
		t.Fatal("negative truth table failed")
	}
}

func TestFragments(t *testing.T) {
	r := mustReader(t, "id,name,score\n1,a,10\n2,b,20\n3,c,30\n", WithHeaderOffset(0))
	row, err := r.MatchingFirstOrFail("row=02-3;03-*")
	if err != nil {
		t.Fatal(err)
	}
	rows := rowsOf(t, row)
	if len(rows) != 3 || rows[0].Offset != 1 {
		t.Fatalf("row ranges %#v", rows)
	}
	column, err := r.MatchingFirstOrFail("col=03-999999;1;3")
	if err != nil {
		t.Fatal(err)
	}
	if got := rowsOf(t, column)[0].Fields; !slices.Equal(got, []string{"10", "1"}) {
		t.Fatalf("columns %q", got)
	}
	cells, err := r.Matching("cell=02,02-03,03;1,1")
	if err != nil || len(cells) != 2 {
		t.Fatalf("cell selections: %d %v", len(cells), err)
	}
	if got := rowsOf(t, cells[0]); len(got) != 2 || !slices.Equal(got[0].Fields, []string{"b", "20"}) {
		t.Fatalf("cell range %#v", got)
	}
	for _, expression := range []string{"row=0", "col=2-1", "row=999999999999999999999999", "row=2;bad", "cell=1,99"} {
		if _, err := r.MatchingFirstOrFail(expression); !errors.Is(err, ErrFragmentNotFound) {
			t.Errorf("%s: %v", expression, err)
		}
	}
}

func TestBufferEditsAndSchema(t *testing.T) {
	buf, err := NewBuffer("id", "amount", "flag", "date")
	if err != nil {
		t.Fatal(err)
	}
	buf.AddValidator(func(fields []string) bool { return fields[0] != "reject" }, "id")
	if _, err := buf.Insert([]string{"1", "1.5", "yes", "2026-12-15"}, []string{"reject", "2", "no", "2026-12-16"}); !errors.Is(err, ErrCannotInsertRecord) {
		t.Fatalf("insert validation %v", err)
	}
	if n, _ := buf.Count(); n != 0 {
		t.Fatal("partial insertion")
	}
	if _, err := buf.Insert([]string{"1", "1.5", "yes", "2026-12-15"}, []string{"2", "2", "no", "2026-12-16"}); err != nil {
		t.Fatal(err)
	}
	if n, err := buf.Update(func(row Record) bool { return row.Offset == 1 }, map[ColumnRef]string{ColName("amount"): "3"}); n != 1 || err != nil {
		t.Fatalf("update %d %v", n, err)
	}
	schema, err := buf.InferSchema()
	want := map[string]FieldType{"id": FieldTypeInt, "amount": FieldTypeFloat, "flag": FieldTypeBool, "date": FieldTypeDate}
	if err != nil || !reflect.DeepEqual(schema.Types(), want) {
		t.Fatalf("schema %#v %v", schema, err)
	}
	if n := buf.Delete(func(row Record) bool { return row.Offset == 0 }); n != 1 || rowsOf(t, buf)[0].Offset != 1 {
		t.Fatal("delete did not preserve the retained offset")
	}
	writer := NewBufferWriter()
	if _, err := buf.To(writer, true); err != nil {
		t.Fatal(err)
	}
	if got, _ := writer.ToString(); got != "id,amount,flag,date\n2,3,no,2026-12-16\n" {
		t.Errorf("buffer save: %q", got)
	}
	buf.Truncate()
	if n, _ := buf.Count(); n != 0 {
		t.Fatal("truncate left records")
	}
}

func TestMarkupConverters(t *testing.T) {
	r := mustReader(t, "name,data\n<script>,\"A & B\"\n", WithHeaderOffset(0))
	if _, err := (HTMLConverter{}).Table("class", "bad id"); !errors.Is(err, ErrInvalidArgument) {
		t.Errorf("HTML id: %v", err)
	}
	if _, err := (HTMLConverter{}).Td("OnClick"); !errors.Is(err, ErrInvalidArgument) {
		t.Errorf("HTML attribute: %v", err)
	}
	htmlConverter, err := (HTMLConverter{}).Td("data-name")
	if err != nil {
		t.Fatal(err)
	}
	html, err := htmlConverter.Convert(r, []string{"<Name>", "&Data"})
	if err != nil || html != `<table><thead><tr><th scope="col">&lt;Name&gt;</th><th scope="col">&amp;Data</th></tr></thead><tbody><tr><td data-name="name">&lt;script&gt;</td><td data-name="data">A &amp; B</td></tr></tbody></table>` {
		t.Fatalf("HTML %q: %v", html, err)
	}
	xmlConverter, err := (XMLConverter{}).FieldElement(nil, "column")
	if err != nil {
		t.Fatal(err)
	}
	document, err := xmlConverter.Convert(r)
	if err != nil || !strings.Contains(document, `<name column="name">&lt;script&gt;</name>`) {
		t.Fatalf("XML %q: %v", document, err)
	}
	decoder := xml.NewDecoder(strings.NewReader(document))
	var target struct {
		Name string `xml:"row>name"`
	}
	if err := decoder.Decode(&target); err != nil || target.Name != "<script>" {
		t.Fatalf("XML decode %#v: %v", target, err)
	}
	if _, err := (XMLConverter{}).RecordElement("element", "bad\"name"); !errors.Is(err, ErrInvalidArgument) {
		t.Errorf("XML attribute: %v", err)
	}
	if (XMLConverter{}).SupportsHeader([]string{"0bad"}) {
		t.Error("accepted invalid names")
	}
}

func TestJSONConverter(t *testing.T) {
	r := mustReader(t, "name,value\né,/\"\nsecond\n", WithHeaderOffset(0))
	for _, test := range []struct {
		format JsonFormat
		want   string
	}{
		{JsonFormatStandard, `[{"name":"\u00e9","value":"\/\""},{"name":"second","value":null}]`},
		{JsonFormatNdJson, "{\"name\":\"\\u00e9\",\"value\":\"\\/\\\"\"}\n{\"name\":\"second\",\"value\":null}\n"},
		{JsonFormatNdJsonHeader, "[\"name\",\"value\"]\n[\"\\u00e9\",\"\\/\\\"\"]\n[\"second\",null]\n"},
		{JsonFormatNdJsonHeaderLess, "[\"\\u00e9\",\"\\/\\\"\"]\n[\"second\",null]\n"},
	} {
		converter, err := (JsonConverter{}).Format(test.format).ChunkSize(1)
		if err != nil {
			t.Fatal(err)
		}
		if got, err := converter.Encode(r, "name", "value"); err != nil || got != test.want {
			t.Errorf("format %d: %q want %q (%v)", test.format, got, test.want, err)
		}
	}
	c, err := (JsonConverter{}).ForceObject().PrettyPrint(2)
	if err != nil {
		t.Fatal(err)
	}
	var out bytes.Buffer
	size, err := c.Save(r, &out)
	if err != nil || size != int64(out.Len()) || !json.Valid(out.Bytes()) ||
		!strings.Contains(out.String(), "\n  \"0\": {\n    \"name\": ") {
		t.Fatalf("pretty object %q: %v", out.String(), err)
	}
}

func TestDecodeRecords(t *testing.T) {
	type item struct {
		ID   int    `csv:"id"`
		Name string `csv:"name"`
	}
	r := mustReader(t, "id,name\n42,Tea\n", WithHeaderOffset(0))
	var got []item
	for value, err := range DecodeRecords[item](r) {
		if err != nil {
			t.Fatal(err)
		}
		got = append(got, value)
	}
	if !slices.Equal(got, []item{{ID: 42, Name: "Tea"}}) {
		t.Fatalf("decoded = %#v", got)
	}
}

func TestResultSetFromDatabaseValues(t *testing.T) {
	// Supply the values in the Go types returned by database/sql scans.
	fields, err := TypeFormatter([]any{int64(42), "Tea", float64(1.5), nil})
	if err != nil {
		t.Fatal(err)
	}
	result, err := NewResultSet([]Record{{Fields: fields}}, "id", "name", "price", "note")
	if err != nil {
		t.Fatal(err)
	}
	row, err := result.First()
	if err != nil {
		t.Fatal(err)
	}
	want := map[string]string{"id": "42", "name": "Tea", "price": "1.5", "note": ""}
	if got := row.Map(); !reflect.DeepEqual(got, want) {
		t.Fatalf("result row = %v, want %v", got, want)
	}
}
