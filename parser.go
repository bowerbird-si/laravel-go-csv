package csv

import (
	"bufio"
	"errors"
	"io"
)

type dialect struct{ delimiter, enclosure, escape string }

func defaultDialect() dialect { return dialect{",", "\"", "\\"} }

func (d dialect) validate() error {
	if len(d.delimiter) != 1 {
		return invalid("delimiter must be one byte")
	}
	if len(d.enclosure) != 1 {
		return invalid("enclosure must be one byte")
	}
	if len(d.escape) > 1 {
		return invalid("escape must be zero or one byte")
	}
	return nil
}

type csvParser struct {
	input *bufio.Reader
	dialect
	limits    Limits
	readBytes int64
	offset    int
}

func (p *csvParser) read() ([]string, error) {
	const (
		start = iota
		plain
		quoted
		escaped
		afterQuote
		suffix
	)
	state := start
	var fields []string
	var field []byte
	var raw int
	var trailingCR int
	var endedWithLF bool
	addByte := func(b byte) error {
		if exceeds(len(field)+1, p.limits.MaxFieldBytes) {
			return limitError("field bytes")
		}
		field = append(field, b)
		return nil
	}
	addField := func() error {
		if exceeds(len(fields)+1, p.limits.MaxFieldsPerRecord) {
			return limitError("fields per record")
		}
		fields = append(fields, string(field))
		field = field[:0]
		return nil
	}
	flushCR := func() error {
		for ; trailingCR > 0; trailingCR-- {
			if err := addByte('\r'); err != nil {
				return err
			}
		}
		return nil
	}
	for {
		b, err := p.input.ReadByte()
		if err != nil {
			if !errors.Is(err, io.EOF) || raw == 0 {
				return nil, err
			}
			break
		}
		raw++
		p.readBytes++
		if exceeds(raw, p.limits.MaxRecordBytes) {
			return nil, limitError("record bytes")
		}
		if state != quoted && state != escaped {
			if b == '\n' {
				endedWithLF = true
				break
			}
			if b == '\r' {
				control := p.delimiter == "\r" || state == start && p.enclosure == "\r"
				if control {
					next, err := p.input.Peek(1)
					if err != nil && !errors.Is(err, io.EOF) {
						return nil, err
					}
					control = len(next) > 0 && next[0] != '\n'
				}
				if !control {
					trailingCR++
					continue
				}
			}
			if (state == start || state == plain) && b == p.delimiter[0] {
				trailingCR = max(0, trailingCR-1)
			}
			if trailingCR > 0 {
				if err := flushCR(); err != nil {
					return nil, err
				}
				if state == afterQuote {
					state = suffix
				}
			}
			if b == p.delimiter[0] && (b != p.enclosure[0] || state != start && state != afterQuote) {
				if err := addField(); err != nil {
					return nil, err
				}
				state = start
				continue
			}
		}
		switch state {
		case start:
			if b == p.enclosure[0] {
				field = field[:0]
				state = quoted
				continue
			}
			if b != ' ' && b != '\t' && b != '\v' && b != '\f' {
				state = plain
			}
		case quoted:
			if b == p.enclosure[0] {
				state = afterQuote
				continue
			}
			if len(p.escape) != 0 && b == p.escape[0] {
				state = escaped
			}
		case escaped:
			state = quoted
		case afterQuote:
			if b == p.enclosure[0] {
				state = quoted
			} else {
				state = suffix
			}
		}
		if err := addByte(b); err != nil {
			return nil, err
		}
	}
	if len(fields) == 0 && len(field) == 0 && state == start && (raw == 1 || raw == 2 && endedWithLF && trailingCR == 1) {
		return []string{}, nil
	}
	if state == afterQuote || state == suffix {
		trailingCR = max(0, trailingCR-1)
	} else {
		trailingCR = max(0, trailingCR-2)
	}
	if err := flushCR(); err != nil {
		return nil, err
	}
	if err := addField(); err != nil {
		return nil, err
	}
	return fields, nil
}
