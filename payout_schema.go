package investor

import (
	"errors"
	"regexp"
	"strconv"
	"strings"
	"unicode/utf8"

	"github.com/arandu-io/framework/validation"
)

// What a schema is allowed to be, and what an account declared against one
// is allowed to hold. Both are checked here and nowhere else: the builder
// asks Check before a version is published, and every account is read
// through Validate before it is written. Neither trusts what the browser
// enforced.

var (
	fieldKeyPattern    = regexp.MustCompile(`^[a-z][a-z0-9_]{0,39}$`)
	optionValuePattern = regexp.MustCompile(`^[a-z0-9][a-z0-9_.-]{0,63}$`)
	methodSlugPattern  = regexp.MustCompile(`^[a-z][a-z0-9-]{0,39}$`)
	errPatternLength   = errors.New("investor: a pattern is between 1 and 200 characters")
)

// trimmed is the value without the spaces around it.
func trimmed(s string) string { return strings.TrimSpace(s) }

// DetailPrefix is what the name of every input of an account's form starts
// with: the field "key" is the input "detail_key". It keeps the account's
// values apart from the form's own fields, so a key can be anything a schema
// allows -- "method" included -- and an input that does not start with it is
// not one of the account's.
const DetailPrefix = "detail_"

// detailInput is the input a field is drawn and refused under.
func detailInput(key string) string { return DetailPrefix + key }

// Check reports what keeps the schema from being published, by the part of
// it that is wrong: "fields" for the whole list, "field.<key>" for one field,
// "proof" and "label" for the rules. Nil when it can be published.
func (s Schema) Check() validation.Errors {
	e := validation.Errors{}
	if len(s.Fields) == 0 {
		e.Add("fields", message("schema_empty"))
	}
	if len(s.Fields) > MaxSchemaFields {
		e.Add("fields", message("schema_too_many", map[string]any{"max": MaxSchemaFields}))
	}
	seen := map[string]bool{}
	for i, f := range s.Fields {
		at := "field." + f.Key
		if !fieldKeyPattern.MatchString(f.Key) {
			at = "field." + strconv.Itoa(i+1)
			e.Add(at, message("field_key"))
		} else if seen[f.Key] {
			e.Add(at, message("field_key_taken"))
		}
		seen[f.Key] = true
		e[at] = append(e[at], checkField(f, s.Fields[:i])...)
		if len(e[at]) == 0 {
			delete(e, at)
		}
	}
	if _, ok := ProofPatternOf(s.Proof); !ok {
		e.Add("proof", message("proof_key"))
	}
	if utf8.RuneCountInString(s.Label.Prefix) > maxShortLen {
		e.Add("label", message("max_length", map[string]any{"max": maxShortLen}))
	}
	if len(s.Label.Fields) == 0 {
		e.Add("label", message("label_fields"))
	}
	for _, key := range s.Label.Fields {
		if _, ok := s.Field(key); !ok {
			e.Add("label", message("label_field"))
		}
	}
	if e.Any() {
		return e
	}
	return nil
}

// checkField reports what is wrong with one field, given the fields before
// it: what every field shares, and then what its type asks of it.
func checkField(f Field, before []Field) []string {
	var out []string
	t, ok := FieldTypeOf(f.Type)
	if !ok {
		return []string{message("field_type")}
	}
	if label := strings.TrimSpace(f.Label); label == "" {
		out = append(out, message("required"))
	} else if utf8.RuneCountInString(label) > MaxFieldLabel {
		out = append(out, message("max_length", map[string]any{"max": MaxFieldLabel}))
	}
	if utf8.RuneCountInString(f.Help) > MaxFieldHelp {
		out = append(out, message("max_length", map[string]any{"max": MaxFieldHelp}))
	}
	if utf8.RuneCountInString(f.Placeholder) > MaxFieldLabel || utf8.RuneCountInString(f.Group) > MaxFieldLabel {
		out = append(out, message("max_length", map[string]any{"max": MaxFieldLabel}))
	}
	if !t.TakesOptions() && len(f.Options) > 0 {
		out = append(out, message("options_not_taken"))
	}
	if w := f.VisibleWhen; w != nil {
		choice, ok := earlierChoice(before, w.Field)
		valid := ok && len(w.In) > 0
		for _, v := range w.In {
			valid = valid && hasOption(choice, v)
		}
		if !valid {
			out = append(out, message("visible_when"))
		}
	}
	return append(out, t.Check(f, before)...)
}

// Visible reports whether a field is asked for, given the values of the
// fields before it.
func (f Field) Visible(values map[string]string) bool {
	if f.VisibleWhen == nil {
		return true
	}
	got := values[f.VisibleWhen.Field]
	for _, v := range f.VisibleWhen.In {
		if v == got {
			return true
		}
	}
	return false
}

