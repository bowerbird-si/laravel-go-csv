package csv

import (
	"iter"
	"slices"
)

type test func(Record) (bool, error)
type condition func([]string, Limits) (test, error)
type ordering func([]string) (Sort, error)
type conjunction uint8

const (
	and conjunction = iota
	or
	not
	xor
)

// Statement is an immutable League CSV Statement query builder. The zero value selects all records.
type Statement struct {
	conditions    []condition
	order         []ordering
	offset, limit int
	limited       bool
	columns       []ColumnRef
	exclude       bool
}

// NewStatement implements League CSV Statement::create.
func NewStatement() Statement { return Statement{} }

// Where implements League CSV Statement::where for a record predicate.
func (s Statement) Where(predicate Predicate) Statement {
	return s.join(and, func(_ []string, _ Limits) (test, error) {
		if predicate == nil {
			return nil, invalid("nil predicate")
		}
		return func(row Record) (bool, error) { return predicate(row), nil }, nil
	})
}

func (s Statement) join(mode conjunction, next condition) Statement {
	if mode == and {
		s.conditions = append(slices.Clone(s.conditions), next)
		return s
	}
	previous := s.conditions
	s.conditions = []condition{func(header []string, limits Limits) (test, error) {
		left, err := compileConditions(previous, header, limits)
		if err != nil {
			return nil, err
		}
		right, err := next(header, limits)
		if err != nil {
			return nil, err
		}
		return func(row Record) (bool, error) {
			x, err := left(row)
			if err != nil {
				return false, err
			}
			if len(previous) == 0 {
				x = false
			}
			if x && (mode == or || mode == not) {
				return mode == or, nil
			}
			y, err := right(row)
			if mode == not {
				return !y, err
			}
			return x != y, err
		}, nil
	}}
	return s
}

func compileConditions(conditions []condition, header []string, limits Limits) (test, error) {
	tests := make([]test, 0, len(conditions))
	for _, cond := range conditions {
		fn, err := cond(header, limits)
		if err != nil {
			return nil, err
		}
		tests = append(tests, fn)
	}
	return func(row Record) (bool, error) {
		for _, fn := range tests {
			ok, err := fn(row)
			if !ok || err != nil {
				return false, err
			}
		}
		return true, nil
	}, nil
}

func compareCondition(column *ColumnRef, operator any, reference any, target any) condition {
	if cols, ok := target.([]ColumnRef); ok {
		target = slices.Clone(cols)
	}
	return func(header []string, limits Limits) (test, error) {
		if column != nil {
			if err := column.validate(header); err != nil {
				return nil, err
			}
		}
		subject := func(row Record) any {
			if column == nil {
				return row.Offset
			}
			return column.value(row)
		}
		var targetValue func(Record) any
		switch target := target.(type) {
		case nil:
			targetValue = func(Record) any { return reference }
		case ColumnRef:
			if err := target.validate(header); err != nil {
				return nil, err
			}
			targetValue = target.value
		case []ColumnRef:
			for _, col := range target {
				if err := col.validate(header); err != nil {
					return nil, err
				}
			}
			targetValue = func(row Record) any {
				values := make([]any, len(target))
				for i, col := range target {
					values[i] = col.value(row)
				}
				return values
			}
		default:
			return nil, invalid("invalid comparison column reference")
		}
		var op Comparison
		switch operator := operator.(type) {
		case string:
			var err error
			op, err = ComparisonFromOperator(operator)
			if err != nil {
				return nil, err
			}
		case Comparison:
			op = operator
		case func(any, any) bool:
			return func(row Record) (bool, error) {
				return operator(subject(row), targetValue(row)), nil
			}, nil
		default:
			return nil, invalid("unsupported comparison operator")
		}
		if target != nil {
			return func(row Record) (bool, error) {
				fn, err := comparisonTest(op, targetValue(row), limits)
				if err != nil {
					return false, err
				}
				return fn(subject(row)), nil
			}, nil
		}
		fn, err := comparisonTest(op, reference, limits)
		if err != nil {
			return nil, err
		}
		return func(row Record) (bool, error) { return fn(subject(row)), nil }, nil
	}
}

// AndWhere implements League CSV Statement::andWhere.
func (s Statement) AndWhere(column ColumnRef, op, value any) Statement {
	return s.join(and, compareCondition(&column, op, value, nil))
}

// OrWhere implements League CSV Statement::orWhere.
func (s Statement) OrWhere(column ColumnRef, op, value any) Statement {
	return s.join(or, compareCondition(&column, op, value, nil))
}

