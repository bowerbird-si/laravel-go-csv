package csv

import (
	"cmp"
	"slices"
	"strconv"
	"strings"
)

// FragmentFinder implements League CSV FragmentFinder for RFC 7111 selectors.
type FragmentFinder struct{}

type span struct{ first, last int }
type fragment struct{ rows, columns span }

func parsePosition(value string) (int, bool) {
	if value == "" || strings.IndexFunc(value, func(r rune) bool { return r < '0' || r > '9' }) >= 0 {
		return 0, false
	}
	n, err := strconv.Atoi(strings.TrimLeft(value, "0"))
	return n - 1, err == nil && n > 0
}

func parseCell(value string) (int, int, bool) {
	row, column, ok := strings.Cut(value, ",")
	if !ok {
		return 0, 0, false
	}
	r, rowOK := parsePosition(row)
	c, colOK := parsePosition(column)
	return r, c, rowOK && colOK
}

const endOfTable = int(^uint(0)>>1) - 1

func parseFragment(kind, selection string) (fragment, bool) {
	start, end, pair := strings.Cut(selection, "-")
	if start == "*" && !pair && kind != "cell" {
		return fragment{span{0, endOfTable}, span{0, endOfTable}}, true
	}
	if kind == "cell" {
		row, col, ok := parseCell(start)
		f := fragment{span{row, row}, span{col, col}}
		if !ok || !pair {
			return f, ok
		}
		if end == "*" {
			f.rows.last, f.columns.last = endOfTable, endOfTable
			return f, true
		}
		er, ec, endOK := parseCell(end)
		f.rows.last, f.columns.last = er, ec
		return f, endOK && er >= row && ec >= col
	}
	first, ok := parsePosition(start)
	if !ok {
		return fragment{}, false
	}
	last := first
	if pair {
		if end == "*" {
			last = endOfTable
		} else if last, ok = parsePosition(end); !ok || last < first {
			return fragment{}, false
		}
	}
	f := fragment{rows: span{first, last}, columns: span{first, last}}
	return f, true
}

func isSinglePass(data TabularData) bool {
	switch d := data.(type) {
	case *Reader:
		return d.stream != nil
	case *ResultSet:
		return d.singlePass
	default:
		return false
	}
}

func snapshot(data TabularData) (*ResultSet, error) {
	header, err := data.Header()
	if err != nil {
		return nil, err
	}
	rows, err := (tableOps{data}).AllRecords()
	if err != nil {
		return nil, err
	}
	return storedResult(rows, header, dataLimits(data)), nil
}

