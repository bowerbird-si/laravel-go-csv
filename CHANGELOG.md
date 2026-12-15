# Changelog

All notable changes to this package. The format follows
[Keep a Changelog](https://keepachangelog.com/en/1.1.0/), and versions follow the package standards'
versioning rules: while the version is `0.x`, a minor release may break, a patch never does.

## [Unreleased]

## [0.1.0] - 2026-12-15

Core package `github.com/bowerbird-si/laravel-go-csv` uses only the Go standard library (Go 1.27+).
Adapter package `github.com/bowerbird-si/laravel-go-csv/laravelcsv` requires `go.laravel.com` v0.3.0.

### Added

- Ported `league/csv` 9.31.1 with a stdlib-only core package (`csv`) verified against 118 PHP 8.5
  conformance fixtures: RFC 4180 and PHP `fgetcsv`/`fputcsv`-compatible streaming `Reader` and
  `Writer`, all five `Quoting` modes, header mapping and offsets, `BOM` detection and output,
  `CharsetConverter`, `SwapDelimiter`, `DelimiterStats`, `ColumnConsistency`, and configurable
  `TypeFormatter`. See [Migrating from PHP](docs/migrating-from-php.md) for API mappings and
  documented differences.
- Added `Statement` queries (all 16 `Comparison` operators and aliases, `Criteria` combinators,
  `MultiSort`, pagination, column projection, `When`), `ResultSet`, mutable `Buffer`, RFC 7111
  `FragmentFinder`, `DecodeRecords`, `InferSchema`, and `HTMLConverter`, `XMLConverter`, and
  `JsonConverter` (standard JSON and NDJSON).
- Added security controls: `EscapeFormula` (exact `league/csv` 9.31.1 behaviour),
  `DefaultStrictEscapeFormula` / `StrictEscapeFormula` (BOM, Unicode whitespace, zero-width, and
  full-width formula triggers), `Writer.SetFormulaGuard` (doubled quotes, UTF-8/ASCII-delimiter
  validation, post-formatter escaping, first-row `sep=` neutralization), bounded `DefaultLimits`,
  RFC 6266 `DownloadHeaders`, Unix `O_NONBLOCK|O_CLOEXEC` regular-file opens, and eight native Go
  fuzz targets with committed seed corpora.
- Added the `laravelcsv` adapter for Laravel for Go v0.3.0: `Package` registration and `Config`,
  `Download`, `StreamDownload` (strict formula guard enabled by default with `WithoutEscapeFormula`
  opt-out), `DownloadJSON`, `DownloadXML`, `HTMLResponse`, `FromUpload`, and `StreamFromUpload`.
- Added user guides, cookbook recipes, security documentation, migration guide, and `docs/home.toml`.
