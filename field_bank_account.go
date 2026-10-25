package investor

import (
	"regexp"
	"strings"
)

// accountPattern is an account number: up to twenty digits, then its check
// digit or an X after a dash.
var accountPattern = regexp.MustCompile(`^[0-9]{1,20}-[0-9Xx]$`)

// bankAccountField is an account number with its check digit: "12345-6".
// The digit's arithmetic is each bank's own and is not checked.
type bankAccountField struct{ baseField }

func (bankAccountField) Name() string  { return "bank_account" }
func (bankAccountField) Input() string { return InputText }

// Normalize checks the number's shape, reading "123456" as "12345-6".
func (bankAccountField) Normalize(_ Field, value string, _ map[string]string) (string, string) {
	value = strings.ToUpper(strings.ReplaceAll(strings.TrimSpace(value), " ", ""))
	if !strings.Contains(value, "-") && len(value) >= 2 {
		value = value[:len(value)-1] + "-" + value[len(value)-1:]
	}
	if !accountPattern.MatchString(value) {
		return value, message("bank_account")
	}
	return value, ""
}
