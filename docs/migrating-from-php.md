# Migrating from PHP

This page lists each league/csv call and its Go equivalent, for code moving from PHP.

| PHP | Go |
| --- | --- |
| `Reader::setHeaderOffset(null)` | `Reader.ClearHeaderOffset()` |
| `Reader::getInputBOM()` and `Reader::getOutputBOM()` | `Reader.InputBOM()` and `Reader.OutputBOM()` |
| `CharsetConverter::addTo()` and `SwapDelimiter::addTo()` | Wrap the source or destination with `NewReader` or `NewWriter` on the converter |

## Differences from PHP

- Go readers and queries apply finite resource limits by default. Use `WithLimits` to configure the
  bounds or pass `UnlimitedLimits()` for trusted input.
- Laravel CSV streams use strict formula escaping by default. Use `WithoutEscapeFormula()` for raw
  streams. See [CSV security](security.md).
- Compose I/O wrappers to apply charset and delimiter transforms to a Go stream.
- Use `DecodeRecords` with `csv` struct tags for type conversion. Custom fields may implement
  `encoding.TextUnmarshaler`.
- `InferSchema` classifies columns into Go field types such as integer, boolean and date.
- Read rows through `database/sql`, pass scanned values through `TypeFormatter` where needed, and
  construct a `ResultSet` from Go records.
