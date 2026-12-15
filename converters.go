package csv

import (
	"encoding/xml"
	"fmt"
	"html"
	"strconv"
	"strings"
	"unicode"
	"unicode/utf8"
)

type boundedText struct {
	strings.Builder
	limit int64
	err   error
}

func (b *boundedText) append(values ...string) {
	for _, value := range values {
		if b.err != nil {
			return
		}
		if b.limit > 0 && int64(len(value)) > b.limit-int64(b.Len()) {
			b.err = limitError("converted output bytes")
			return
		}
		b.WriteString(value)
	}
}

func (b *boundedText) result() (string, error) {
	if b.err != nil {
		return "", b.err
	}
	return b.String(), nil
}

// HTMLConverter implements League CSV HTMLConverter. Its zero value creates a plain table.
type HTMLConverter struct {
	class, id, rowAttr, cellAttr string
	format                       func(Record) Record
}

// Table implements League CSV HTMLConverter::table.
func (c HTMLConverter) Table(class, id string) (HTMLConverter, error) {
	if strings.ContainsFunc(id, unicode.IsSpace) {
		return c, invalid("HTML table id contains whitespace")
	}
	c.class, c.id = class, id
	return c, nil
}

func validHTMLAttribute(name string) bool {
	lower := strings.ToLower(name)
	switch lower {
	case "src", "href", "srcdoc", "action", "formaction", "xlink:href", "style", "is", "background":
		return false
	}
	return name == "" || validMarkupName(name) && !strings.HasPrefix(lower, "on")
}

// Tr implements League CSV HTMLConverter::tr.
func (c HTMLConverter) Tr(attribute string) (HTMLConverter, error) {
	if !validHTMLAttribute(attribute) {
		return c, invalid("unsafe HTML row attribute name")
	}
	c.rowAttr = attribute
	return c, nil
}

// Td implements League CSV HTMLConverter::td.
func (c HTMLConverter) Td(attribute string) (HTMLConverter, error) {
	if !validHTMLAttribute(attribute) {
		return c, invalid("unsafe HTML cell attribute name")
	}
	c.cellAttr = attribute
	return c, nil
}

// When implements League CSV HTMLConverter::when. For example, pass false
// to skip the success callback and apply an optional failure callback.
func (c HTMLConverter) When(condition bool, success func(HTMLConverter) HTMLConverter, failure ...func(HTMLConverter) HTMLConverter) HTMLConverter {
	return when(c, condition, success, failure)
}

// Formatter implements League CSV HTMLConverter::formatter.
func (c HTMLConverter) Formatter(fn func(Record) Record) HTMLConverter { c.format = fn; return c }

// Convert implements League CSV HTMLConverter::convert. Optional sections are header and footer rows.
func (c HTMLConverter) Convert(data TabularData, sections ...[]string) (string, error) {
	if len(sections) > 2 {
		return "", invalid("at most two table sections are supported")
	}
	b := boundedText{limit: dataLimits(data).MaxInputBytes}
	attr := func(name, value string) {
		if name != "" {
			b.append(" ", name, "=\"", html.EscapeString(value), "\"")
		}
	}
	b.append("<table")
	if c.class != "" {
		attr("class", c.class)
	}
	if c.id != "" {
		attr("id", c.id)
	}
	b.append(">")
	wrapped := false
	for i, cells := range sections {
		if len(cells) == 0 {
			continue
		}
		tag := "thead"
		if i == 1 {
			tag = "tfoot"
		}
		b.append("<", tag, "><tr>")
		for _, cell := range cells {
			b.append(`<th scope="col">`, html.EscapeString(cell), "</th>")
		}
		b.append("</tr></", tag, ">")
		wrapped = true
	}
	if wrapped {
		b.append("<tbody>")
	}
	for row, err := range data.Records() {
		if err != nil {
			return "", err
		}
		if b.err != nil {
			return "", b.err
		}
		if c.format != nil {
			row = c.format(row)
		}
		b.append("<tr")
		attr(c.rowAttr, strconv.Itoa(row.Offset))
		b.append(">")
		for i := range row.width() {
			value, _ := row.FieldAt(i)
			b.append("<td")
			attr(c.cellAttr, row.nameAt(i))
			b.append(">", html.EscapeString(value), "</td>")
			if b.err != nil {
				return "", b.err
			}
		}
		b.append("</tr>")
	}
	if wrapped {
		b.append("</tbody>")
	}
	b.append("</table>")
	return b.result()
}

// XMLConverter implements League CSV XMLConverter. The defaults are csv, row, and cell.
type XMLConverter struct {
	root, row, cell, rowAttr, cellAttr string
	headerNames                        bool
	format                             func(Record) Record
}

func validNameStart(r rune) bool {
	// XML 1.0 NameStartChar, excluding the namespace separator.
	return r == '_' || r >= 'A' && r <= 'Z' || r >= 'a' && r <= 'z' ||
		r >= 0xc0 && r <= 0xd6 || r >= 0xd8 && r <= 0xf6 || r >= 0xf8 && r <= 0x2ff ||
		r >= 0x370 && r <= 0x37d || r >= 0x37f && r <= 0x1fff || r >= 0x200c && r <= 0x200d ||
		r >= 0x2070 && r <= 0x218f || r >= 0x2c00 && r <= 0x2fef || r >= 0x3001 && r <= 0xd7ff ||
		r >= 0xf900 && r <= 0xfdcf || r >= 0xfdf0 && r <= 0xfffd || r >= 0x10000 && r <= 0xeffff
}

