package csv

import (
	"errors"
	"fmt"
)

var (
	// ErrInvalidArgument corresponds to League CSV InvalidArgument.
	ErrInvalidArgument = errors.New("csv: invalid argument")
	// ErrLimitExceeded indicates that a configured resource limit was exceeded.
	ErrLimitExceeded = errors.New("csv: limit exceeded")
	// ErrUnavailableStream corresponds to League CSV UnavailableStream.
	ErrUnavailableStream = errors.New("csv: unavailable stream")
	// ErrCannotInsertRecord corresponds to League CSV CannotInsertRecord.
	ErrCannotInsertRecord = errors.New("csv: cannot insert record")
	// ErrFragmentNotFound corresponds to League CSV FragmentNotFound.
	ErrFragmentNotFound = errors.New("csv: fragment not found")
	// ErrSyntax corresponds to League CSV SyntaxError.
	ErrSyntax = errors.New("csv: invalid syntax")
)

// CannotInsertRecordError reports a League CSV CannotInsertRecord failure.
type CannotInsertRecordError struct {
	// Validator is the name of the failing validator, if any.
	Validator string
	// Record is the rejected record.
	Record []string
	// Cause is the underlying insertion error, if any.
	Cause error
}

// Error describes the failed League CSV insertion.
func (e *CannotInsertRecordError) Error() string {
	if e.Cause != nil {
		return fmt.Sprintf("%s: %v", ErrCannotInsertRecord, e.Cause)
	}
	return fmt.Sprintf("%s: validator %q failed", ErrCannotInsertRecord, e.Validator)
}

// Unwrap exposes the insertion sentinel and underlying error.
func (e *CannotInsertRecordError) Unwrap() []error {
	if e.Cause == nil {
		return []error{ErrCannotInsertRecord}
	}
	return []error{ErrCannotInsertRecord, e.Cause}
}

func invalid(detail string) error    { return fmt.Errorf("%w: %s", ErrInvalidArgument, detail) }
func limitError(detail string) error { return fmt.Errorf("%w: %s", ErrLimitExceeded, detail) }
