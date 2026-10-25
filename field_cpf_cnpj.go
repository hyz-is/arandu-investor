package investor

import br "github.com/hyz-is/arandu-br"

// cpfCNPJField is a CPF or a CNPJ, whichever the value is.
type cpfCNPJField struct{ baseField }

func (cpfCNPJField) Name() string  { return "cpf_cnpj" }
func (cpfCNPJField) Input() string { return InputText }

// Normalize checks the value as a CPF, then as a CNPJ.
func (cpfCNPJField) Normalize(_ Field, value string, _ map[string]string) (string, string) {
	if digits, err := br.ParseCPF(value); err == nil {
		return digits, ""
	}
	if stored, err := br.ParseCNPJ(value); err == nil {
		return stored, ""
	}
	return value, message("cpf_cnpj")
}

// Display formats the document.
func (cpfCNPJField) Display(_ Field, value string) string {
	if len(value) == 11 {
		return br.CPF(value)
	}
	return br.CNPJ(value)
}

// Mask hides the middle of the document.
func (cpfCNPJField) Mask(_ Field, value string) string {
	if len(value) == 11 {
		return br.RedactCPF(value, br.KeepCPFMiddle)
	}
	return br.RedactCNPJ(value, br.KeepCNPJEnds)
}

// InputMasks are both shapes; the field grows into the longer one.
func (cpfCNPJField) InputMasks() []string {
	return []string{"000.000.000-00", "00.000.000/0000-00"}
}
