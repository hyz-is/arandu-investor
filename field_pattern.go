package investor

import (
	"regexp"
	"strings"
)

// patternField is a line of text that matches the validator's expression,
// RE2 and at most MaxPatternLength characters, compiled when the version is
// published and again every time a value is checked.
type patternField struct{ baseField }

func (patternField) Name() string  { return "pattern" }
func (patternField) Input() string { return InputText }

// Check compiles the expression.
func (patternField) Check(f Field, _ []Field) []string {
	if _, err := compilePattern(f.Validator.Pattern); err != nil {
		return []string{message("pattern_regex")}
	}
	return checkLengths(f.Validator, MaxFieldValue)
}

// Normalize trims the value and matches it against the expression.
func (patternField) Normalize(f Field, value string, _ map[string]string) (string, string) {
	value = strings.TrimSpace(value)
	if refusal := lengthRefusal(f.Validator, value, MaxFieldValue); refusal != "" {
		return value, refusal
	}
	re, err := compilePattern(f.Validator.Pattern)
	if err != nil || !re.MatchString(value) {
		return value, message("pattern_mismatch")
	}
	return value, ""
}

// compilePattern compiles a field's expression, whole: it has to match the
// value from its first character to its last.
func compilePattern(expr string) (*regexp.Regexp, error) {
	if strings.TrimSpace(expr) == "" || len(expr) > MaxPatternLength {
		return nil, errPatternLength
	}
	return regexp.Compile(`^(?:` + expr + `)$`)
}
