package csv

import (
	"cmp"
	"iter"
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
	return snapshotWithHeader(data, header, endOfTable)
}

func snapshotWithHeader(data TabularData, header []string, last int) (*ResultSet, error) {
	limits := dataLimits(data)
	remaining := budget(limits)
	var rows []Record
	for row, err := range sourceRecords(data, header) {
		if err != nil {
			return nil, err
		}
		row.Header = nil
		if err := accountRecord(&remaining, row); err != nil {
			return nil, err
		}
		rows = append(rows, row.clone())
		if len(rows)-1 == last {
			break
		}
	}
	return ownedResult(rows, header, limits), nil
}

// sourceRecords reuses the validated header on the internal Reader path.
func sourceRecords(data TabularData, header []string) iter.Seq2[Record, error] {
	if reader, ok := data.(*Reader); ok {
		return reader.records(header, false, false)
	}
	return data.Records()
}

func accountFragmentHeader(remaining *int64, header []string) error {
	if *remaining < 0 {
		return nil
	}
	if int64(len(header)) > *remaining/16 {
		return limitError("fragment header")
	}
	*remaining -= int64(len(header)) * 16
	for _, name := range header {
		if err := accountBytes(remaining, int64(len(name)), "fragment header"); err != nil {
			return err
		}
	}
	return nil
}

func (FragmentFinder) find(expression string, data TabularData, first, strict bool) ([]*ResultSet, error) {
	if data == nil {
		return nil, invalid("nil fragment source")
	}
	limits := dataLimits(data)
	empty := func() ([]*ResultSet, error) {
		if first {
			if strict {
				return nil, ErrFragmentNotFound
			}
			return nil, nil
		}
		return []*ResultSet{newResultSet(nil, nil, limits)}, nil
	}
	if limits.MaxInputBytes > 0 && int64(len(expression)) > limits.MaxInputBytes {
		return nil, limitError("fragment expression bytes")
	}
	kind, expression, _ := strings.Cut(expression, "=")
	kind = strings.ToLower(kind)
	if kind != "row" && kind != "col" && kind != "cell" {
		return empty()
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
		if err := accountBytes(&remaining, 64, "fragment selections"); err != nil {
			return nil, err
		}
		selections = append(selections, f)
	}
	if len(selections) == 0 || strict && !allValid {
		return empty()
	}
	header, err := data.Header()
	if err != nil {
		return nil, err
	}
	if err := accountFragmentHeader(&remaining, header); err != nil {
		return nil, err
	}
	if err := validateHeader(header); err != nil {
		return nil, err
	}
	var results []*ResultSet
	add := func(result *ResultSet) (bool, error) {
		if first {
			if result.singlePass {
				var err error
				result, err = snapshot(result)
				if err != nil {
					return false, err
				}
			}
			row, err := result.First()
			if err != nil || row.width() == 0 {
				return false, err
			}
		}
		results = append(results, result)
		return first, nil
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
		if err := accountBytes(&remaining, 128, "fragment result"); err != nil {
			return nil, err
		}
		if err := accountFragmentHeader(&remaining, header); err != nil {
			return nil, err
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
		}).process(data, header)
		if err != nil {
			return nil, err
		}
		if _, err := add(result); err != nil {
			return nil, err
		}
	} else {
		width := len(header)
		if isSinglePass(data) && width == 0 {
			var peeked *ResultSet
			peeked, width, err = peekSinglePassWidth(data, header)
			if err != nil {
				return nil, err
			}
			data = peeked
		}
		if width == 0 && !isSinglePass(data) {
			for row, err := range sourceRecords(data, header) {
				if err != nil {
					return nil, err
				}
				width = row.width()
				break
			}
		}
		valid := selections[:0]
		for _, f := range selections {
			if f.columns.first >= width {
				if strict {
					return empty()
				}
				continue
			}
			f.columns.last = min(width-1, f.columns.last)
			valid = append(valid, f)
		}
		if kind == "cell" && len(valid) > 1 && isSinglePass(data) {
			last := endOfTable
			if first {
				last = valid[0].rows.last
				needsReplay := slices.ContainsFunc(valid[1:], func(f fragment) bool {
					return f.rows.first < valid[0].rows.first
				})
				if !needsReplay {
					valid = valid[:1]
				}
			}
			if len(valid) > 1 {
				data, err = snapshotWithHeader(data, header, last)
				if err != nil {
					return nil, err
				}
			}
		}
		if kind == "col" && len(valid) > 0 {
			result, err := columnFragment(data, header, valid, &remaining)
			if err != nil {
				return nil, err
			}
			if _, err := add(result); err != nil {
				return nil, err
			}
		} else {
			knownEOF := false
			knownCount := 0
			for _, f := range valid {
				if first && !isSinglePass(data) {
					if knownEOF && f.rows.first >= knownCount {
						continue
					}
					found, count, err := fragmentRowExists(data, header, f.rows.first)
					if err != nil {
						return nil, err
					}
					if !found {
						knownEOF, knownCount = true, count
						continue
					}
				}
				result, err := cellFragment(data, header, f, &remaining)
				if err != nil {
					return nil, err
				}
				if first && !result.singlePass {
					return []*ResultSet{result}, nil
				}
				stop, err := add(result)
				if err != nil {
					return nil, err
				}
				if stop {
					break
				}
			}
		}
	}
	if len(results) == 0 {
		return empty()
	}
	return results, nil
}

