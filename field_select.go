package investor

import "strings"

// selectField is one of a list of options, drawn as a list.
type selectField struct{ baseField }

func (selectField) Name() string                      { return "select" }
func (selectField) Input() string                     { return InputSelect }
func (selectField) TakesOptions() bool                { return true }
func (selectField) Check(f Field, _ []Field) []string { return checkOptions(f) }

// Normalize holds the value to the options.
func (selectField) Normalize(f Field, value string, _ map[string]string) (string, string) {
	return chooseOption(f, value)
}

// Display is the option's label.
func (selectField) Display(f Field, value string) string { return optionLabel(f, value) }

// Mask is the option's label: a choice among a list is no secret.
func (selectField) Mask(f Field, value string) string { return optionLabel(f, value) }

// checkOptions reports a list of options that cannot be offered.
func checkOptions(f Field) []string {
	var out []string
	if len(f.Options) == 0 {
		out = append(out, message("options_required"))
	}
	if len(f.Options) > MaxFieldOptions {
		out = append(out, message("options_too_many", map[string]any{"max": MaxFieldOptions}))
	}
	seen := map[string]bool{}
	for _, o := range f.Options {
		if !optionValuePattern.MatchString(o.Value) || strings.TrimSpace(o.Label) == "" || len(o.Label) > MaxFieldLabel {
			out = append(out, message("option_value"))
			continue
		}
		if seen[o.Value] {
			out = append(out, message("option_repeated", map[string]any{"value": o.Value}))
		}
		seen[o.Value] = true
	}
	return out
}

// chooseOption holds a value to the options of a select or a radio.
func chooseOption(f Field, value string) (string, string) {
	value = strings.TrimSpace(value)
	if !hasOption(f, value) {
		return value, message("option_invalid")
	}
	return value, ""
}

// optionLabel is the label of the option with the value, or the value.
func optionLabel(f Field, value string) string {
	for _, o := range f.Options {
		if o.Value == value {
			return o.Label
		}
	}
	return value
}