// WhereNot implements League CSV Statement::whereNot.
func (s Statement) WhereNot(column ColumnRef, op, value any) Statement {
	return s.join(not, compareCondition(&column, op, value, nil))
}

// XorWhere implements League CSV Statement::xorWhere.
func (s Statement) XorWhere(column ColumnRef, op, value any) Statement {
	return s.join(xor, compareCondition(&column, op, value, nil))
}

// AndWhereColumn implements League CSV Statement::andWhereColumn.
func (s Statement) AndWhereColumn(first ColumnRef, op any, second any) Statement {
	return s.join(and, compareCondition(&first, op, nil, second))
}

// OrWhereColumn implements League CSV Statement::orWhereColumn.
func (s Statement) OrWhereColumn(first ColumnRef, op any, second any) Statement {
	return s.join(or, compareCondition(&first, op, nil, second))
}

// WhereNotColumn implements League CSV Statement::whereNotColumn.
func (s Statement) WhereNotColumn(first ColumnRef, op any, second any) Statement {
	return s.join(not, compareCondition(&first, op, nil, second))
}

// XorWhereColumn implements League CSV Statement::xorWhereColumn.
func (s Statement) XorWhereColumn(first ColumnRef, op any, second any) Statement {
	return s.join(xor, compareCondition(&first, op, nil, second))
}

// AndWhereOffset implements League CSV Statement::andWhereOffset.
func (s Statement) AndWhereOffset(op, value any) Statement {
	return s.join(and, compareCondition(nil, op, value, nil))
}

// OrWhereOffset implements League CSV Statement::orWhereOffset.
func (s Statement) OrWhereOffset(op, value any) Statement {
	return s.join(or, compareCondition(nil, op, value, nil))
}

// WhereNotOffset implements League CSV Statement::whereNotOffset.
func (s Statement) WhereNotOffset(op, value any) Statement {
	return s.join(not, compareCondition(nil, op, value, nil))
}

// XorWhereOffset implements League CSV Statement::xorWhereOffset.
func (s Statement) XorWhereOffset(op, value any) Statement {
	return s.join(xor, compareCondition(nil, op, value, nil))
}

// OrderBy implements League CSV Statement::orderBy.
func (s Statement) OrderBy(sort Sort) Statement {
	s.order = append(slices.Clone(s.order), func([]string) (Sort, error) {
		if sort == nil {
			return nil, invalid("nil ordering")
		}
		return sort, nil
	})
	return s
}

func (s Statement) orderByColumn(col ColumnRef, descending bool, compare []func(string, string) int) Statement {
	s.order = append(slices.Clone(s.order), func(header []string) (Sort, error) {
		if err := col.validate(header); err != nil {
			return nil, err
		}
		return func(a, b Record) int {
			if descending {
				a, b = b, a
			}
			if len(compare) > 0 && compare[0] != nil {
				x, _ := col.field(a)
				y, _ := col.field(b)
				return compare[0](x, y)
			}
			return compareValues(col.value(a), col.value(b))
		}, nil
	})
	return s
}

// OrderByAsc implements League CSV Statement::orderByAsc.
func (s Statement) OrderByAsc(col ColumnRef, compare ...func(string, string) int) Statement {
	return s.orderByColumn(col, false, slices.Clone(compare))
}

// OrderByDesc implements League CSV Statement::orderByDesc.
func (s Statement) OrderByDesc(col ColumnRef, compare ...func(string, string) int) Statement {
	return s.orderByColumn(col, true, slices.Clone(compare))
}

// Offset implements League CSV Statement::offset.
func (s Statement) Offset(offset int) Statement { s.offset = offset; return s }

// Limit implements League CSV Statement::limit. Use -1 to remove the row limit.
func (s Statement) Limit(limit int) Statement { s.limit, s.limited = limit, limit != -1; return s }

// Select implements League CSV Statement::select.
func (s Statement) Select(columns ...ColumnRef) Statement {
	s.columns, s.exclude = slices.Clone(columns), false
	return s
}

// SelectAllExcept implements League CSV Statement::selectAllExcept.
func (s Statement) SelectAllExcept(columns ...ColumnRef) Statement {
	s.columns, s.exclude = slices.Clone(columns), true
	return s
}

// When implements League CSV Statement::when.
func (s Statement) When(condition bool, success func(Statement) Statement, failure ...func(Statement) Statement) Statement {
	return when(s, condition, success, failure)
}

func when[T any](value T, condition bool, success func(T) T, failure []func(T) T) T {
	if condition {
		return success(value)
	}
	if len(failure) > 0 && failure[0] != nil {
		return failure[0](value)
	}
	return value
}