func validMarkupName(name string) bool {
	if name == "" || !utf8.ValidString(name) {
		return false
	}
	for i, r := range name {
		if validNameStart(r) {
			continue
		}
		if i == 0 || !(r == '-' || r == '.' || r >= '0' && r <= '9' || r == 0xb7 ||
			r >= 0x300 && r <= 0x36f || r >= 0x203f && r <= 0x2040) {
			return false
		}
	}
	return true
}

// SupportsHeader implements League CSV XMLConverter::supportsHeader.
func (XMLConverter) SupportsHeader(header []string) bool {
	if len(header) == 0 {
		return false
	}
	for _, name := range header {
		if !validMarkupName(name) {
			return false
		}
	}
	return true
}

// RootElement implements League CSV XMLConverter::rootElement.
func (c XMLConverter) RootElement(name string) (XMLConverter, error) {
	if !validMarkupName(name) {
		return c, invalid("invalid XML root name")
	}
	c.root = name
	return c, nil
}

func validXMLAttribute(name string) bool {
	return name == "" || validMarkupName(name) && name != "xmlns"
}

// RecordElement implements League CSV XMLConverter::recordElement.
func (c XMLConverter) RecordElement(name, attribute string) (XMLConverter, error) {
	if !validMarkupName(name) || !validXMLAttribute(attribute) {
		return c, invalid("invalid XML record element or attribute name")
	}
	c.row, c.rowAttr = name, attribute
	return c, nil
}

// FieldElement implements League CSV XMLConverter::fieldElement. Nil uses the column names.
func (c XMLConverter) FieldElement(name *string, attribute string) (XMLConverter, error) {
	if name != nil && !validMarkupName(*name) || !validXMLAttribute(attribute) {
		return c, invalid("invalid XML field element or attribute name")
	}
	c.headerNames, c.cellAttr = name == nil, attribute
	if name != nil {
		c.cell = *name
	}
	return c, nil
}

// When implements League CSV XMLConverter::when. For example, pass false
// to skip the success callback and apply an optional failure callback.
func (c XMLConverter) When(condition bool, success func(XMLConverter) XMLConverter, failure ...func(XMLConverter) XMLConverter) XMLConverter {
	return when(c, condition, success, failure)
}

// Formatter implements League CSV XMLConverter::formatter.
func (c XMLConverter) Formatter(fn func(Record) Record) XMLConverter { c.format = fn; return c }

type xmlText struct{ *boundedText }

func (w xmlText) Write(data []byte) (int, error) {
	w.append(string(data))
	if w.err != nil {
		return 0, w.err
	}
	return len(data), nil
}

// Convert implements League CSV XMLConverter::convert, returning an XML document.
func (c XMLConverter) Convert(data TabularData) (string, error) {
	return c.convert(data, false)
}

// ConvertFormatted implements League CSV XMLConverter::convert with formatOutput
// enabled. For example, each field element appears on its own indented line.
func (c XMLConverter) ConvertFormatted(data TabularData) (string, error) {
	return c.convert(data, true)
}

func (c XMLConverter) convert(data TabularData, formatOutput bool) (string, error) {
	if c.headerNames {
		header, err := data.Header()
		if err != nil {
			return "", err
		}
		if !c.SupportsHeader(header) {
			return "", invalid("column names must be valid XML names")
		}
	}
	root, rowTag, field := c.root, c.row, c.cell
	if root == "" {
		root = "csv"
	}
	if rowTag == "" {
		rowTag = "row"
	}
	if field == "" {
		field = "cell"
	}
	b := boundedText{limit: dataLimits(data).MaxInputBytes}
	escape := func(value string) {
		if b.err == nil {
			b.err = xml.EscapeText(xmlText{&b}, []byte(value))
		}
	}
	attr := func(name, value string) {
		if name != "" {
			b.append(" ", name, "=\"")
			escape(value)
			b.append("\"")
		}
	}
	line := func(indent string) {
		if formatOutput {
			b.append("\n", indent)
		}
	}
	b.append(xml.Header, "<", root)
	started := false
	for row, err := range data.Records() {
		if err != nil {
			return "", err
		}
		if !started {
			b.append(">")
			started = true
		}
		if c.format != nil {
			row = c.format(row)
		}
		line("  ")
		b.append("<", rowTag)
		attr(c.rowAttr, strconv.Itoa(row.Offset))
		if row.width() == 0 {
			b.append("/>")
		} else {
			b.append(">")
			for i := range row.width() {
				name := field
				if c.headerNames {
					name = row.nameAt(i)
					if !validMarkupName(name) {
						return "", fmt.Errorf("%w: invalid XML column name %q", ErrInvalidArgument, name)
					}
				}
				line("    ")
				b.append("<", name)
				attr(c.cellAttr, row.nameAt(i))
				value, _ := row.FieldAt(i)
				if value == "" {
					b.append("/>")
				} else {
					b.append(">")
					escape(value)
					b.append("</", name, ">")
				}
				if b.err != nil {
					return "", b.err
				}
			}
			line("  ")
			b.append("</", rowTag, ">")
		}
		if b.err != nil {
			return "", b.err
		}
	}
	if started {
		line("")
		b.append("</", root, ">\n")
	} else {
		b.append("/>\n")
	}
	return b.result()
}
