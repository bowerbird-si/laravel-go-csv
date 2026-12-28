# laravel-go-csv

<!-- kit:badges -->
[![CI](https://img.shields.io/github/actions/workflow/status/bowerbird-si/laravel-go-csv/ci.yml?branch=main&style=flat&logo=githubactions&logoColor=white&label=CI)](https://github.com/bowerbird-si/laravel-go-csv/actions/workflows/ci.yml) [![status: alpha](https://img.shields.io/badge/status-alpha-orange?style=flat)](#status-and-licence) [![Go reference](https://img.shields.io/badge/pkg.go.dev-reference-blue?style=flat&logo=go)](https://pkg.go.dev/github.com/bowerbird-si/laravel-go-csv) [![docs](https://img.shields.io/badge/docs-guide-blue?style=flat&logo=readthedocs)](https://oss.bowerbird.si/go-csv/) [![PHP parity: full](https://img.shields.io/badge/parity-full%20%C2%B7%20118%20fixtures-brightgreen?style=flat&logo=php)](#php-parity) [![Go 1.27](https://img.shields.io/badge/Go-1.27-blue?style=flat&logo=go)](#compatibility) [![Licence: MIT](https://img.shields.io/badge/licence-MIT-blue?style=flat)](LICENSE) [![Discord](https://img.shields.io/badge/community-Discord-5865F2?style=flat&logo=discord)](https://bowerbird.si/community)
<!-- /kit:badges -->

Go port of [`league/csv`](https://github.com/thephpleague/csv): RFC 4180 streaming CSV reader and writer, Statement queries, header mapping, BOM and charset handling, and formula-injection escaping. Community package, not affiliated with Laravel.

The core uses the Go standard library. The reader can process a stream one record at a time.

## Quick start

```sh
go get github.com/bowerbird-si/laravel-go-csv
```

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

The same code is in [`example_test.go`](example_test.go); CI compiles it, and runs it when it has an `// Output:` line.

## PHP parity

<!-- kit:parity -->
Follows [league/csv](https://github.com/thephpleague/csv) 9.31.1 (commit `e12434c912f4`).

| Parity level | Abilities | Covered | Diverged | Planned | PHP fixtures | Last verified |
| --- | --- | --- | --- | --- | --- | --- |
| full | 37 | 30 | 7 | 0 | 118 | 2026-12-15 |

Every ability is listed in [`parity.toml`](https://github.com/bowerbird-si/laravel-go-csv/blob/main/parity.toml), with the tests that cover it or the reason it differs.
<!-- /kit:parity -->

## Differences from PHP

- Streaming Laravel CSV downloads use doubled quotes and apply strict formula escaping after user formatters.
  See the tested trigger handling in [CSV security](docs/security.md#spreadsheet-formula-injection). Use `laravelcsv.WithoutEscapeFormula()` for machine-to-machine streams that need raw cells.
- Compose charset and delimiter filters with Go I/O wrappers.
- `FindFirst` and `FindFirstOrFail` skip empty cell selections to return the first selection with records.
- Use `DecodeRecords` to map cells to typed Go structs with `csv` tags and use `InferSchema` for Go field types.
- Scan database results with `database/sql` and supply Go values to `TypeFormatter` or records to `NewResultSet`.
- Query regular expressions use Go's RE2-compatible syntax. The parser and query engine enforce
  finite resource limits by default.
- CharsetConverter supports UTF-8, UTF-16, UTF-32, ASCII, ISO-8859-1, ISO-8859-15 and Windows-1252.
  For other PHP mbstring encodings such as SJIS, transcode the stream before passing it to the CSV reader.
  Malformed input in supported encodings decodes to the Unicode replacement character.
- The XML converter uses namespace-free names and returns a string. The HTML converter rejects
  configurable attributes that can run scripts or load resources.

## Installation and configuration

See the [guide](https://github.com/bowerbird-si/laravel-go-csv/blob/main/docs/index.md).

## Compatibility

<!-- kit:compatibility -->
| Module | Framework | Lowest supported | Latest tested | Go |
| --- | --- | --- | --- | --- |
| `github.com/bowerbird-si/laravel-go-csv` | `go.laravel.com` v0.7.0 | v0.7.0 | v0.7.0 | 1.27 |
<!-- /kit:compatibility -->

<!-- kit:counts -->
85 tests · 118 PHP fixtures · 8 fuzz targets (counted by `kit readme`)
<!-- /kit:counts -->

<!-- kit:related -->
## Related packages

- [`laravel-rust-csv`](https://github.com/bowerbird-si/laravel-rust-csv): the Rust version of this package.
<!-- /kit:related -->

## Contributing

Issues and pull requests are welcome, of any size: bug reports, failing test cases, docs fixes, new
features. Contributions written with AI coding agents are welcome too; please say what you checked. Run
`scripts/kit ci` before opening a pull request, and see [CONTRIBUTING.md](CONTRIBUTING.md). If you aren't
sure, open an issue first.

## Credits

Based on [league/csv](https://github.com/thephpleague/csv). Its licence notice is in [NOTICE](NOTICE).

## Status and licence

Maintenance status: active.

<!-- kit:licence -->
Licence: [MIT](LICENSE).
<!-- /kit:licence -->

Community package, not affiliated with Laravel.
