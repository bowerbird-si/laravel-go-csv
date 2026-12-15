package laravelcsv

import (
	"fmt"
	"io"
	"strings"

	"github.com/bowerbird-si/laravel-go-csv"
)

// Config holds default League CSV reader and writer settings for Laravel.
// Start with [DefaultConfig] and change the fields your application needs.
// See [ExampleNew] for application registration.
type Config struct {
	// Delimiter, Enclosure and Escape correspond to League CSV's CSV controls.
	Delimiter string
	Enclosure string
	Escape    string
	// EndOfLine, Quoting and OutputBOM configure League CSV writer output.
	EndOfLine string
	Quoting   csv.Quoting
	OutputBOM csv.BOM
	// EscapeFormulas installs the League CSV EscapeFormula guard.
	EscapeFormulas bool
	FormulaEscape  csv.EscapeFormula
	// Limits bounds parsing and buffered upload input.
	Limits csv.Limits
}

// DefaultConfig returns a doubled-quote CSV dialect, LF line endings, and
// [csv.DefaultLimits]. Streaming CSV downloads use strict formula escaping by default.
func DefaultConfig() Config {
	return Config{
		Delimiter:      ",",
		Enclosure:      "\"",
		Escape:         "",
		EndOfLine:      "\n",
		Limits:         csv.DefaultLimits(),
		EscapeFormulas: true,
		FormulaEscape:  csv.DefaultStrictEscapeFormula(),
	}
}

// Validate checks League CSV controls, output settings and resource limits.
func (c Config) Validate() error {
	if _, err := c.writer(io.Discard); err != nil {
		return err
	}
	_, err := csv.NewStreamReader(strings.NewReader(""), csv.WithLimits(c.Limits))
	return err
}

func (c Config) writer(out io.Writer) (*csv.Writer, error) {
	w := csv.NewWriter(out)
	if err := w.SetDelimiter(c.Delimiter); err != nil {
		return nil, err
	}
	if err := w.SetEnclosure(c.Enclosure); err != nil {
		return nil, err
	}
	if err := w.SetEscape(c.Escape); err != nil {
		return nil, err
	}
	if err := w.SetQuoting(c.Quoting); err != nil {
		return nil, err
	}
	if c.EndOfLine == "" {
		return nil, fmt.Errorf("%w: end of line must not be empty", csv.ErrInvalidArgument)
	}
	w.SetEndOfLine(c.EndOfLine)
	if err := w.SetOutputBOM(c.OutputBOM); err != nil {
		return nil, err
	}
	if c.EscapeFormulas {
		if err := w.SetFormulaGuard(c.FormulaEscape); err != nil {
			return nil, err
		}
	}
	return w, nil
}

func (c Config) readerOptions(opts []csv.ReaderOption) []csv.ReaderOption {
	return append([]csv.ReaderOption{
		csv.WithDelimiter(c.Delimiter),
		csv.WithEnclosure(c.Enclosure),
		csv.WithEscape(c.Escape),
		csv.WithLimits(c.Limits),
	}, opts...)
}
