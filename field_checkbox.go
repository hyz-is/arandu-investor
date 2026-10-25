package investor

import "strings"

// checkboxField is a yes or a no, stored as "1" or "0".
type checkboxField struct{ baseField }

func (checkboxField) Name() string  { return "checkbox" }
func (checkboxField) Input() string { return InputCheckbox }

// Normalize reads what a checkbox submits: its value when ticked, nothing
// when not.
func (checkboxField) Normalize(_ Field, value string, _ map[string]string) (string, string) {
	switch strings.ToLower(strings.TrimSpace(value)) {
	case "1", "on", "true", "yes":
		return "1", ""
	case "", "0", "off", "false", "no":
		return "0", ""
	}
	return value, message("checkbox_invalid")
}

// Display is a mark for yes and a dash for no.
func (checkboxField) Display(_ Field, value string) string {
	if value == "1" {
		return "✓"
	}
	return "—"
}

// Mask is the same as Display.
func (c checkboxField) Mask(f Field, value string) string { return c.Display(f, value) }
