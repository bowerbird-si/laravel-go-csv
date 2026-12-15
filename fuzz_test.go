package csv

import (
	"bytes"
	"errors"
	"io"
	"net/http"
	"slices"
	"strings"
	"testing"
	"testing/iotest"
)

func FuzzParseCSV(f *testing.F) {
	f.Fuzz(func(t *testing.T, data string, useEscape bool) {
		escape := ""
		if useEscape {
			escape = "\\"
		}
		opts := []ReaderOption{WithEscape(escape), WithEmptyRecords()}
		r, err := NewReaderFromString(data, opts...)
		if err != nil {
			t.Fatal(err)
		}
		buffered, err := r.AllRecords()
		if err != nil {
			if errors.Is(err, ErrLimitExceeded) {
				return
			}
			t.Fatal(err)
		}
		s, err := NewStreamReader(iotest.OneByteReader(strings.NewReader(data)), opts...)
		if err != nil {
			t.Fatal(err)
		}
		index := 0
		for row, err := range s.Records() {
			if err != nil {
				t.Fatal(err)
			}
			if index >= len(buffered) || row.Offset != buffered[index].Offset || !slices.Equal(row.Fields, buffered[index].Fields) {
				t.Fatalf("stream mismatch at row %d", index)
			}
			index++
		}
		if index != len(buffered) {
			t.Fatal("record count mismatch")
		}
	})
}

func FuzzEscapeFormulaRoundTrip(f *testing.F) {
	f.Fuzz(func(t *testing.T, value, prefix, trigger string) {
		formula, err := NewEscapeFormula(prefix, trigger)
		if err != nil {
			if len(trigger) == 1 {
				t.Fatal(err)
			}
			return
		}
		if got := formula.UnescapeField(formula.EscapeField(value)); got != value {
			t.Fatalf("round trip: %q became %q", value, got)
		}
	})
}

func FuzzCharsetConvert(f *testing.F) {
	f.Fuzz(func(t *testing.T, data []byte, mode uint8) {
		names := []string{"UTF-8", "UTF-16", "UTF-16BE", "UTF-16LE", "UTF-32", "UTF-32BE", "UTF-32LE", "ASCII", "LATIN1", "LATIN9", "CP1252"}
		converter, err := NewCharsetConverter(names[int(mode)%len(names)], "UTF-8")
		if err != nil {
			t.Fatal(err)
		}
		want := converter.ConvertBytes(data)
		got, err := io.ReadAll(converter.NewReader(iotest.OneByteReader(bytes.NewReader(data))))
		if err != nil || !bytes.Equal(got, want) {
			t.Fatalf("read filter: %q != %q (%v)", got, want, err)
		}
		var out bytes.Buffer
		writer := converter.NewWriter(&out)
		for _, b := range data {
			if _, err := writer.Write([]byte{b}); err != nil {
				t.Fatal(err)
			}
		}
		if err := writer.Close(); err != nil || !bytes.Equal(out.Bytes(), want) {
			t.Fatalf("write filter: %q != %q (%v)", out.Bytes(), want, err)
		}
	})
}

func FuzzFragmentFinder(f *testing.F) {
	f.Fuzz(func(t *testing.T, expression string) {
		r := mustReader(t, "id,name,score\n1,a,10\n2,b,20\n", WithHeaderOffset(0))
		results, err := r.Matching(expression)
		if err != nil {
			if errors.Is(err, ErrLimitExceeded) {
				return
			}
			t.Fatal(err)
		}
		for _, result := range results {
			for row, err := range result.Records() {
				if err != nil || row.width() > 3 {
					t.Fatalf("unexpected fragment row: %#v (%v)", row, err)
				}
			}
		}
	})
}

func FuzzDownloadHeaders(f *testing.F) {
	f.Fuzz(func(t *testing.T, filename, contentType string) {
		headers, err := DownloadHeaders(filename, contentType)
		invalid := contentType == "" || strings.ContainsAny(contentType, "\x00\r\n") || strings.ContainsAny(filename, "\x00\r\n/\\")
		if (err != nil) != invalid {
			t.Fatalf("invalid=%v: %v", invalid, err)
		}
		if err == nil {
			for _, value := range headers.Values(http.CanonicalHeaderKey("content-disposition")) {
				if strings.ContainsAny(value, "\x00\r\n") {
					t.Fatalf("unsafe header %q", value)
				}
			}
		}
	})
}

func FuzzBOMDetect(f *testing.F) {
	f.Fuzz(func(t *testing.T, data []byte) {
		bom, ok := TryBOMFromSequence(data)
		if ok {
			if !bytes.HasPrefix(data, bom.Bytes()) || bom.Length() == 0 {
				t.Fatalf("invalid BOM %q", bom)
			}
			if encoded, err := BOMFromEncoding(bom.Encoding()); encoded != bom || err != nil {
				t.Fatalf("encoding round trip %q: %v", encoded, err)
			}
		} else if bom != BOMNone {
			t.Fatalf("unexpected absent BOM %q", bom)
		}
	})
}
