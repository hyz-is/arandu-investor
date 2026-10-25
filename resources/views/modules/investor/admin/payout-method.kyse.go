//go:build kyse

package admin

import (
	"html/template"
	"strconv"
	"strings"

	"github.com/arandu-io/kyse/components"

	investor "github.com/hyz-is/arandu-investor"
)

@go
// PayoutMethodData is what the handler hands this page.
type PayoutMethodData = investor.AdminPayoutMethodPageData

// fieldsTable is the draft's fields in order, each with its controls: move
// up or down, edit, remove.
func fieldsTable(data PayoutMethodData) components.DataTableProps {
	rows := make([]components.TableRow, 0, len(data.Fields))
	for _, f := range data.Fields {
		controls := template.HTML(`<div class="flex flex-wrap items-center gap-1">`)
		if !f.First {
			controls += data.CellForm(f.MoveURL, data.Labels.T("control.move_up"), "ghost", investor.CellInput{Name: "direction", Type: "hidden", Value: "up"})
		}
		if !f.Last {
			controls += data.CellForm(f.MoveURL, data.Labels.T("control.move_down"), "ghost", investor.CellInput{Name: "direction", Type: "hidden", Value: "down"})
		}
		controls += components.Link(components.LinkProps{Label: data.Labels.T("control.edit"), URL: f.EditURL, Variant: "hover"})
		controls += template.HTML(`<details><summary class="btn cursor-pointer" data-variant="ghost" data-size="sm">`) +
			template.HTML(template.HTMLEscapeString(data.Labels.T("control.remove"))) + template.HTML(`</summary>`) +
			data.CellForm(f.RemoveURL, data.Labels.T("control.confirm_remove"), "destructive", investor.CellInput{Name: "_method", Type: "hidden", Value: "DELETE"}) +
			template.HTML(`</details></div>`)
		rows = append(rows, components.TableRow{Key: f.Key, Cells: []components.TableCell{
			{Text: f.Label},
			{Text: f.Key},
			{Text: f.TypeLabel},
			{Text: f.Summary},
			{HTML: controls},
		}})
	}
	return components.DataTableProps{
		ID: "investor-method-fields", Label: data.Labels.T("screen.method_fields"),
		Lines: data.TableLines(), Complete: true,
		Columns: []components.TableColumn{
			{Label: data.Labels.T("field.label"), Key: "label"},
			{Label: data.Labels.T("field.key"), Key: "key"},
			{Label: data.Labels.T("field.type"), Key: "type"},
			{Label: data.Labels.T("field.details"), Key: "summary"},
			{Label: data.Labels.T("field.actions"), Key: "actions"},
		},
		Rows:  rows,
		Empty: components.EmptyProps{Title: data.Labels.T("screen.fields_empty"), Message: data.Labels.T("screen.fields_empty_lead")},
	}
}

func checked(name, label string, on bool) template.HTML {
	return components.Checkbox(components.CheckboxProps{Name: name, ID: "builder-" + name, Label: label, Value: "1", Checked: on})
}