func peekSinglePassWidth(data TabularData, header []string) (*ResultSet, int, error) {
	next, stop := iter.Pull2(sourceRecords(data, header))
	firstRow, err, ok := next()
	if !ok {
		stop()
		empty := newResultSet(header, func(func(Record, error) bool) {}, dataLimits(data))
		empty.singlePass = true
		return empty, 0, nil
	}
	if err != nil {
		stop()
		return nil, 0, err
	}
	width := firstRow.width()
	consumed := false
	rs := newResultSet(header, func(yield func(Record, error) bool) {
		if consumed {
			yield(Record{}, ErrUnavailableStream)
			return
		}
		consumed = true
		defer stop()
		if !yield(firstRow, nil) {
			return
		}
		for {
			row, rowErr, more := next()
			if !more {
				return
			}
			if !yield(row, rowErr) || rowErr != nil {
				return
			}
		}
	}, dataLimits(data))
	rs.singlePass = true
	return rs, width, nil
}

func fragmentRowExists(data TabularData, header []string, index int) (bool, int, error) {
	count := 0
	for _, err := range sourceRecords(data, header) {
		if err != nil {
			return false, count, err
		}
		if count == index {
			return true, count + 1, nil
		}
		count++
	}
	return false, count, nil
}

func columnFragment(data TabularData, header []string, selections []fragment, remaining *int64) (*ResultSet, error) {
	if err := accountBytes(remaining, 128, "fragment result"); err != nil {
		return nil, err
	}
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
	for _, f := range selections {
		for i := find(f.columns.first); i <= f.columns.last; i = next[i] {
			if err := accountBytes(remaining, 96, "fragment columns"); err != nil {
				return nil, err
			}
			if len(header) > 0 {
				if err := accountBytes(remaining, int64(len(header[i])), "fragment header"); err != nil {
					return nil, err
				}
			}
			columns = append(columns, ColIndex(i))
			next[i] = find(i + 1)
		}
	}
	return (Statement{}).Select(columns...).process(data, header)
}

func cellFragment(data TabularData, header []string, f fragment, remaining *int64) (*ResultSet, error) {
	if err := accountBytes(remaining, 128, "fragment result"); err != nil {
		return nil, err
	}
	var names []string
	if len(header) > 0 {
		names = header[f.columns.first : f.columns.last+1]
		if err := accountFragmentHeader(remaining, names); err != nil {
			return nil, err
		}
	}
	result := newResultSet(names, func(yield func(Record, error) bool) {
		i := 0
		for row, err := range sourceRecords(data, header) {
			if err != nil {
				yield(Record{}, err)
				return
			}
			index := i
			i++
			if index < f.rows.first {
				continue
			}
			count := f.columns.last - f.columns.first + 1
			part := Record{Offset: row.Offset, Fields: make([]string, count)}
			if len(header) == 0 {
				part.columnIndices = make([]int, count)
			}
			for j := range count {
				col := f.columns.first + j
				if part.columnIndices != nil {
					part.columnIndices[j] = row.columnIndex(col)
				}
				var present bool
				part.Fields[j], present = row.FieldAt(col)
				if !present {
					if part.missing == nil {
						part.missing = make([]bool, count)
					}
					part.missing[j] = true
				}
			}
			if !yield(part, nil) || index == f.rows.last {
				return
			}
		}
	}, dataLimits(data))
	result.singlePass = isSinglePass(data)
	return result, nil
}

// FindAll implements League CSV FragmentFinder::findAll.
func (f FragmentFinder) FindAll(expression string, data TabularData) ([]*ResultSet, error) {
	return f.find(expression, data, false, false)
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
	results, err := f.find(expression, data, true, strict)
	if err != nil || len(results) == 0 {
		return nil, err
	}
	return results[0], nil
}
