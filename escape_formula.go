package csv

import "strings"

// FormulaStartingChars lists the default League CSV EscapeFormula triggers.
const FormulaStartingChars = "=-+@\t\r"

// EscapeFormula is the League CSV EscapeFormula formatter.
type EscapeFormula struct {
	prefix     string
	extra      string
	configured bool
}

// NewEscapeFormula creates a League CSV EscapeFormula with a custom prefix and triggers.
// The zero value uses an apostrophe. An explicit empty prefix disables escaping.
func NewEscapeFormula(prefix string, extra ...string) (EscapeFormula, error) {
	for _, trigger := range extra {
		if len(trigger) != 1 {
			return EscapeFormula{}, invalid("formula triggers must be one byte")
		}
	}
	return EscapeFormula{prefix, strings.Join(extra, ""), true}, nil
}

// Escape implements League CSV EscapeFormula::getEscape.
func (f EscapeFormula) Escape() string {
	return f.escape()
}

// SpecialCharacters implements League CSV EscapeFormula::getSpecialCharacters.
func (f EscapeFormula) SpecialCharacters() []string {
	out := make([]string, 0, len(FormulaStartingChars)+len(f.extra))
	seen := make(map[byte]bool, len(FormulaStartingChars)+len(f.extra))
	for i := range len(FormulaStartingChars) {
		b := FormulaStartingChars[i]
		if !seen[b] {
			seen[b] = true
			out = append(out, string(b))
		}
	}
	for i := range len(f.extra) {
		b := f.extra[i]
		if !seen[b] {
			seen[b] = true
			out = append(out, string(b))
		}
	}
	return out
}

func (f EscapeFormula) escape() string {
	if !f.configured {
		return "'"
	}
	return f.prefix
}

func (f EscapeFormula) triggered(s string) bool {
	return s != "" && (strings.IndexByte(FormulaStartingChars, s[0]) >= 0 ||
		strings.IndexByte(f.extra, s[0]) >= 0 || strings.HasPrefix(s, f.escape()))
}

// EscapeField implements League CSV EscapeFormula::escapeField.
func (f EscapeFormula) EscapeField(s string) string {
	if f.triggered(s) {
		return f.escape() + s
	}
	return s
}

// UnescapeField implements League CSV EscapeFormula::unescapeField.
func (f EscapeFormula) UnescapeField(s string) string {
	if tail, ok := strings.CutPrefix(s, f.escape()); ok && f.triggered(tail) {
		return tail
	}
	return s
}

// EscapeRecord implements League CSV EscapeFormula::escapeRecord.
func (f EscapeFormula) EscapeRecord(fields []string) []string {
	return transformRecord(fields, f.EscapeField)
}

// UnescapeRecord implements League CSV EscapeFormula::unescapeRecord.
func (f EscapeFormula) UnescapeRecord(fields []string) []string {
	return transformRecord(fields, f.UnescapeField)
}

func transformRecord(fields []string, fn func(string) string) []string {
	out := make([]string, len(fields))
	for i, field := range fields {
		out[i] = fn(field)
	}
	return out
}