// fieldForm is the form of one field: the properties every field has, and
// those its type reads. The key is written once, when the field is added.
func fieldForm(data PayoutMethodData, f investor.Field, action string, editing bool) template.HTML {
	l := data.Labels
	var b strings.Builder
	b.WriteString(`<form class="grid gap-3" method="post" action="` + template.HTMLEscapeString(action) + `">`)
	b.WriteString(`<input type="hidden" name="_token" value="` + template.HTMLEscapeString(data.CSRFToken()) + `">`)
	b.WriteString(`<input type="hidden" name="type" value="` + template.HTMLEscapeString(f.Type) + `">`)
	if editing {
		b.WriteString(`<input type="hidden" name="_method" value="PUT">`)
	}
	b.WriteString(`<div class="grid gap-3 sm:grid-cols-2">`)
	if editing {
		b.WriteString(string(components.Field(components.FieldProps{Name: "key_shown", ID: "builder-key", Label: l.T("field.key"), Value: f.Key, Hint: l.T("screen.key_fixed")})))
	} else {
		b.WriteString(string(components.Field(components.FieldProps{Name: "key", ID: "builder-key", Label: l.T("field.key"), Hint: l.T("screen.key_hint"), Required: true, Page: data.Form()})))
	}
	b.WriteString(string(components.Field(components.FieldProps{Name: "label", ID: "builder-label", Label: l.T("field.label"), Value: f.Label, Required: true, Page: data.Form()})))
	b.WriteString(string(components.Field(components.FieldProps{Name: "placeholder", ID: "builder-placeholder", Label: l.T("field.placeholder"), Value: f.Placeholder, Page: data.Form()})))
	b.WriteString(string(components.Field(components.FieldProps{Name: "group", ID: "builder-group", Label: l.T("field.group"), Value: f.Group, Hint: l.T("screen.group_hint"), Page: data.Form()})))
	b.WriteString(`</div>`)
	b.WriteString(string(components.Field(components.FieldProps{Name: "help", ID: "builder-help", Label: l.T("field.help"), Value: f.Help, Page: data.Form()})))
	if investor.TypeTakes(f.Type, "options") {
		b.WriteString(string(components.Textarea(components.TextareaProps{Name: "options", ID: "builder-options", Label: l.T("field.options"),
			Value: investor.OptionsText(f), Hint: l.T("screen.options_hint"), Rows: 5, Page: data.Form()})))
	}
	if investor.TypeTakes(f.Type, "lengths") {
		b.WriteString(`<div class="grid gap-3 sm:grid-cols-2">`)
		b.WriteString(string(components.Field(components.FieldProps{Name: "min_length", ID: "builder-min-length", Label: l.T("field.min_length"), Type: "number", Value: investor.LengthText(f.Validator.MinLength), Page: data.Form()})))
		b.WriteString(string(components.Field(components.FieldProps{Name: "max_length", ID: "builder-max-length", Label: l.T("field.max_length"), Type: "number", Value: investor.LengthText(f.Validator.MaxLength), Page: data.Form()})))
		b.WriteString(`</div>`)
	}
	if investor.TypeTakes(f.Type, "bounds") {
		b.WriteString(`<div class="grid gap-3 sm:grid-cols-2">`)
		b.WriteString(string(components.Field(components.FieldProps{Name: "min", ID: "builder-min", Label: l.T("field.min"), Type: "number", Value: investor.IntText(f.Validator.Min), Page: data.Form()})))
		b.WriteString(string(components.Field(components.FieldProps{Name: "max", ID: "builder-max", Label: l.T("field.max"), Type: "number", Value: investor.IntText(f.Validator.Max), Page: data.Form()})))
		b.WriteString(`</div>`)
	}
	if investor.TypeTakes(f.Type, "pattern") {
		b.WriteString(string(components.Field(components.FieldProps{Name: "pattern", ID: "builder-pattern", Label: l.T("field.pattern"), Value: f.Validator.Pattern,
			Hint: l.T("screen.pattern_hint"), Required: true, Page: data.Form()})))
	}
	if investor.TypeTakes(f.Type, "sibling") {
		b.WriteString(string(components.Select(components.SelectProps{Name: "sibling", ID: "builder-sibling", Label: l.T("field.sibling"), Value: f.Validator.Sibling,
			Options: data.ChoiceFieldOptions(data.Draft, f.Key), Placeholder: l.T("control.choose"), Hint: l.T("screen.sibling_hint"), Required: true, Page: data.Form()})))
	}
	visibleField, visibleIn := "", ""
	if f.VisibleWhen != nil {
		visibleField, visibleIn = f.VisibleWhen.Field, strings.Join(f.VisibleWhen.In, ", ")
	}
	if choices := data.ChoiceFieldOptions(data.Draft, f.Key); len(choices) > 0 {
		b.WriteString(`<div class="grid gap-3 sm:grid-cols-2">`)
		b.WriteString(string(components.Select(components.SelectProps{Name: "visible_field", ID: "builder-visible-field", Label: l.T("field.visible_field"),
			Value: visibleField, Options: choices, Placeholder: l.T("screen.always_visible"), Page: data.Form()})))
		b.WriteString(string(components.Field(components.FieldProps{Name: "visible_in", ID: "builder-visible-in", Label: l.T("field.visible_in"),
			Value: visibleIn, Hint: l.T("screen.visible_in_hint"), Page: data.Form()})))
		b.WriteString(`</div>`)
	}
	b.WriteString(`<div class="flex flex-wrap gap-4">`)
	b.WriteString(string(checked("required", l.T("field.required"), f.Required)))
	b.WriteString(string(checked("masked_in_lists", l.T("field.masked_in_lists"), f.MaskedInLists)))
	b.WriteString(string(checked("copyable", l.T("field.copyable"), f.Copyable)))
	b.WriteString(`</div>`)
	label := l.T("control.add_field")
	if editing {
		label = l.T("control.save")
	}
	b.WriteString(`<div>` + string(components.Button(components.ButtonProps{Label: label, Type: "submit"})) + `</div></form>`)
	return template.HTML(b.String())
}

