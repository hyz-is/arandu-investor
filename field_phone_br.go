package investor

import br "github.com/hyz-is/arandu-br"

// phoneBRField is a Brazilian mobile number with its area code, stored as
// its digits, as arandu-br reads it.
type phoneBRField struct{ baseField }

func (phoneBRField) Name() string  { return "phone_br" }
func (phoneBRField) Input() string { return InputTel }

// Normalize reads the number with arandu-br.
func (phoneBRField) Normalize(_ Field, value string, _ map[string]string) (string, string) {
	digits, err := br.ParseMobile(value)
	if err != nil {
		return value, message("phone_invalid")
	}
	return digits, ""
}

// Display formats the number.
func (phoneBRField) Display(_ Field, value string) string { return br.Mobile(value) }

// Mask keeps the last four digits.
func (phoneBRField) Mask(_ Field, value string) string { return maskTail(value, 4) }

// InputMasks is the mobile's shape.
func (phoneBRField) InputMasks() []string { return []string{"(00) 00000-0000"} }
