package investor

import (
	"strconv"
	"strings"
)

// numberField is a whole number, within the validator's bounds.
type numberField struct{ baseField }

func (numberField) Name() string  { return "number" }
func (numberField) Input() string { return InputNumber }

// Check refuses a minimum above the maximum.
func (numberField) Check(f Field, _ []Field) []string {
	if f.Validator.Min != nil && f.Validator.Max != nil && *f.Validator.Min > *f.Validator.Max {
		return []string{message("bounds")}
	}
	return nil
}

// Normalize reads the number and holds it to its bounds.
func (numberField) Normalize(f Field, value string, _ map[string]string) (string, string) {
	value = strings.TrimSpace(value)
	n, err := strconv.ParseInt(value, 10, 64)
	if err != nil {
		return value, message("number_invalid")
	}
	if f.Validator.Min != nil && n < *f.Validator.Min {
		return value, message("number_min", map[string]any{"min": *f.Validator.Min})
	}
	if f.Validator.Max != nil && n > *f.Validator.Max {
		return value, message("number_max", map[string]any{"max": *f.Validator.Max})
	}
	return strconv.FormatInt(n, 10), ""
}
