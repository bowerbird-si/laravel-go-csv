package csv

import "io"

// SwapDelimiter is the League CSV SwapDelimiter stream filter.
type SwapDelimiter struct {
	multi, single string
}

// NewSwapDelimiter creates a League CSV SwapDelimiter for an external delimiter and a CSV byte.
func NewSwapDelimiter(multi, single string) (SwapDelimiter, error) {
	if multi == "" || len(single) != 1 {
		return SwapDelimiter{}, invalid("delimiters must be nonempty and the CSV delimiter must be one byte")
	}
	return SwapDelimiter{multi, single}, nil
}

// NewReader applies League CSV SwapDelimiter in read mode.
func (s SwapDelimiter) NewReader(input io.Reader) io.Reader {
	return &filterReader{input: input, transform: replaceStream(s.multi, s.single)}
}

// NewWriter applies League CSV SwapDelimiter in write mode. Close finalizes the filter.
func (s SwapDelimiter) NewWriter(out io.Writer) io.WriteCloser {
	return &filterWriter{out: out, transform: replaceStream(s.single, s.multi)}
}

func replaceStream(search, replacement string) streamTransform {
	if search == "" || search == replacement {
		return func(data []byte, _ bool, emit func([]byte) error) error {
			if len(data) == 0 {
				return nil
			}
			return emit(data)
		}
	}
	fallback := make([]int, len(search))
	for i, n := 1, 0; i < len(search); i++ {
		for n > 0 && search[n] != search[i] {
			n = fallback[n-1]
		}
		if search[n] == search[i] {
			n++
		}
		fallback[i] = n
	}
	replacementBytes := []byte(replacement)
	pattern := []byte(search)
	matched := 0
	return func(data []byte, final bool, emit func([]byte) error) error {
		var output [4096]byte
		used := 0
		flush := func() error {
			if used == 0 {
				return nil
			}
			err := emit(output[:used])
			used = 0
			return err
		}
		appendOutput := func(p []byte) error {
			if len(p) > len(output)-used {
				if err := flush(); err != nil {
					return err
				}
				if len(p) > len(output) {
					return emit(p)
				}
			}
			used += copy(output[used:], p)
			return nil
		}
		for i, b := range data {
			for matched > 0 && search[matched] != b {
				next := fallback[matched-1]
				if err := appendOutput(pattern[:matched-next]); err != nil {
					return err
				}
				matched = next
			}
			if search[matched] != b {
				if err := appendOutput(data[i : i+1]); err != nil {
					return err
				}
				continue
			}
			matched++
			if matched == len(search) {
				if err := appendOutput(replacementBytes); err != nil {
					return err
				}
				matched = 0
			}
		}
		if final && matched > 0 {
			if err := appendOutput(pattern[:matched]); err != nil {
				return err
			}
			matched = 0
		}
		return flush()
	}
}
