package csv

import (
	"strings"
	"unicode"
	"unicode/utf8"
)

// FormulaStartingChars lists the default League CSV EscapeFormula triggers.
const FormulaStartingChars = "=-+@\t\r"

// EscapeFormula is the League CSV EscapeFormula formatter.
type EscapeFormula struct {
	prefix     string
	extra      string
	configured bool
	strict     bool
}

// NewEscapeFormula creates a League CSV EscapeFormula with a custom prefix and triggers.
// The zero value uses an apostrophe. An explicit empty prefix disables escaping.
func NewEscapeFormula(prefix string, extra ...string) (EscapeFormula, error) {
	for _, trigger := range extra {
		if len(trigger) != 1 {
			return EscapeFormula{}, invalid("formula triggers must be one byte")
		}
	}
	return EscapeFormula{prefix: prefix, extra: strings.Join(extra, ""), configured: true}, nil
}

// DefaultStrictEscapeFormula creates a hardened League CSV EscapeFormula with
// the apostrophe prefix. Use it for CSV exports intended for spreadsheets.
func DefaultStrictEscapeFormula() EscapeFormula { return EscapeFormula{strict: true} }

// StrictEscapeFormula creates a hardened League CSV EscapeFormula with extra
// single-byte triggers. For example, StrictEscapeFormula("|") also guards pipes.
func StrictEscapeFormula(extra ...string) (EscapeFormula, error) {
	f, err := NewEscapeFormula("'", extra...)
	if err != nil {
		return EscapeFormula{}, err
	}
	if strings.Contains(f.extra, "'") {
		return EscapeFormula{}, invalid("strict formula triggers must differ from the escape prefix")
	}
	f.strict = true
	return f, nil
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
	if s == "" {
		return false
	}
	triggers := FormulaStartingChars + f.extra
	if strings.IndexByte(triggers, s[0]) >= 0 || strings.HasPrefix(s, f.escape()) {
		return true
	}
	if !f.strict {
		return false
	}
	if strings.HasPrefix(s, string(BOMUTF8)) {
		return true
	}
	for s != "" {
		if strings.IndexByte(triggers, s[0]) >= 0 {
			return true
		}
		r, size := utf8.DecodeRuneInString(s)
		switch r {
		case '\n', '\v', '\f', '＝', '＋', '－', '＠':
			return true
		case '\uFEFF', '\u200B', '\u200C', '\u200D', '\u2060':
		default:
			if !unicode.IsSpace(r) {
				return false
			}
		}
		s = s[size:]
	}
	return false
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
