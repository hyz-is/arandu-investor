package investor

// bankCodeField is a bank's three-digit code in the clearing system (COMPE):
// "341", "001", "260". Its shape is checked; which bank holds the code is
// not, because the register of banks belongs to no module yet.
type bankCodeField struct{ baseField }

func (bankCodeField) Name() string  { return "bank_code" }
func (bankCodeField) Input() string { return InputText }

// Normalize keeps the three digits.
func (bankCodeField) Normalize(_ Field, value string, _ map[string]string) (string, string) {
	digits := digitsOf(value)
	if len(digits) != 3 || len(digits) != len([]rune(trimmed(value))) {
		return value, message("bank_code")
	}
	return digits, ""
}

// Mask shows the code: a bank is no secret.
func (bankCodeField) Mask(_ Field, value string) string { return value }

// InputMasks is the code's shape.
func (bankCodeField) InputMasks() []string { return []string{"000"} }