// Validate reads an account's values against the schema, the server's
// answer and the only one: a value under a key the schema does not have is
// refused, a field that is not visible is dropped, a required one that is
// empty is refused, and every other value is the type's to accept and store.
// The refusals are keyed by the field's input, "detail_<key>"; the values
// answered are what is stored, by key.
func (s Schema) Validate(input map[string]string) (map[string]string, validation.Errors) {
	e := validation.Errors{}
	for key := range input {
		if _, ok := s.Field(key); !ok {
			e.Add(detailInput(key), message("detail_unknown"))
		}
	}
	values := map[string]string{}
	for _, f := range s.Fields {
		if !f.Visible(values) {
			continue
		}
		t, ok := FieldTypeOf(f.Type)
		if !ok {
			e.Add(detailInput(f.Key), message("field_type"))
			continue
		}
		raw := input[f.Key]
		if strings.TrimSpace(raw) == "" && f.Type != "checkbox" {
			if f.Required {
				e.Add(detailInput(f.Key), message("required"))
			}
			continue
		}
		stored, refusal := t.Normalize(f, raw, values)
		if refusal == "" && f.Required && f.Type == "checkbox" && stored != "1" {
			refusal = message("required")
		}
		if refusal != "" {
			e.Add(detailInput(f.Key), refusal)
			continue
		}
		values[f.Key] = stored
	}
	if e.Any() {
		return nil, e
	}
	return values, nil
}

// LabelOf writes an account's label from its values: the prefix, then the
// values of the label's fields as a person reads them, joined by " · ".
func (s Schema) LabelOf(values map[string]string) string {
	return s.label(values, false)
}

// MaskedLabelOf is LabelOf with every field the schema masks in lists
// masked: what a card of the account draws.
func (s Schema) MaskedLabelOf(values map[string]string) string {
	return s.label(values, true)
}

func (s Schema) label(values map[string]string, masked bool) string {
	parts := make([]string, 0, len(s.Label.Fields))
	for _, key := range s.Label.Fields {
		f, ok := s.Field(key)
		v := values[key]
		if !ok || v == "" {
			continue
		}
		t, ok := FieldTypeOf(f.Type)
		switch {
		case !ok:
		case masked && f.MaskedInLists:
			v = t.Mask(f, v)
		case f.Type == "select" || f.Type == "radio":
			v = t.Display(f, v)
		}
		parts = append(parts, v)
	}
	label := s.Label.Prefix + strings.Join(parts, " · ")
	if utf8.RuneCountInString(label) > maxNameLen {
		label = string([]rune(label)[:maxNameLen])
	}
	return label
}

// FieldChange is one difference between two versions of a schema.
type FieldChange struct {
	// Key is the field's.
	Key string
	// Kind is "added", "removed" or "changed".
	Kind string
	// Label is the field's label, in the newer version when it is there.
	Label string
	// Properties are what changed in a changed field: "type", "label",
	// "required", "options", "visible_when", "validator", "help",
	// "placeholder", "group", "masked_in_lists", "copyable", "position".
	Properties []string
}

// Diff is what publishing next over s would change, field by field, and the
// rules that changed, by name: "holder_must_match", "proof", "label".
func (s Schema) Diff(next Schema) ([]FieldChange, []string) {
	var changes []FieldChange
	for i, f := range next.Fields {
		old, ok := s.Field(f.Key)
		if !ok {
			changes = append(changes, FieldChange{Key: f.Key, Kind: "added", Label: f.Label})
			continue
		}
		var props []string
		for _, p := range []struct {
			name string
			same bool
		}{
			{"type", old.Type == f.Type},
			{"label", old.Label == f.Label},
			{"required", old.Required == f.Required},
			{"options", sameOptions(old.Options, f.Options)},
			{"visible_when", sameVisibility(old.VisibleWhen, f.VisibleWhen)},
			{"validator", sameValidator(old.Validator, f.Validator)},
			{"help", old.Help == f.Help},
			{"placeholder", old.Placeholder == f.Placeholder},
			{"group", old.Group == f.Group},
			{"masked_in_lists", old.MaskedInLists == f.MaskedInLists},
			{"copyable", old.Copyable == f.Copyable},
			{"position", s.index(f.Key) == i},
		} {
			if !p.same {
				props = append(props, p.name)
			}
		}
		if len(props) > 0 {
			changes = append(changes, FieldChange{Key: f.Key, Kind: "changed", Label: f.Label, Properties: props})
		}
	}
	for _, f := range s.Fields {
		if _, ok := next.Field(f.Key); !ok {
			changes = append(changes, FieldChange{Key: f.Key, Kind: "removed", Label: f.Label})
		}
	}
	var rules []string
	if s.HolderMustMatch != next.HolderMustMatch {
		rules = append(rules, "holder_must_match")
	}
	if s.Proof != next.Proof {
		rules = append(rules, "proof")
	}
	if s.Label.Prefix != next.Label.Prefix || strings.Join(s.Label.Fields, ",") != strings.Join(next.Label.Fields, ",") {
		rules = append(rules, "label")
	}
	return changes, rules
}

func sameOptions(a, b []FieldOption) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if a[i] != b[i] {
			return false
		}
	}
	return true
}

func sameVisibility(a, b *VisibleWhen) bool {
	if a == nil || b == nil {
		return a == nil && b == nil
	}
	return a.Field == b.Field && strings.Join(a.In, ",") == strings.Join(b.In, ",")
}

func sameValidator(a, b Validator) bool {
	same := func(x, y *int64) bool { return (x == nil && y == nil) || (x != nil && y != nil && *x == *y) }
	return a.MinLength == b.MinLength && a.MaxLength == b.MaxLength && a.Pattern == b.Pattern &&
		a.Sibling == b.Sibling && same(a.Min, b.Min) && same(a.Max, b.Max)
}
