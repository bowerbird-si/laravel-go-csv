package csv

// Limits bounds resource consumption. Zero disables the corresponding limit.
type Limits struct {
	// MaxFieldBytes bounds the size of one parsed field.
	MaxFieldBytes int
	// MaxRecordBytes bounds the raw size of one parsed record.
	MaxRecordBytes int
	// MaxFieldsPerRecord bounds the number of fields in a record.
	MaxFieldsPerRecord int
	// MaxInputBytes bounds buffered input and materialization.
	MaxInputBytes int64
	// MaxSortRecords bounds the number of records collected for sorting.
	MaxSortRecords int
	// MaxRegexLength bounds the byte length of a query pattern.
	MaxRegexLength int
}

// DefaultLimits returns the default parsing, buffering and query limits.
func DefaultLimits() Limits {
	return Limits{10 << 20, 64 << 20, 100000, 256 << 20, 1000000, 4096}
}

// UnlimitedLimits disables all resource limits.
func UnlimitedLimits() Limits { return Limits{} }

func (l Limits) validate() error {
	if l.MaxFieldBytes < 0 || l.MaxRecordBytes < 0 || l.MaxFieldsPerRecord < 0 ||
		l.MaxInputBytes < 0 || l.MaxSortRecords < 0 || l.MaxRegexLength < 0 {
		return invalid("limits must be nonnegative")
	}
	return nil
}

func exceeds(n, limit int) bool { return limit > 0 && n > limit }
