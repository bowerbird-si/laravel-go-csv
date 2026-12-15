package csv

import (
	"cmp"
	"fmt"
	"reflect"
	"regexp"
	"slices"
	"strconv"
	"strings"
)

// ColumnRef refers to a League CSV column by name or by index.
type ColumnRef struct {
	name  string
	index int
	named bool
}

// ColName references a League CSV column name.
func ColName(name string) ColumnRef { return ColumnRef{name: name, named: true} }

// ColIndex references a League CSV column index. A negative index counts from the end.
func ColIndex(index int) ColumnRef { return ColumnRef{index: index} }

func (c ColumnRef) at(header []string, width int) int {
	if c.named {
		return slices.Index(header, c.name)
	}
	if c.index < 0 {
		return c.index + width
	}
	return c.index
}

func (c ColumnRef) validate(header []string) error {
	index := c.at(header, len(header))
	if c.named && index < 0 || len(header) > 0 && (index < 0 || index >= len(header)) {
		return invalid("unknown column")
	}
	return nil
}

func (c ColumnRef) field(row Record) (string, bool) {
	i := c.at(row.Header, row.width())
	if i < 0 {
		return "", false
	}
	return row.FieldAt(i)
}

func (c ColumnRef) value(row Record) any {
	if v, ok := c.field(row); ok {
		return v
	}
	return nil
}

// Comparison is a League CSV Query Constraint Comparison operator.
type Comparison string

const (
	// ComparisonEquals implements League CSV Comparison::Equals.
	ComparisonEquals Comparison = "="
	// ComparisonNotEquals implements League CSV Comparison::NotEquals.
	ComparisonNotEquals Comparison = "!="
	// ComparisonGreaterThan implements League CSV Comparison::GreaterThan.
	ComparisonGreaterThan Comparison = ">"
	// ComparisonGreaterThanOrEqual implements League CSV Comparison::GreaterThanOrEqual.
	ComparisonGreaterThanOrEqual Comparison = ">="
	// ComparisonLesserThan implements League CSV Comparison::LesserThan.
	ComparisonLesserThan Comparison = "<"
	// ComparisonLesserThanOrEqual implements League CSV Comparison::LesserThanOrEqual.
	ComparisonLesserThanOrEqual Comparison = "<="
	// ComparisonBetween implements League CSV Comparison::Between.
	ComparisonBetween Comparison = "BETWEEN"
	// ComparisonNotBetween implements League CSV Comparison::NotBetween.
	ComparisonNotBetween Comparison = "NBETWEEN"
	// ComparisonRegexp implements League CSV Comparison::Regexp using Go's RE2 syntax.
	ComparisonRegexp Comparison = "REGEXP"
	// ComparisonNotRegexp implements League CSV Comparison::NotRegexp using Go's RE2 syntax.
	ComparisonNotRegexp Comparison = "NREGEXP"
	// ComparisonIn implements League CSV Comparison::In.
	ComparisonIn Comparison = "IN"
	// ComparisonNotIn implements League CSV Comparison::NotIn.
	ComparisonNotIn Comparison = "NIN"
	// ComparisonContains implements League CSV Comparison::Contains.
	ComparisonContains Comparison = "CONTAINS"
	// ComparisonNotContain implements League CSV Comparison::NotContain.
	ComparisonNotContain Comparison = "NCONTAIN"
	// ComparisonStartsWith implements League CSV Comparison::StartsWith.
	ComparisonStartsWith Comparison = "STARTS_WITH"
	// ComparisonEndsWith implements League CSV Comparison::EndsWith.
	ComparisonEndsWith Comparison = "ENDS_WITH"
)

// TryComparisonFromOperator implements League CSV Comparison::tryFromOperator.
func TryComparisonFromOperator(operator string) (Comparison, bool) {
	switch op := Comparison(strings.ToUpper(strings.TrimSpace(operator))); op {
	case "<>", "NEQ", "IS NOT", "NOT EQUAL":
		return ComparisonNotEquals, true
	case "EQ", "IS", "EQUAL", "EQUALS":
		return ComparisonEquals, true
	case "GT", "GREATER THAN":
		return ComparisonGreaterThan, true
	case "GTE", "GREATER THAN OR EQUAL":
		return ComparisonGreaterThanOrEqual, true
	case "LT", "LESSER THAN":
		return ComparisonLesserThan, true
	case "LTE", "LESSER THAN OR EQUAL":
		return ComparisonLesserThanOrEqual, true
	case "NOT_REGEXP", "NOT REGEXP":
		return ComparisonNotRegexp, true
	case "NOT_CONTAIN", "NOT CONTAIN", "DOES_NOT_CONTAIN", "DOES NOT CONTAIN":
		return ComparisonNotContain, true
	case "NOT_IN", "NOT IN":
		return ComparisonNotIn, true
	case "NOT_BETWEEN", "NOT BETWEEN":
		return ComparisonNotBetween, true
	case "STARTS WITH", "START WITH":
		return ComparisonStartsWith, true
	case "ENDS WITH", "END WITH":
		return ComparisonEndsWith, true
	case ComparisonEquals, ComparisonNotEquals, ComparisonGreaterThan, ComparisonGreaterThanOrEqual,
		ComparisonLesserThan, ComparisonLesserThanOrEqual, ComparisonBetween, ComparisonNotBetween,
		ComparisonRegexp, ComparisonNotRegexp, ComparisonIn, ComparisonNotIn, ComparisonContains,
		ComparisonNotContain, ComparisonStartsWith, ComparisonEndsWith:
		return op, true
	}
	return "", false
}

