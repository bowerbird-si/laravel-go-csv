package csv

import (
	"encoding/json"
	"strconv"
	"strings"
	"time"
)

// FieldType describes a column type inferred by a League CSV Schema Inspector.
type FieldType string

const (
	// FieldTypeString corresponds to League CSV FieldType::String.
	FieldTypeString FieldType = "string"
	// FieldTypeInt represents integer values from League CSV FieldType::Numeric.
	FieldTypeInt FieldType = "int"
	// FieldTypeFloat represents decimal or exponent values from League CSV FieldType::Numeric.
	FieldTypeFloat FieldType = "float"
	// FieldTypeBool corresponds to League CSV FieldType::Boolean.
	FieldTypeBool FieldType = "boolean"
	// FieldTypeJSON corresponds to League CSV FieldType::Json.
	FieldTypeJSON FieldType = "json"
	// FieldTypeDate represents date-only values from League CSV FieldType::Datetime.
	FieldTypeDate FieldType = "date"
	// FieldTypeTime corresponds to League CSV FieldType::Time.
	FieldTypeTime FieldType = "time"
	// FieldTypeDateTime corresponds to League CSV FieldType::Datetime.
	FieldTypeDateTime FieldType = "datetime"
)

// Schema implements League CSV Schema.
type Schema struct{ fields map[string]FieldType }

// Types implements League CSV Schema::types.
func (s Schema) Types() map[string]FieldType {
	out := make(map[string]FieldType, len(s.fields))
	for name, kind := range s.fields {
		out[name] = kind
	}
	return out
}

// Field implements League CSV Schema::get.
func (s Schema) Field(name string) (FieldType, bool) { kind, ok := s.fields[name]; return kind, ok }

// Inspector implements League CSV Inspector. The zero value samples ten records.
type Inspector struct {
	sample int
}

// NewInspector implements League CSV Inspector::default.
func NewInspector(sampleLimit int) (Inspector, error) {
	return (Inspector{}).WithSampleLimit(sampleLimit)
}

// WithSampleLimit implements League CSV Inspector::withSampleLimit.
func (i Inspector) WithSampleLimit(limit int) (Inspector, error) {
	if limit < 1 {
		return i, invalid("schema sample limit must be positive")
	}
	i.sample = limit
	return i, nil
}

// Schema implements League CSV Inspector::schema with the built-in Go field types.
func (i Inspector) Schema(data TabularData, header ...string) (Schema, error) {
	limit := i.sample
	if limit == 0 {
		limit = 10
	}
	rows, err := (Statement{}).Limit(limit).Process(data, header...)
	if err != nil {
		return Schema{}, err
	}
	fields := make(map[string]FieldType)
	for row, err := range rows.Records() {
		if err != nil {
			return Schema{}, err
		}
		for col := range row.width() {
			name := row.nameAt(col)
			value, _ := row.FieldAt(col)
			value = strings.TrimSpace(value)
			current := fields[name]
			if value == "" {
				fields[name] = current
				continue
			}
			kind := inferField(value)
			switch {
			case current == "" || current == kind:
				fields[name] = kind
			case current == FieldTypeInt && kind == FieldTypeFloat || current == FieldTypeFloat && kind == FieldTypeInt:
				fields[name] = FieldTypeFloat
			default:
				fields[name] = FieldTypeString
			}
		}
	}
	for name, kind := range fields {
		if kind == "" {
			fields[name] = FieldTypeString
		}
	}
	return Schema{fields}, nil
}

// InferSchema implements League CSV inferSchema using the default or supplied Inspector.
func (t tableOps) InferSchema(inspector ...Inspector) (Schema, error) {
	var selected Inspector
	if len(inspector) > 0 {
		selected = inspector[0]
	}
	return selected.Schema(t.data)
}

func inferField(value string) FieldType {
	switch strings.ToLower(value) {
	case "true", "false", "yes", "no", "on", "off":
		return FieldTypeBool
	}
	if numericPattern.MatchString(value) {
		if _, err := strconv.ParseInt(value, 10, 64); err == nil {
			return FieldTypeInt
		}
		if _, err := strconv.ParseFloat(value, 64); err == nil {
			return FieldTypeFloat
		}
	}
	if (value[0] == '[' || value[0] == '{') && json.Valid([]byte(value)) {
		return FieldTypeJSON
	}
	for _, format := range []struct {
		layout string
		kind   FieldType
	}{
		{time.DateOnly, FieldTypeDate},
		{time.TimeOnly, FieldTypeTime},
		{"15:04", FieldTypeTime},
		{time.RFC3339Nano, FieldTypeDateTime},
		{time.DateTime, FieldTypeDateTime},
	} {
		if _, err := time.Parse(format.layout, value); err == nil {
			return format.kind
		}
	}
	return FieldTypeString
}
