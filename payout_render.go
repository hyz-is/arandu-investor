package investor

import (
	"html/template"
	"strings"

	"github.com/arandu-io/kyse/components"
)

// The one renderer of a payout method's schema. A form of an account, the
// builder's preview of a draft and the operator's view of an account are all
// drawn from here, and every decision is the field's type: there is no
// second way to draw a field, and no field is drawn from markup somebody
// wrote.
//
// It works without a script. Every field is drawn, a field shown only for
// some values of an earlier choice says which ones under its label, and the
// server ignores it when the choice was another -- a script that hides it
// until then, reading data-visible-field and data-visible-in, only makes the
// form shorter.

// PayoutFields draws the inputs of a schema, each named DetailPrefix plus
// its key, with what was typed on a rejected attempt and the refusal of
// each, falling back to values for a field nothing was typed into.
func (s Screen) PayoutFields(schema Schema, values map[string]string) template.HTML {
	return renderFields(s, schema, values, s.Form(), "payout")
}

// PayoutPreview draws a draft's inputs as an investor will see them, under
// ids of their own so the preview never collides with a form on the page,
// and with nothing typed and nothing refused.
func (s Screen) PayoutPreview(schema Schema) template.HTML {
	return renderFields(s, schema, nil, previewPage{}, "preview")
}

// previewPage is a page nobody was refused on.
type previewPage struct{}

func (previewPage) FieldError(string) string               { return "" }
func (previewPage) OldOr(_ string, fallback string) string { return fallback }
func (previewPage) HasErrors() bool                        { return false }
func (previewPage) ErrorSummary() []string                 { return nil }
func (previewPage) FieldErrors(string) []string            { return nil }

// renderFields draws every field of the schema in order, consecutive fields
// of one group under one fieldset.
func renderFields(s Screen, schema Schema, values map[string]string, page components.Page, idPrefix string) template.HTML {
	var b strings.Builder
	group := ""
	open := false
	for _, f := range schema.Fields {
		if f.Group != group || (f.Group == "" && open) {
			if open {
				b.WriteString(`</fieldset>`)
				open = false
			}
			group = f.Group
			if group != "" {
				b.WriteString(`<fieldset class="grid gap-3 rounded-lg border p-4"><legend class="px-1 text-sm font-medium">` +
					template.HTMLEscapeString(group) + `</legend>`)
				open = true
			}
		}
		b.WriteString(string(renderField(s, schema, f, values[f.Key], page, idPrefix)))
	}
	if open {
		b.WriteString(`</fieldset>`)
	}
	return template.HTML(b.String())
}

// renderField draws one field by its type.
func renderField(s Screen, schema Schema, f Field, value string, page components.Page, idPrefix string) template.HTML {
	t, ok := FieldTypeOf(f.Type)
	if !ok {
		return ""
	}
	name := detailInput(f.Key)
	id := idPrefix + "-" + name
	hint := f.Help
	if w := f.VisibleWhen; w != nil {
		if choice, ok := schema.Field(w.Field); ok {
			labels := make([]string, 0, len(w.In))
			for _, v := range w.In {
				labels = append(labels, optionLabel(choice, v))
			}
			only := s.Labels.line("screen.visible_when", map[string]any{"field": choice.Label, "values": strings.Join(labels, ", ")})
			hint = strings.TrimSpace(only + " " + hint)
		}
	}
	var input template.HTML
	switch t.Input() {
	case InputSelect:
		input = components.Select(components.SelectProps{
			Name: name, ID: id, Label: f.Label, Value: value, Hint: hint, Required: f.Required, Page: page,
			Placeholder: s.Labels.T("control.choose"), Options: selectOptions(f),
		})
	case InputRadio:
		radios := make([]components.RadioOption, 0, len(f.Options))
		for _, o := range f.Options {
			radios = append(radios, components.RadioOption{Label: o.Label, Value: o.Value})
		}
		input = components.RadioGroup(components.RadioGroupProps{
			Name: name, ID: id, Label: f.Label, Value: value, Hint: hint, Required: f.Required, Page: page, Options: radios,
		})
	case InputCheckbox:
		input = components.Checkbox(components.CheckboxProps{
			Name: name, ID: id, Label: f.Label, Value: "1", Hint: hint, Required: f.Required, Page: page,
			Checked: page.OldOr(name, value) == "1",
		})
	case InputTextarea:
		input = components.Textarea(components.TextareaProps{
			Name: name, ID: id, Label: f.Label, Value: value, Placeholder: f.Placeholder, Hint: hint, Required: f.Required, Page: page, Rows: 3,
		})
	default:
		if masks := t.InputMasks(); len(masks) > 0 {
			input = maskedField(f, name, id, value, hint, masks, page)
		} else {
			input = components.Field(components.FieldProps{
				Name: name, ID: id, Label: f.Label, Type: t.Input(), Value: value, Placeholder: f.Placeholder,
				Hint: hint, Required: f.Required, Page: page,
			})
		}
	}
	attrs := `data-field="` + template.HTMLEscapeString(f.Key) + `" data-field-type="` + template.HTMLEscapeString(f.Type) + `"`
	if w := f.VisibleWhen; w != nil {
		attrs += ` data-visible-field="` + template.HTMLEscapeString(detailInput(w.Field)) +
			`" data-visible-in="` + template.HTMLEscapeString(strings.Join(w.In, " ")) + `"`
	}
	return template.HTML(`<div class="grid gap-2" `+attrs+`>`) + input + template.HTML(`</div>`)
}