// ComparisonFromOperator implements League CSV Comparison::fromOperator.
func ComparisonFromOperator(operator string) (Comparison, error) {
	if op, ok := TryComparisonFromOperator(operator); ok {
		return op, nil
	}
	return "", invalid("unknown comparison operator " + operator)
}

// Compare implements League CSV Comparison::compare.
func (op Comparison) Compare(subject, reference any) (bool, error) {
	test, err := comparisonTest(op, reference, DefaultLimits())
	if err != nil {
		return false, err
	}
	return test(subject), nil
}

func comparisonTest(op Comparison, reference any, limits Limits) (func(any) bool, error) {
	switch op {
	case ComparisonRegexp, ComparisonNotRegexp:
		pattern, ok := reference.(string)
		if !ok || pattern == "" {
			return nil, invalid("a nonempty regex pattern is required")
		}
		if exceeds(len(pattern), limits.MaxRegexLength) {
			return nil, limitError("regex bytes")
		}
		if strings.HasPrefix(pattern, "/") {
			end := strings.LastIndexByte(pattern, '/')
			if end > 0 && strings.Trim(pattern[end+1:], "imsU") == "" {
				flags := pattern[end+1:]
				pattern = pattern[1:end]
				if flags != "" {
					pattern = "(?" + flags + ")" + pattern
				}
			}
		}
		re, err := regexp.Compile(pattern)
		if err != nil {
			return nil, fmt.Errorf("%w: %w", ErrInvalidArgument, err)
		}
		return func(subject any) bool {
			s, ok := subject.(string)
			return ok && (re.MatchString(s) == (op == ComparisonRegexp))
		}, nil
	case ComparisonContains, ComparisonNotContain, ComparisonStartsWith, ComparisonEndsWith:
		ref, ok := reference.(string)
		if !ok || ref == "" {
			return nil, invalid("a nonempty string reference is required")
		}
		return func(subject any) bool {
			s, ok := subject.(string)
			if !ok {
				return false
			}
			switch op {
			case ComparisonStartsWith:
				return strings.HasPrefix(s, ref)
			case ComparisonEndsWith:
				return strings.HasSuffix(s, ref)
			default:
				return strings.Contains(s, ref) == (op == ComparisonContains)
			}
		}, nil
	case ComparisonIn, ComparisonNotIn, ComparisonBetween, ComparisonNotBetween:
		list := reflect.ValueOf(reference)
		if list.Kind() != reflect.Slice && list.Kind() != reflect.Array {
			return nil, invalid("a list reference is required")
		}
		values := make([]any, list.Len())
		for i := range values {
			values[i] = list.Index(i).Interface()
		}
		if op == ComparisonBetween || op == ComparisonNotBetween {
			if len(values) != 2 {
				return nil, invalid("a two-value interval is required")
			}
			return func(subject any) bool {
				in := compareValues(subject, values[0]) >= 0 && compareValues(subject, values[1]) <= 0
				return in == (op == ComparisonBetween)
			}, nil
		}
		return func(subject any) bool {
			in := slices.ContainsFunc(values, func(value any) bool { return reflect.DeepEqual(subject, value) })
			return in == (op == ComparisonIn)
		}, nil
	case ComparisonEquals, ComparisonNotEquals:
		return func(subject any) bool { return reflect.DeepEqual(subject, reference) == (op == ComparisonEquals) }, nil
	case ComparisonGreaterThan, ComparisonGreaterThanOrEqual, ComparisonLesserThan, ComparisonLesserThanOrEqual:
		return func(subject any) bool {
			order := compareValues(subject, reference)
			switch op {
			case ComparisonGreaterThan:
				return order > 0
			case ComparisonGreaterThanOrEqual:
				return order >= 0
			case ComparisonLesserThan:
				return order < 0
			default:
				return order <= 0
			}
		}, nil
	}
	return nil, invalid("unknown comparison operator")
}

