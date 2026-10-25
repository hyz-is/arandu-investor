package investor

import (
	"strings"

	"github.com/arandu-io/framework/validation"
)

// emailField is an e-mail address, stored lowercase.
type emailField struct{ baseField }

func (emailField) Name() string  { return "email" }
func (emailField) Input() string { return InputEmail }

// Normalize checks the address as the framework does.
func (emailField) Normalize(_ Field, value string, _ map[string]string) (string, string) {
	value = strings.ToLower(strings.TrimSpace(value))
	if len(value) > maxEmailLen {
		return value, message("max_length", map[string]any{"max": maxEmailLen})
	}
	e := validation.Errors{}
	validation.Email(e, probedValue, value)
	if e.Any() {
		return value, message("email")
	}
	return value, ""
}

// Mask keeps the first letter and the domain.
func (emailField) Mask(_ Field, value string) string { return maskEmail(value) }

// maskEmail draws a•••@example.com.
func maskEmail(value string) string {
	user, domain, ok := strings.Cut(value, "@")
	if !ok || user == "" {
		return maskTail(value, 4)
	}
	return string([]rune(user)[0]) + "•••@" + domain
}
