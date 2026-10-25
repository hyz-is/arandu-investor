package investor

import br "github.com/hyz-is/arandu-br"

// cnpjField is a CNPJ, numeric or alphanumeric, its check digits checked by
// arandu-br.
type cnpjField struct{ baseField }

func (cnpjField) Name() string  { return "cnpj" }
func (cnpjField) Input() string { return InputText }

// Normalize checks the CNPJ.
func (cnpjField) Normalize(_ Field, value string, _ map[string]string) (string, string) {
	stored, err := br.ParseCNPJ(value)
	if err != nil {
		return value, message("document", map[string]any{"document": "CNPJ"})
	}
	return stored, ""
}

// Display formats the CNPJ.
func (cnpjField) Display(_ Field, value string) string { return br.CNPJ(value) }

// Mask hides the middle of the CNPJ, as arandu-br redacts it.
func (cnpjField) Mask(_ Field, value string) string { return br.RedactCNPJ(value, br.KeepCNPJEnds) }

// InputMasks is the CNPJ's shape.
func (cnpjField) InputMasks() []string { return []string{"00.000.000/0000-00"} }
