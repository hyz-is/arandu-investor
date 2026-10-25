package investor

import "strings"

// textField is a line of text, up to the validator's length or MaxFieldValue.
type textField struct{ baseField }

func (textField) Name() string  { return "text" }
func (textField) Input() string { return InputText }

// Check refuses lengths that cannot work.
func (textField) Check(f Field, _ []Field) []string { return checkLengths(f.Validator, MaxFieldValue) }

// Normalize trims the value and holds it to its lengths.
func (textField) Normalize(f Field, value string, _ map[string]string) (string, string) {
	value = strings.TrimSpace(value)
	return value, lengthRefusal(f.Validator, value, MaxFieldValue)
}
