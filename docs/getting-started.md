# Getting started

Install `laravel-go-csv`, parse a streaming CSV document into typed Go structs, and wire up formula-safe CSV downloads in Laravel for Go.

## Prerequisites

- Go 1.27 or newer
- For HTTP downloads and multipart uploads: Laravel for Go `v0.3.0` (`go.laravel.com`)

The root `csv` package uses only the Go standard library, so you can import it from any Go service, CLI, or worker without pulling in framework dependencies.

## Installation

```shellscript
go get github.com/bowerbird-si/laravel-go-csv
```

## Parse a CSV stream

Use `NewStreamReader` to process a CSV input one record at a time without buffering the entire file in memory. Pass `WithHeaderOffset(0)` to map columns by header name and `WithEscape("")` for strict RFC 4180 escaping.

```go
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
```

## Stream a CSV download in Laravel for Go

Register `laravelcsv.New()` in your application packages (optional if you accept the defaults) and return `laravelcsv.StreamDownload` from a route handler. `StreamDownload` enables strict spreadsheet formula escaping by default and validates RFC 6266 download headers before writing bytes.

```go
app, err := laravel.New(laravel.Options{
	Packages: []laravel.Package{
		laravelcsv.New(func(cfg *laravelcsv.Config) {
			cfg.OutputBOM = csv.BOMUTF8
		}),
	},
	Routes: laravel.Routes{
		Bare: func(route *routing.Router, _ *config.Config) {
			route.Get("/reports/scores.csv", func(r *web.Request) *web.Response {
				res, err := laravelcsv.From(r).StreamDownload("scores.csv", func(w *csv.Writer) error {
					if _, err := w.InsertOne([]string{"course", "score"}); err != nil {
						return err
					}
					_, err := w.InsertOne([]string{"algebra", "12"})
					return err
				})
				if err != nil {
					return web.Text("export error").WithStatus(http.StatusInternalServerError)
				}
				return res
			})
		},
	},
})
```

## Next

- Read [Reading and writing](reading-and-writing.md) for custom delimiters, quoting modes, BOM handling, and charset conversion.
- Read [Queries and converters](queries-and-converters.md) for `Statement` queries, RFC 7111 fragments, and HTML/XML/JSON exports.
- Read [CSV security](security.md) before exporting untrusted cells or accepting public CSV uploads.