func (FragmentFinder) find(expression string, data TabularData) ([]*ResultSet, bool, error) {
	if data == nil {
		return nil, false, invalid("nil fragment source")
	}
	limits := dataLimits(data)
	empty := func() []*ResultSet { return []*ResultSet{newResultSet(nil, nil, limits)} }
	if limits.MaxInputBytes > 0 && int64(len(expression)) > limits.MaxInputBytes {
		return nil, false, limitError("fragment expression bytes")
	}
	kind, expression, _ := strings.Cut(expression, "=")
	kind = strings.ToLower(kind)
	if kind != "row" && kind != "col" && kind != "cell" {
		return empty(), false, nil
	}
	var selections []fragment
	allValid := true
	remaining := budget(limits)
	for selection := range strings.SplitSeq(expression, ";") {
		f, ok := parseFragment(kind, selection)
		if !ok {
			allValid = false
			continue
		}
		if remaining >= 0 {
			if remaining < 64 {
				return nil, false, limitError("fragment selections")
			}
			remaining -= 64
		}
		selections = append(selections, f)
	}
	if len(selections) == 0 {
		return empty(), false, nil
	}
	if kind == "row" {
		ranges := make([]span, 0, len(selections))
		slices.SortFunc(selections, func(a, b fragment) int { return cmp.Compare(a.rows.first, b.rows.first) })
		for _, f := range selections {
			i := len(ranges) - 1
			if i >= 0 && f.rows.first <= ranges[i].last+1 {
				ranges[i].last = max(ranges[i].last, f.rows.last)
			} else {
				ranges = append(ranges, f.rows)
			}
		}
		result, err := (Statement{}).Where(func(row Record) bool {
			_, ok := slices.BinarySearchFunc(ranges, row.Offset, func(r span, i int) int {
				if i < r.first {
					return 1
				}
				if i > r.last {
					return -1
				}
				return 0
			})
			return ok
		}).Process(data)
		return []*ResultSet{result}, allValid, err
	}
	header, err := data.Header()
	if err != nil {
		return nil, false, err
	}
	width := len(header)
	if isSinglePass(data) && (width == 0 || kind == "cell" && len(selections) > 1) {
		data, err = snapshot(data)
		if err != nil {
			return nil, false, err
		}
	}
	if width == 0 {
		first, err := (tableOps{data}).First()
		if err != nil {
			return nil, false, err
		}
		width = first.width()
	}
	valid := selections[:0]
	for _, f := range selections {
		if f.columns.first >= width {
			allValid = false
			continue
		}
		f.columns.last = min(width-1, f.columns.last)
		valid = append(valid, f)
	}
	if len(valid) == 0 {
		return empty(), false, nil
	}
	if kind == "col" {
		// Record the next unselected index so overlapping ranges visit each column once.
		next := make(map[int]int)
		find := func(i int) int {
			for next[i] != 0 {
				j := next[i]
				if next[j] != 0 {
					next[i] = next[j]
				}
				i = j
			}
			return i
		}
		var columns []ColumnRef
		for _, f := range valid {
			for i := find(f.columns.first); i <= f.columns.last; i = next[i] {
				columns = append(columns, ColIndex(i))
				next[i] = find(i + 1)
			}
		}
		result, err := (Statement{}).Select(columns...).Process(data)
		return []*ResultSet{result}, allValid, err
	}
	var results []*ResultSet
	for _, f := range valid {
		length := f.rows.last - f.rows.first + 1
		if f.rows.last == endOfTable {
			length = -1
		}
		count := f.columns.last - f.columns.first + 1
		if remaining >= 0 {
			if int64(count) > remaining/32 {
				return nil, false, limitError("fragment columns")
			}
			remaining -= int64(count) * 32
		}
		columns := make([]ColumnRef, count)
		for i := range columns {
			columns[i] = ColIndex(f.columns.first + i)
		}
		result, err := (Statement{}).Offset(f.rows.first).Limit(length).Select(columns...).Process(data)
		if err != nil {
			return nil, false, err
		}
		results = append(results, result)
	}
	return results, allValid, nil
}

// FindAll implements League CSV FragmentFinder::findAll.
func (f FragmentFinder) FindAll(expression string, data TabularData) ([]*ResultSet, error) {
	results, _, err := f.find(expression, data)
	return results, err
}

// FindFirst implements League CSV FragmentFinder::findFirst, returning nil when no row matches.
func (f FragmentFinder) FindFirst(expression string, data TabularData) (*ResultSet, error) {
	return f.first(expression, data, false)
}

// FindFirstOrFail implements League CSV FragmentFinder::findFirstOrFail.
func (f FragmentFinder) FindFirstOrFail(expression string, data TabularData) (*ResultSet, error) {
	return f.first(expression, data, true)
}

func (f FragmentFinder) first(expression string, data TabularData, strict bool) (*ResultSet, error) {
	results, valid, err := f.find(expression, data)
	if err != nil {
		return nil, err
	}
	if strict && !valid {
		return nil, ErrFragmentNotFound
	}
	result := results[0]
	if result.singlePass {
		result, err = snapshot(result)
		if err != nil {
			return nil, err
		}
	}
	var found bool
	for row, err := range result.Records() {
		if err != nil {
			return nil, err
		}
		found = row.width() > 0
		break
	}
	if found {
		return result, nil
	}
	if strict {
		return nil, ErrFragmentNotFound
	}
	return nil, nil
}