func compareValues(a, b any) int {
	if a == nil {
		return compareNull(b)
	}
	if b == nil {
		return -compareNull(a)
	}
	if x, ok := a.(int); ok {
		if y, ok := b.(int); ok {
			return cmp.Compare(x, y)
		}
	}
	x, y := scalarString(a), scalarString(b)
	if numericPattern.MatchString(x) && numericPattern.MatchString(y) {
		x, y = strings.TrimSpace(x), strings.TrimSpace(y)
		xi, xerr := strconv.ParseInt(x, 10, 64)
		yi, yerr := strconv.ParseInt(y, 10, 64)
		if xerr == nil && yerr == nil {
			return cmp.Compare(xi, yi)
		}
		xf, _ := strconv.ParseFloat(x, 64)
		yf, _ := strconv.ParseFloat(y, 64)
		return cmp.Compare(xf, yf)
	}
	return strings.Compare(x, y)
}

// PHP compares null to strings as an empty string, and to numeric values
// as false against the operand's boolean value (including negative numbers).
func compareNull(other any) int {
	if other == nil {
		return 0
	}
	switch value := reflect.ValueOf(other); value.Kind() {
	case reflect.String:
		return strings.Compare("", value.String())
	case reflect.Bool:
		if !value.Bool() {
			return 0
		}
	case reflect.Int, reflect.Int8, reflect.Int16, reflect.Int32, reflect.Int64:
		if value.Int() == 0 {
			return 0
		}
	case reflect.Uint, reflect.Uint8, reflect.Uint16, reflect.Uint32, reflect.Uint64, reflect.Uintptr:
		if value.Uint() == 0 {
			return 0
		}
	case reflect.Float32, reflect.Float64:
		if value.Float() == 0 {
			return 0
		}
	}
	return -1
}

func scalarString(v any) string {
	switch v := v.(type) {
	case nil:
		return ""
	case string:
		return v
	case int:
		return strconv.Itoa(v)
	default:
		return fmt.Sprint(v)
	}
}

// Predicate is a League CSV Query Predicate over a record and its offset.
type Predicate = func(Record) bool

// Criteria implements League CSV Query Constraint Criteria.
type Criteria func(Record) bool

// CriteriaAll implements League CSV Criteria::all.
func CriteriaAll(predicates ...Predicate) Criteria {
	predicates = slices.Clone(predicates)
	return func(row Record) bool {
		for _, fn := range predicates {
			if !fn(row) {
				return false
			}
		}
		return true
	}
}

// CriteriaAny implements League CSV Criteria::any.
func CriteriaAny(predicates ...Predicate) Criteria {
	predicates = slices.Clone(predicates)
	return func(row Record) bool {
		for _, fn := range predicates {
			if fn(row) {
				return true
			}
		}
		return false
	}
}

// CriteriaNone implements League CSV Criteria::none.
func CriteriaNone(predicates ...Predicate) Criteria {
	any := CriteriaAny(predicates...)
	return func(row Record) bool { return !any(row) }
}

// CriteriaXany implements League CSV Criteria::xany.
func CriteriaXany(predicates ...Predicate) Criteria {
	predicates = slices.Clone(predicates)
	return func(row Record) bool {
		var result bool
		for _, fn := range predicates {
			result = result != fn(row)
		}
		return result
	}
}

// And implements League CSV Criteria::and.
func (c Criteria) And(fn ...Predicate) Criteria {
	return CriteriaAll(append([]Predicate{Predicate(c)}, fn...)...)
}

// Or implements League CSV Criteria::or.
func (c Criteria) Or(fn ...Predicate) Criteria {
	return CriteriaAny(append([]Predicate{Predicate(c)}, fn...)...)
}

// Not implements League CSV Criteria::not.
func (c Criteria) Not(fn ...Predicate) Criteria {
	return CriteriaNone(append([]Predicate{Predicate(c)}, fn...)...)
}

// Xor implements League CSV Criteria::xor.
func (c Criteria) Xor(fn ...Predicate) Criteria {
	return CriteriaXany(append([]Predicate{Predicate(c)}, fn...)...)
}

// AndNot implements League CSV Criteria::andNot.
func (c Criteria) AndNot(fn ...Predicate) Criteria { return c.And(Predicate(CriteriaNone(fn...))) }

// OrNot implements League CSV Criteria::orNot.
func (c Criteria) OrNot(fn ...Predicate) Criteria { return c.Or(Predicate(CriteriaNone(fn...))) }

// XorNot implements League CSV Criteria::xorNot.
func (c Criteria) XorNot(fn ...Predicate) Criteria { return c.Xor(Predicate(CriteriaNone(fn...))) }

// Sort is a League CSV Query Sort comparator.
type Sort func(Record, Record) int

// MultiSort implements League CSV MultiSort::sort with stable ordering and configured limits.
func MultiSort(data TabularData, order ...Sort) (*ResultSet, error) {
	s := Statement{}
	for _, sorter := range order {
		s = s.OrderBy(sorter)
	}
	return s.Process(data)
}
