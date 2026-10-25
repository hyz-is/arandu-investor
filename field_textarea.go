package investor

import "strings"

// maxTextarea is the longest a textarea stores: the wallet keeps every value
// of an account in 4 KB.
const maxTextarea = 1000

// textareaField is a few lines of text.
type textareaField struct{ baseField }

func (textareaField) Name() string  { return "textarea" }
func (textareaField) Input() string { return InputTextarea }

// Check refuses lengths that cannot work.
func (textareaField) Check(f Field, _ []Field) []string {
	return checkLengths(f.Validator, maxTextarea)
}

// Normalize trims the value and holds it to its lengths.
func (textareaField) Normalize(f Field, value string, _ map[string]string) (string, string) {
	value = strings.TrimSpace(strings.ReplaceAll(value, "\r\n", "\n"))
	return value, lengthRefusal(f.Validator, value, maxTextarea)
}

// Mask keeps the first characters of the first line.
func (textareaField) Mask(_ Field, value string) string {
	line, _, _ := strings.Cut(value, "\n")
	return maskTail(line, 4)
}