func (s Statement) projection(header []string) ([]string, func(Record) Record, error) {
	if len(s.columns) == 0 {
		return header, func(row Record) Record { return row }, nil
	}
	for _, col := range s.columns {
		if err := col.validate(header); err != nil {
			return nil, nil, err
		}
	}
	positions := func(width int) []int {
		var indices []int
		seen := make(map[int]bool, len(s.columns))
		for _, col := range s.columns {
			i := col.at(header, width)
			if !seen[i] {
				indices = append(indices, i)
				seen[i] = true
			}
		}
		if s.exclude {
			indices = indices[:0]
			for i := range width {
				if !seen[i] {
					indices = append(indices, i)
				}
			}
		}
		return indices
	}
	var indices []int
	var names []string
	if len(header) > 0 {
		indices = positions(len(header))
		for _, i := range indices {
			names = append(names, header[i])
		}
	}
	return names, func(row Record) Record {
		chosen := indices
		if len(header) == 0 {
			chosen = positions(row.width())
		}
		projected := Record{Offset: row.Offset, Header: names, Fields: make([]string, len(chosen))}
		if len(header) == 0 {
			projected.columnIndices = make([]int, len(chosen))
		}
		for slot, index := range chosen {
			if projected.columnIndices != nil {
				projected.columnIndices[slot] = row.columnIndex(index)
			}
			if index >= 0 {
				if value, ok := row.FieldAt(index); ok {
					projected.Fields[slot] = value
					continue
				}
			}
			if projected.missing == nil {
				projected.missing = make([]bool, len(chosen))
			}
			projected.missing[slot] = true
		}
		return projected
	}, nil
}

// Process implements League CSV Statement::process.
func (s Statement) Process(data TabularData, header ...string) (*ResultSet, error) {
	if data == nil {
		return nil, invalid("nil statement source")
	}
	if s.offset < 0 {
		return nil, invalid("statement offset must be nonnegative")
	}
	if s.limited && s.limit < 0 {
		return nil, invalid("statement limit must be at least -1")
	}
	if len(header) == 0 {
		var err error
		header, err = data.Header()
		if err != nil {
			return nil, err
		}
	}
	header = slices.Clone(header)
	if err := validateHeader(header); err != nil {
		return nil, err
	}
	return s.process(data, header)
}

// process uses a prepared, immutable source header.
func (s Statement) process(data TabularData, header []string) (*ResultSet, error) {
	limits := dataLimits(data)
	predicate, err := compileConditions(s.conditions, header, limits)
	if err != nil {
		return nil, err
	}
	order := make([]Sort, 0, len(s.order))
	for _, by := range s.order {
		sort, err := by(header)
		if err != nil {
			return nil, err
		}
		order = append(order, sort)
	}
	names, project, err := s.projection(header)
	if err != nil {
		return nil, err
	}
	source := iter.Seq2[Record, error](func(yield func(Record, error) bool) {
		for row, err := range data.Records(header...) {
			if err != nil {
				yield(Record{}, err)
				return
			}
			matches, err := predicate(row)
			if err != nil {
				yield(Record{}, err)
				return
			}
			if matches && !yield(row, nil) {
				return
			}
		}
	})
	if len(order) > 0 && (!s.limited || s.limit > 0) {
		var sorted []Record
		remaining := budget(limits)
		for row, err := range source {
			if err != nil {
				return nil, err
			}
			if max := limits.MaxSortRecords; max > 0 && len(sorted) >= max {
				return nil, limitError("sort records")
			}
			if err := accountRecord(&remaining, row); err != nil {
				return nil, err
			}
			sorted = append(sorted, row.clone())
		}
		slices.SortStableFunc(sorted, func(a, b Record) int {
			for _, sort := range order {
				if n := sort(a, b); n != 0 {
					return n
				}
			}
			return 0
		})
		source = ownedResult(sorted, header, limits).source
	}
	result := newResultSet(names, func(yield func(Record, error) bool) {
		skip, left := s.offset, s.limit
		if s.limited && left == 0 {
			return
		}
		for row, err := range source {
			if err != nil {
				yield(Record{}, err)
				return
			}
			if skip > 0 {
				skip--
				continue
			}
			if !yield(project(row), nil) {
				return
			}
			if s.limited {
				left--
				if left == 0 {
					return
				}
			}
		}
	}, limits)
	result.singlePass = len(order) == 0 && isSinglePass(data)
	return result, nil
}
