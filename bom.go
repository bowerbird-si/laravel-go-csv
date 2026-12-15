package csv

import (
	"bytes"
	"fmt"
	"strings"
)

// BOM is a League CSV Bom byte-order mark.
type BOM string

const (
	// BOMNone represents the absence of a byte-order mark.
	BOMNone BOM = ""
	// BOMUTF32LE is League CSV Bom::Utf32Le.
	BOMUTF32LE BOM = "\xff\xfe\x00\x00"
	// BOMUTF32BE is League CSV Bom::Utf32Be.
	BOMUTF32BE BOM = "\x00\x00\xfe\xff"
	// BOMUTF16BE is League CSV Bom::Utf16Be.
	BOMUTF16BE BOM = "\xfe\xff"
	// BOMUTF16LE is League CSV Bom::Utf16Le.
	BOMUTF16LE BOM = "\xff\xfe"
	// BOMUTF8 is League CSV Bom::Utf8.
	BOMUTF8 BOM = "\xef\xbb\xbf"
)

var knownBOMs = [...]BOM{BOMUTF32LE, BOMUTF32BE, BOMUTF16BE, BOMUTF16LE, BOMUTF8}

// BOMFromSequence implements League CSV Bom::fromSequence.
func BOMFromSequence[S ~string | ~[]byte](sequence S) (BOM, error) {
	if bom, ok := TryBOMFromSequence(sequence); ok {
		return bom, nil
	}
	return BOMNone, invalid("no byte-order mark")
}

// TryBOMFromSequence implements League CSV Bom::tryFromSequence.
func TryBOMFromSequence[S ~string | ~[]byte](sequence S) (BOM, bool) {
	prefix := []byte(sequence[:min(len(sequence), 4)])
	for _, bom := range knownBOMs {
		if bytes.HasPrefix(prefix, []byte(bom)) {
			return bom, true
		}
	}
	return BOMNone, false
}

// BOMFromEncoding implements League CSV Bom::fromEncoding.
func BOMFromEncoding(encoding string) (BOM, error) {
	if bom, ok := TryBOMFromEncoding(encoding); ok {
		return bom, nil
	}
	return BOMNone, fmt.Errorf("%w: unsupported BOM encoding %q", ErrInvalidArgument, encoding)
}

// TryBOMFromEncoding implements League CSV Bom::tryFromEncoding.
func TryBOMFromEncoding(encoding string) (BOM, bool) {
	switch strings.ToUpper(strings.NewReplacer("-", "", "_", "").Replace(strings.TrimSpace(encoding))) {
	case "UTF8":
		return BOMUTF8, true
	case "UTF16", "UTF16BE":
		return BOMUTF16BE, true
	case "UTF16LE":
		return BOMUTF16LE, true
	case "UTF32", "UTF32BE":
		return BOMUTF32BE, true
	case "UTF32LE":
		return BOMUTF32LE, true
	}
	return BOMNone, false
}

// Bytes returns the backing sequence of a League CSV Bom.
func (b BOM) Bytes() []byte { return []byte(b) }

// Length implements League CSV Bom::length.
func (b BOM) Length() int { return len(b) }

// Encoding implements League CSV Bom::encoding.
func (b BOM) Encoding() string {
	switch b {
	case BOMUTF8:
		return "UTF-8"
	case BOMUTF16BE:
		return "UTF-16BE"
	case BOMUTF16LE:
		return "UTF-16LE"
	case BOMUTF32BE:
		return "UTF-32BE"
	case BOMUTF32LE:
		return "UTF-32LE"
	}
	return ""
}

// IsUTF8 implements League CSV Bom::isUtf8.
func (b BOM) IsUTF8() bool { return b == BOMUTF8 }

// IsUTF16 implements League CSV Bom::isUtf16.
func (b BOM) IsUTF16() bool { return b == BOMUTF16BE || b == BOMUTF16LE }

// IsUTF32 implements League CSV Bom::isUtf32.
func (b BOM) IsUTF32() bool { return b == BOMUTF32BE || b == BOMUTF32LE }

func validBOM(b BOM) bool { return b == BOMNone || b.Encoding() != "" }