func newField(data PayoutMethodData) investor.Field { return investor.Field{Type: data.NewType} }

func labelField(data PayoutMethodData, key string) bool {
	for _, k := range data.LabelFields {
		if k == key {
			return true
		}
	}
	return false
}

func changesTable(data PayoutMethodData) components.DataTableProps {
	rows := make([]components.TableRow, 0, len(data.Changes))
	for _, c := range data.Changes {
		rows = append(rows, components.TableRow{Key: c.KindKey + "-" + c.Key, Cells: []components.TableCell{
			{Text: c.Label + " (" + c.Key + ")"}, {Text: c.Kind}, {Text: c.Properties},
		}})
	}
	return components.DataTableProps{
		ID: "investor-method-changes", Label: data.Labels.T("screen.publish_changes"), Lines: data.TableLines(), Complete: true,
		Columns: []components.TableColumn{
			{Label: data.Labels.T("field.label"), Key: "field"},
			{Label: data.Labels.T("field.change"), Key: "kind"},
			{Label: data.Labels.T("field.details"), Key: "properties"},
		},
		Rows: rows, Empty: components.EmptyProps{Title: data.Labels.T("screen.publish_no_changes")},
	}
}

func versionLabel(v investor.VersionRow) string { return "v" + strconv.Itoa(v.Version) }
func count(n int) string                       { return strconv.Itoa(n) }
@endgo

@extends('layouts.app')

