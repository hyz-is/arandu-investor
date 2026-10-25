package investor

import br "github.com/hyz-is/arandu-br"

// cpfField is a CPF, its check digits checked by arandu-br, stored as digits.
type cpfField struct{ baseField }

func (cpfField) Name() string  { return "cpf" }
func (cpfField) Input() string { return InputText }

// Normalize checks the CPF.
func (cpfField) Normalize(_ Field, value string, _ map[string]string) (string, string) {
	digits, err := br.ParseCPF(value)
	if err != nil {
		return value, message("document", map[string]any{"document": "CPF"})
	}
	return digits, ""
}

// Display formats the CPF.
func (cpfField) Display(_ Field, value string) string { return br.CPF(value) }

// Mask hides the middle of the CPF, as arandu-br redacts it.
func (cpfField) Mask(_ Field, value string) string { return br.RedactCPF(value, br.KeepCPFMiddle) }

// InputMasks is the CPF's shape.
func (cpfField) InputMasks() []string { return []string{"000.000.000-00"} }
