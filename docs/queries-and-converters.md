# Queries and converters

Filter, sort, slice, and project CSV records with `Statement`, extract RFC 7111 fragments, edit in-memory tables with `Buffer`, decode structs, and export to HTML, XML, or JSON.

## Querying with Statement

`Statement` is an immutable query builder matching `League\Csv\Statement`. Each method returns a new `*Statement` so base queries can be reused safely.

```go
stmt := csv.NewStatement().
	AndWhere(csv.ColName("status"), csv.ComparisonEquals, "active").
	AndWhere(csv.ColName("score"), csv.ComparisonGreaterThanOrEqual, "80").
	OrderByDesc(csv.ColName("score")).
	Offset(0).
	Limit(25).
	Select(csv.ColName("name"), csv.ColName("score"))

result, err := stmt.Process(reader)
```

### Column references and predicates

- Identify columns by name with `ColName("score")` or by zero-based index with `ColIndex(2)` (negative indices like `ColIndex(-1)` count from the right).
- Combine column filters with `AndWhere`, `OrWhere`, `WhereNot`, and `XorWhere`, or attach custom predicates with `Where(func(rec csv.Record) bool)`.
- Compare two columns on the same row with `AndWhereColumn`, `OrWhereColumn`, `WhereNotColumn`, and `XorWhereColumn`.
- Filter by source row offset with `AndWhereOffset`, `OrWhereOffset`, `WhereNotOffset`, and `XorWhereOffset`.
- Compose standalone predicates with `CriteriaAll`, `CriteriaAny`, `CriteriaNone`, `CriteriaXany` and `.And()`, `.Or()`, `.Not()`, `.AndNot()`, `.OrNot()`, `.Xor()`, `.XorNot()`.
- Branch conditionally during query construction with `When(cond, onSuccess, onFail)`.

### Comparison operators

`ComparisonFromOperator(op)` and `TryComparisonFromOperator(op)` parse all 16 `league/csv` comparison operators and their aliases case-insensitively:

| Constant | Canonical operator | Aliases |
| --- | --- | --- |
| `ComparisonEquals` | `=` | `EQ`, `IS`, `EQUAL`, `EQUALS` |
| `ComparisonNotEquals` | `!=` | `<>`, `NEQ`, `IS NOT`, `NOT EQUAL` |
| `ComparisonGreaterThan` | `>` | `GT`, `GREATER THAN` |
| `ComparisonGreaterThanOrEqual` | `>=` | `GTE`, `GREATER THAN OR EQUAL` |
| `ComparisonLesserThan` | `<` | `LT`, `LESSER THAN` |
| `ComparisonLesserThanOrEqual` | `<=` | `LTE`, `LESSER THAN OR EQUAL` |
| `ComparisonBetween` | `BETWEEN` | — |
| `ComparisonNotBetween` | `NBETWEEN` | `NOT_BETWEEN`, `NOT BETWEEN` |
| `ComparisonRegexp` | `REGEXP` | — |
| `ComparisonNotRegexp` | `NREGEXP` | `NOT_REGEXP`, `NOT REGEXP` |
| `ComparisonIn` | `IN` | — |
| `ComparisonNotIn` | `NIN` | `NOT_IN`, `NOT IN` |
| `ComparisonContains` | `CONTAINS` | — |
| `ComparisonNotContain` | `NCONTAIN` | `NOT_CONTAIN`, `NOT CONTAIN`, `DOES_NOT_CONTAIN`, `DOES NOT CONTAIN` |
| `ComparisonStartsWith` | `STARTS_WITH` | `STARTS WITH`, `START WITH` |
| `ComparisonEndsWith` | `ENDS_WITH` | `ENDS WITH`, `END WITH` |

`ComparisonRegexp` and `ComparisonNotRegexp` use Go's RE2 engine (linear-time matching) and enforce `Limits.MaxRegexLength`.

### Sorting, pagination, and ResultSet

- `OrderByAsc(col, compare...)` and `OrderByDesc(col, compare...)` perform stable multi-column sorting via `MultiSort`, bounded by `Limits.MaxSortRecords`.
- `Offset(n)` skips `n` rows (`n >= 0`) and `Limit(n)` caps output rows (`n == -1` for unlimited).
- `Select(cols...)` projects and reorders columns; `SelectAllExcept(cols...)` excludes columns.
- `Process` returns a `*ResultSet` supporting `Header()`, `Records()`, `Count()`, `First()`, `Last()`, `Nth(i)`, `Value(col)`, `FetchColumn(col)`, `FetchPairs(k, v)`, `ChunkBy(n)`, `MapHeader(h)`, `Filter`, `Slice`, `Sorted`, `Select`, `SelectAllExcept`, and `Matching*`.

## RFC 7111 fragment selection

`FragmentFinder` (and `Matching`, `MatchingFirst`, `MatchingFirstOrFail` on `Reader` and `ResultSet`) selects rows, columns, and cell ranges using 1-based RFC 7111 expressions:

- `row=2-4;7` selects rows 2 through 4 plus row 7.
- `row=3-*` selects row 3 through the end.
- `col=1-2` selects columns 1 and 2.
- `cell=2,1-3,2` selects the rectangular range from row 2 col 1 to row 3 col 2.

`FindFirstOrFail` returns `ErrFragmentNotFound` when an expression is invalid or matches no rows.

## Struct decoding and schema inference

- `DecodeRecords[T](td, header...)` maps each record into struct `T` using `csv:"column"` struct tags (or case-insensitive field names) and supports strings, integers, unsigned integers, floats, booleans, pointers, and `encoding.TextUnmarshaler`.
- `reader.InferSchema()` (or `csv.Inspector{}.Schema(td)`) inspects values across records to classify columns as `FieldTypeInt`, `FieldTypeFloat`, `FieldTypeBool`, `FieldTypeDate`, `FieldTypeTime`, `FieldTypeDateTime`, `FieldTypeJSON`, or `FieldTypeString`.

## In-memory Buffer

`Buffer` implements mutable tabular operations (`Insert`, `Update`, `Delete`, `Truncate`, `AddFormatter`, `AddValidator`) while exposing the same read and query operations as `Reader` and `ResultSet`.

## Converting to HTML, XML, and JSON

- **`HTMLConverter`:** builds an HTML `<table>` with `Table(class, id)`, `Tr(offsetAttr)`, `Td(columnAttr)`, `Formatter(fn)`, and `Convert(td, header, footer)`. Escapes all cell text and attributes and rejects whitespace in `id` or unsafe attribute names (`on*`, `style`, `src`, `href`, etc.) with `ErrInvalidArgument`.
- **`XMLConverter`:** builds namespace-free XML with `RootElement`, `RecordElement`, `FieldElement` (pass `nil` for the element name to use column headers), `SupportsHeader`, `Convert`, and `ConvertFormatted`. Validates all XML names before writing.
- **`JsonConverter`:** streams JSON in four formats (`JsonFormatStandard`, `JsonFormatNdJson`, `JsonFormatNdJsonHeader`, `JsonFormatNdJsonHeaderLess`) with `PrettyPrint(indent)`, `ForceObject()`, `ChunkSize(n)`, `Formatter(fn)`, `Encode`, `Save`, and `Convert`.
