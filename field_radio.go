package investor

// radioField is one of a list of options, drawn as buttons side by side.
type radioField struct{ baseField }

func (radioField) Name() string                      { return "radio" }
func (radioField) Input() string                     { return InputRadio }
func (radioField) TakesOptions() bool                { return true }
func (radioField) Check(f Field, _ []Field) []string { return checkOptions(f) }

// Normalize holds the value to the options.
func (radioField) Normalize(f Field, value string, _ map[string]string) (string, string) {
	return chooseOption(f, value)
}

// Display is the option's label.
func (radioField) Display(f Field, value string) string { return optionLabel(f, value) }

// Mask is the option's label.
func (radioField) Mask(f Field, value string) string { return optionLabel(f, value) }