@section('content')
<section class="mx-auto w-full max-w-7xl px-4 py-8 sm:px-6 lg:px-8">
	{!! .AdminNav("payout_methods") !!}

	<header class="mt-6 flex flex-wrap items-start justify-between gap-4">
		<div>
			<p class="text-muted-foreground text-xs font-medium uppercase tracking-wide">{{ .Labels.T("screen.payout_method_title") }} · <span class="font-mono">{{ .Method.Slug }}</span></p>
			<h1 class="mt-1 text-2xl font-semibold tracking-tight">{{ .Method.Name }}</h1>
			<p class="text-muted-foreground mt-1 text-sm">{{ .Method.Status }} · {{ .Labels.T("field.accounts") }}: {{ count(.Accounts) }} · {{ .Labels.T("noun.investors") }}: {{ count(.Investors) }}</p>
		</div>
		<div class="flex flex-wrap items-center gap-2">
			@if(.CanActivate)
				<form method="post" action="{{ .ActivationURL }}">
					@csrf
					{!! components.Button(components.ButtonProps{Label: .Labels.T("control.activate"), Type: "submit", Size: "sm"}) !!}
				</form>
			@endif
			@if(.Active)
				<details class="relative">
					<summary class="btn cursor-pointer" data-variant="destructive" data-size="sm">{{ .Labels.T("control.deactivate") }}</summary>
					<div class="card mt-2 grid w-72 gap-2 p-3 text-sm">
						<p>{{ .Labels.T("screen.deactivate_impact") }} {{ .Labels.T("field.accounts") }}: {{ count(.Accounts) }} · {{ .Labels.T("noun.investors") }}: {{ count(.Investors) }}.</p>
						@if(.OpenWithdrawals > 0)
							<p class="text-destructive">{{ .Labels.T("screen.deactivate_blocked") }} ({{ count(.OpenWithdrawals) }})</p>
						@else
							<form method="post" action="{{ .ActivationURL }}">
								@csrf
								<input type="hidden" name="_method" value="DELETE">
								{!! components.Button(components.ButtonProps{Label: .Labels.T("control.confirm_deactivate"), Type: "submit", Variant: "destructive", Size: "sm"}) !!}
							</form>
						@endif
					</div>
				</details>
			@endif
		</div>
	</header>

	<div class="mt-6 grid gap-6 lg:grid-cols-3">
		<div class="grid content-start gap-6 lg:col-span-2">
			<div>
				<h2 class="text-lg font-semibold">{{ .Labels.T("screen.method_fields") }}</h2>
				@if(.HasDraft)
					<p class="text-muted-foreground mt-1 text-sm">{{ .Labels.T("screen.draft_note") }}</p>
				@else
					<p class="text-muted-foreground mt-1 text-sm">{{ .Labels.T("screen.no_draft_note") }}</p>
				@endif
				<div class="mt-3">{!! components.DataTable(fieldsTable(.)) !!}</div>
			</div>

			@if(.Editing != nil)
				<div class="card grid gap-3 p-5" id="field-form">
					<h3 class="text-base font-semibold">{{ .Labels.T("screen.edit_field") }} · {{ .Editing.Label }} ({{ .Editing.TypeLabel }})</h3>
					{!! fieldForm(., .Editing.Field, .Editing.UpdateURL, true) !!}
				</div>
			@endif

			<div class="card grid gap-3 p-5" id="new-field">
				<h3 class="text-base font-semibold">{{ .Labels.T("screen.new_field") }}</h3>
				<form class="flex flex-wrap items-end gap-2" method="get" action="{{ .URL }}#new-field">
					{!! components.Select(components.SelectProps{Name: "type", ID: "builder-new-type", Label: .Labels.T("field.type"), Value: .NewType, Options: .FieldTypeOptions(), Placeholder: .Labels.T("control.choose")}) !!}
					{!! components.Button(components.ButtonProps{Label: .Labels.T("control.choose_type"), Type: "submit", Variant: "outline"}) !!}
				</form>
				@if(.NewType != "")
					{!! fieldForm(., newField(.), .FieldsURL, false) !!}
				@endif
			</div>

			<form class="card grid gap-3 p-5" method="post" action="{{ .RulesURL }}">
				@csrf
				<input type="hidden" name="_method" value="PUT">
				<h3 class="text-base font-semibold">{{ .Labels.T("screen.method_rules") }}</h3>
				{!! checked("holder_must_match", .Labels.T("field.holder_must_match"), .HolderMustMatch) !!}
				{!! components.Select(components.SelectProps{Name: "proof", ID: "builder-proof", Label: .Labels.T("field.proof"), Value: .Proof, Options: .ProofOptions(), Hint: .Labels.T("screen.proof_hint"), Required: true, Page: .Form()}) !!}
				{!! components.Field(components.FieldProps{Name: "label_prefix", ID: "builder-label-prefix", Label: .Labels.T("field.label_prefix"), Value: .LabelPrefix, Page: .Form()}) !!}
				<fieldset class="grid gap-2">
					<legend class="text-sm font-medium">{{ .Labels.T("field.label_fields") }}</legend>
					@foreach(.Fields as field)
						<label class="flex items-center gap-2 text-sm">
							@if(labelField(., field.Key))
								<input type="checkbox" class="input" name="label_fields" value="{{ field.Key }}" checked>
							@else
								<input type="checkbox" class="input" name="label_fields" value="{{ field.Key }}">
							@endif
							{{ field.Label }}
						</label>
					@endforeach
				</fieldset>
				<div>{!! components.Button(components.ButtonProps{Label: .Labels.T("control.save"), Type: "submit", Variant: "outline"}) !!}</div>
			</form>

			<div class="card grid gap-3 p-5">
				<h3 class="text-base font-semibold">{{ .Labels.T("screen.preview") }}</h3>
				<p class="text-muted-foreground text-sm">{{ .Labels.T("screen.preview_lead") }}</p>
				<div class="grid gap-3 rounded-lg border border-dashed p-4" aria-disabled="true">{!! .PayoutPreview(.Draft) !!}</div>
			</div>
		</div>

		<aside class="grid content-start gap-6">
			<form class="card grid gap-3 p-5" method="post" action="{{ .UpdateURL }}">
				@csrf
				<input type="hidden" name="_method" value="PUT">
				<h3 class="text-base font-semibold">{{ .Labels.T("screen.method_info") }}</h3>
				{!! components.Field(components.FieldProps{Name: "name", ID: "method-name", Label: .Labels.T("field.name"), Value: .Method.Name, Required: true, Page: .Form()}) !!}
				{!! components.Field(components.FieldProps{Name: "description", ID: "method-description", Label: .Labels.T("field.description"), Value: .Method.Description, Page: .Form()}) !!}
				{!! components.Select(components.SelectProps{Name: "icon", ID: "method-icon", Label: .Labels.T("field.icon"), Value: .Method.Icon, Options: .IconOptions(), Required: true, Page: .Form()}) !!}
				{!! components.Field(components.FieldProps{Name: "position", ID: "method-position", Label: .Labels.T("field.position"), Type: "number", Value: count(.Method.Position), Page: .Form()}) !!}
				<div>{!! components.Button(components.ButtonProps{Label: .Labels.T("control.save"), Type: "submit", Variant: "outline"}) !!}</div>
			</form>

			<div class="card grid gap-3 p-5">
				<h3 class="text-base font-semibold">{{ .Labels.T("screen.publish_title") }}</h3>
				<p class="text-muted-foreground text-sm">{{ .Labels.T("screen.publish_lead") }} {{ .Labels.T("field.accounts") }}: {{ count(.Accounts) }} · {{ .Labels.T("noun.investors") }}: {{ count(.Investors) }}.</p>
				@if(.HasDraft)
					{!! components.DataTable(changesTable(.)) !!}
					@foreach(.Rules as rule)
						<p class="text-sm">{{ rule }}</p>
					@endforeach
				@endif
				@if(len(.Problems) > 0)
					<ul class="text-destructive grid gap-1 text-sm">
						@foreach(.Problems as problem)
							<li>{{ problem }}</li>
						@endforeach
					</ul>
				@endif
				@if(.CanPublish)
					<details>
						<summary class="btn cursor-pointer" data-size="sm">{{ .Labels.T("control.publish") }}</summary>
						<form class="mt-2 grid gap-2" method="post" action="{{ .PublishURL }}">
							@csrf
							<p class="text-sm">{{ .Labels.T("screen.publish_confirm") }}</p>
							{!! components.Button(components.ButtonProps{Label: .Labels.T("control.confirm_publish"), Type: "submit", Size: "sm"}) !!}
						</form>
					</details>
				@endif
			</div>

			<div class="card grid gap-2 p-5">
				<h3 class="text-base font-semibold">{{ .Labels.T("screen.versions_title") }}</h3>
				@if(len(.Versions) == 0)
					<p class="text-muted-foreground text-sm">{{ .Labels.T("screen.versions_empty") }}</p>
				@else
					<ul class="grid gap-1 text-sm">
						@foreach(.Versions as version)
							<li>{{ versionLabel(version) }} · {{ version.PublishedAt }} · {{ count(version.Fields) }} {{ .Labels.T("screen.fields_count") }}</li>
						@endforeach
					</ul>
				@endif
			</div>
		</aside>
	</div>
</section>
@endsection
