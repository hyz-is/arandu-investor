package investor

import (
	"strings"
	"unicode/utf8"
)

// FieldType is one type of field a payout method's schema can carry: what it
// is called, how a form draws it, what it accepts, what it stores and how it
// reads back.
//
// The set is closed and written in Go, one file per type, so a schema is a
// choice among types this package checks rather than an expression somebody
// typed: a mask, a validation or an input is the type's, and an admin picks
// the type. A new type is a new file and a line in fieldCatalog.
type FieldType interface {
	// Name is the type as a schema names it: "cpf".
	Name() string
	// Input is how the renderer draws it: one of the Input* constants.
	Input() string
	// TakesOptions says the field offers a list of options.
	TakesOptions() bool
	// Check reports what is wrong with a field of this type in a schema,
	// given the fields before it, as validation messages. Nil when nothing is.
	Check(f Field, before []Field) []string
	// Normalize turns what was typed into what is stored, or answers the
	// validation message saying why it cannot be. values are the other
	// fields' values, already normalized, for a type read with a sibling.
	Normalize(f Field, value string, values map[string]string) (stored, refusal string)
	// Display is a stored value as a person reads it.
	Display(f Field, value string) string
	// Mask is a stored value as a list draws it when the field is masked
	// there.
	Mask(f Field, value string) string
	// InputMasks are the shapes the input formats typing with, from the
	// catalogue and never from a schema; nil formats nothing.
	InputMasks() []string
}

// probedValue is the name a single value is checked under by a framework
// helper that takes a field: the message, not the name, is what is kept.
const probedValue = "value"

// The inputs the renderer draws.
const (
	InputText     = "text"
	InputTextarea = "textarea"
	InputNumber   = "number"
	InputSelect   = "select"
	InputRadio    = "radio"
	InputCheckbox = "checkbox"
	InputDate     = "date"
	InputEmail    = "email"
	InputTel      = "tel"
)

// fieldCatalog is every field type, in the order the builder offers them.
// The crypto address the specification names is not among them: validating
// one is a capability of its own, and no module of the ecosystem owns it yet.
var fieldCatalog = []FieldType{
	textField{}, textareaField{}, numberField{}, selectField{}, radioField{},
	checkboxField{}, dateField{}, emailField{}, phoneBRField{}, cpfField{},
	cnpjField{}, cpfCNPJField{}, bankCodeField{}, bankBranchField{},
	bankAccountField{}, pixKeyField{}, patternField{},
}

// FieldTypes are the names of the field types a schema can carry, in the
// order the builder offers them.
func FieldTypes() []string {
	out := make([]string, 0, len(fieldCatalog))
	for _, t := range fieldCatalog {
		out = append(out, t.Name())
	}
	return out
}

// FieldTypeOf answers the type a schema names, and whether the catalogue has
// one by that name.
func FieldTypeOf(name string) (FieldType, bool) {
	for _, t := range fieldCatalog {
		if t.Name() == name {
			return t, true
		}
	}
	return nil, false
}

// The bounds of a schema and its fields.
const (
	// MaxSchemaFields is how many fields a version may carry.
	MaxSchemaFields = 30
	// MaxFieldOptions is how many options a select or a radio may offer.
	MaxFieldOptions = 50
	// MaxFieldLabel and MaxFieldHelp bound what a field says.
	MaxFieldLabel = 160
	MaxFieldHelp  = 500
	// MaxFieldValue is the longest value a field without a type of its own
	// limit stores.
	MaxFieldValue = 160
	// MaxPatternLength is the longest expression a pattern field takes.
	MaxPatternLength = 200
	maxFieldKey      = 40
)

// baseField is what most types answer the same way.
type baseField struct{}

// TakesOptions is false: most types offer no list.
func (baseField) TakesOptions() bool { return false }

// Check finds nothing wrong: most types take no parameter.
func (baseField) Check(Field, []Field) []string { return nil }

// Display is the value as it is stored.
func (baseField) Display(_ Field, value string) string { return value }

// Mask keeps the last four characters.
func (baseField) Mask(_ Field, value string) string { return maskTail(value, 4) }

// InputMasks formats nothing.
func (baseField) InputMasks() []string { return nil }

// maskTail draws a value with all but its last n characters hidden.
func maskTail(value string, n int) string {
	count := utf8.RuneCountInString(value)
	if count <= n {
		return strings.Repeat("•", count)
	}
	runes := []rune(value)
	return "•••• " + string(runes[count-n:])
}

// checkLengths reports a validator whose lengths cannot work.
func checkLengths(v Validator, limit int) []string {
	var out []string
	if v.MinLength < 0 || v.MaxLength < 0 || v.MaxLength > limit {
		out = append(out, message("length_bounds", map[string]any{"max": limit}))
	}
	if v.MaxLength > 0 && v.MinLength > v.MaxLength {
		out = append(out, message("bounds"))
	}
	return out
}

// lengthRefusal is the message for a value outside the validator's lengths,
// or the default limit when it names none.
func lengthRefusal(v Validator, value string, limit int) string {
	n := utf8.RuneCountInString(value)
	max := limit
	if v.MaxLength > 0 {
		max = v.MaxLength
	}
	if n > max {
		return message("max_length", map[string]any{"max": max})
	}
	if v.MinLength > 0 && n < v.MinLength {
		return message("min_length", map[string]any{"min": v.MinLength})
	}
	return ""
}

// digitsOf keeps the digits of a value.
func digitsOf(s string) string {
	var b strings.Builder
	for _, r := range s {
		if r >= '0' && r <= '9' {
			b.WriteRune(r)
		}
	}
	return b.String()
}

// earlierChoice answers the earlier select or radio with the key, and whether
// there is one.
func earlierChoice(before []Field, key string) (Field, bool) {
	for _, f := range before {
		if f.Key == key && (f.Type == "select" || f.Type == "radio") {
			return f, true
		}
	}
	return Field{}, false
}

// hasOption reports whether a select or a radio offers the value.
func hasOption(f Field, value string) bool {
	for _, o := range f.Options {
		if o.Value == value {
			return true
		}
	}
	return false
}
