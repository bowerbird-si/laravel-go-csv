package csv_test

import (
	"fmt"
	"strings"

	"github.com/bowerbird-si/laravel-go-csv"
)

func Example() {
	reader, err := csv.NewStreamReader(strings.NewReader("course,score\nalgebra,12\ngeometry,9\n"),
		csv.WithHeaderOffset(0), csv.WithEscape(""))
	if err != nil {
		panic(err)
	}
	type score struct {
		Course string `csv:"course"`
		Score  int    `csv:"score"`
	}
	for entry, err := range csv.DecodeRecords[score](reader) {
		if err != nil {
			panic(err)
		}
		fmt.Println(entry.Course, entry.Score)
	}
	// Output:
	// algebra 12
	// geometry 9
}
