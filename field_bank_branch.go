package investor

import (
	"regexp"
	"strings"
)

// branchPattern is an agency: one to five digits, and a check digit or an X
// after a dash when the bank uses one.
var branchPattern = regexp.MustCompile(`^[0-9]{1,5}(-[0-9Xx])?$`)

// bankBranchField is a bank's agency, stored as typed without spaces:
// "0001", "1234-5".
type bankBranchField struct{ baseField }

func (bankBranchField) Name() string  { return "bank_branch" }
func (bankBranchField) Input() string { return InputText }

// Normalize checks the agency's shape.
func (bankBranchField) Normalize(_ Field, value string, _ map[string]string) (string, string) {
	value = strings.ToUpper(strings.ReplaceAll(strings.TrimSpace(value), " ", ""))
	if !branchPattern.MatchString(value) {
		return value, message("bank_branch")
	}
	return value, ""
}

// Mask shows the agency: it says nothing on its own.
func (bankBranchField) Mask(_ Field, value string) string { return value }
