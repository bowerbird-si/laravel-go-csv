# Changelog

All notable changes to this package. The format follows
[Keep a Changelog](https://keepachangelog.com/en/1.1.0/), and versions follow the package standards'
versioning rules: while the version is `0.x`, a minor release may break, a patch never does.

## [Unreleased]

### Added

- Ported `league/csv` 9.31.1 with streaming CSV readers and writers, header mapping, statements,
  record buffers, RFC 7111 fragments, BOM and charset handling, and HTML, XML, and JSON converters.
  See [Migrating from PHP](docs/migrating-from-php.md) for API mappings and compatibility details.
- Added Laravel CSV downloads and multipart upload readers, plus a writer-level formula guard that
  runs after user formatters. Laravel downloads default to doubled quotes and protect leading BOMs
  and formula triggers following whitespace or zero-width characters.
- Added converter `When` methods and configurable boolean and null output in `NewTypeFormatter`.
- Added fuzz coverage for delimiter replacement across chunk boundaries and strict spreadsheet exports.

### Fixed

- Bounded fragment, JSON, and record materialization. Short rows omit trailing missing cells,
  and buffers track byte usage across mutations.
- Matched PHP header overrides on streaming readers and PHP ordering for missing cells.
- Rejected active HTML attributes in table rows and cells.