// maskedField draws a text input that formats typing with the type's masks,
// with its label, its hint and its refusal: the masked input draws none of
// the three itself.
func maskedField(f Field, name, id, value, hint string, masks []string, page components.Page) template.HTML {
	esc := template.HTMLEscapeString
	var b strings.Builder
	b.WriteString(`<label class="label" for="` + esc(id) + `">` + esc(f.Label) + `</label>`)
	props := components.MaskedProps{Name: name, ID: id, Value: value, Placeholder: f.Placeholder, Page: page, Required: f.Required, DescribedBy: id + "-hint"}
	if len(masks) == 1 {
		props.Pattern = masks[0]
	} else {
		props.Patterns = masks
	}
	b.WriteString(string(components.Masked(props)))
	if hint != "" {
		b.WriteString(`<p class="text-muted-foreground text-sm" id="` + esc(id) + `-hint">` + esc(hint) + `</p>`)
	}
	if msg := page.FieldError(name); msg != "" {
		b.WriteString(`<p class="text-destructive text-sm" role="alert">` + esc(msg) + `</p>`)
	}
	return template.HTML(b.String())
}

// selectOptions are a field's options as a select offers them.
func selectOptions(f Field) []components.SelectOption {
	out := make([]components.SelectOption, 0, len(f.Options))
	for _, o := range f.Options {
		out = append(out, components.SelectOption{Value: o.Value, Label: o.Label})
	}
	return out
}

// PayoutDetails draws an account's values as the version it was declared
// with reads them: each field's label and its value as a person reads it,
// with a button that copies the value beside every field the version marks
// copyable when copy is true. A value under a key the version does not have
// is drawn under its key, so nothing the account holds is hidden from the
// operator.
func (s Screen) PayoutDetails(schema Schema, values map[string]string, copy bool) template.HTML {
	esc := template.HTMLEscapeString
	var b strings.Builder
	b.WriteString(`<dl class="grid gap-3 sm:grid-cols-2">`)
	drawn := map[string]bool{}
	row := func(label, shown, raw string, copyable bool) {
		b.WriteString(`<div class="grid gap-1"><dt class="text-muted-foreground text-xs">` + esc(label) + `</dt><dd class="flex items-center gap-2 font-mono text-sm break-all">` + esc(shown))
		if copy && copyable && raw != "" {
			b.WriteString(string(components.CopyButton(components.CopyButtonProps{
				Value: raw, Label: s.Labels.T("control.copy"), CopiedLabel: s.Labels.T("control.copied"), Size: "sm", Variant: "ghost", IconOnly: true,
			})))
		}
		b.WriteString(`</dd></div>`)
	}
	for _, f := range schema.Fields {
		v, ok := values[f.Key]
		drawn[f.Key] = true
		if !ok || !f.Visible(values) {
			continue
		}
		shown := v
		if t, ok := FieldTypeOf(f.Type); ok {
			shown = t.Display(f, v)
		}
		row(f.Label, shown, v, f.Copyable)
	}
	for _, key := range sortedKeys(values) {
		if !drawn[key] {
			row(key, values[key], values[key], true)
		}
	}
	b.WriteString(`</dl>`)
	return template.HTML(b.String())
}
