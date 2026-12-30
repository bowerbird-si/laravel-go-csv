# Changelog

All notable changes to this package. The format follows
[Keep a Changelog](https://keepachangelog.com/en/1.1.0/), and versions follow the package standards'
versioning rules: while the version is `0.x`, a minor release may break, a patch never does.

## [Unreleased]

## [0.4.0] - 2026-12-30

### Changed

- **Breaking:** The exported Version constant now matches the module release. A test compares it with the latest release entry.

### Migration from 0.3

The expression csv.Version previously returned "0.1.0" and now returns "0.4.0". Update any snapshots that include the version. The value remains a string constant.

## [0.3.0] - 2026-12-28

Requires `go.laravel.com` v0.7.0 (was v0.4.0).

### Changed

- **Breaking:** requires `go.laravel.com` v0.7.0 (was v0.4.0).

### Migration from 0.2

Before, your application's `go.mod` listed:

```go
require (
    github.com/bowerbird-si/laravel-go-csv v0.2.0
    go.laravel.com v0.4.0
)
```

Update both dependencies:

```sh
go get go.laravel.com@v0.7.0 github.com/bowerbird-si/laravel-go-csv@v0.3.0
go mod tidy
```

After, your `go.mod` should list:

```go
require (
    github.com/bowerbird-si/laravel-go-csv v0.3.0
    go.laravel.com v0.7.0
)
```

No package API changes are needed.

## [0.2.0] - 2026-12-17

Requires `go.laravel.com` v0.4.0 (was v0.3.0).

### Changed

- **Breaking:** requires `go.laravel.com` v0.4.0 (was v0.3.0).

### Migration from 0.1

Before, your application's `go.mod` listed:

```go
require (
    github.com/bowerbird-si/laravel-go-csv v0.1.0
    go.laravel.com v0.3.0
)
```

Update both dependencies:

```sh
go get go.laravel.com@v0.4.0 github.com/bowerbird-si/laravel-go-csv@v0.2.0
go mod tidy
```

After, your `go.mod` should list:

```go
require (
    github.com/bowerbird-si/laravel-go-csv v0.2.0
    go.laravel.com v0.4.0
)
```

No package API changes are needed.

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
