//go:build kyse

package admin

import (
	"html/template"
	"strconv"

	"github.com/arandu-io/kyse/components"

	investor "github.com/hyz-is/arandu-investor"
)

@go
// IntegrationsData is what the handler hands this page.
type IntegrationsData = investor.AdminIntegrationsPageData

func integrationsTable(data IntegrationsData) components.DataTableProps {
	rows := make([]components.TableRow, 0, len(data.Rows))
	for _, i := range data.Rows {
		actions := template.HTML("")
		if i.Active {
			actions = template.HTML(`<div class="flex flex-wrap items-center gap-1">`) +
				template.HTML(`<details><summary class="btn cursor-pointer" data-variant="outline" data-size="sm">`) +
				template.HTML(template.HTMLEscapeString(data.Labels.T("control.rotate_secret"))) + template.HTML(`</summary>`) +
				data.CellForm(i.RotateURL, data.Labels.T("control.confirm_rotate"), "") + template.HTML(`</details>`) +
				template.HTML(`<details><summary class="btn cursor-pointer" data-variant="ghost" data-size="sm">`) +
				template.HTML(template.HTMLEscapeString(data.Labels.T("control.deactivate"))) + template.HTML(`</summary>`) +
				data.CellForm(i.DisableURL, data.Labels.T("control.confirm_deactivate"), "destructive", investor.CellInput{Name: "_method", Type: "hidden", Value: "DELETE"}) +
				template.HTML(`</details></div>`)
		}
		rows = append(rows, components.TableRow{Key: i.ID, Cells: []components.TableCell{
			{Text: i.Name},
			{Text: i.Endpoint},
			{HTML: components.Badge(components.BadgeProps{Label: i.Status, Variant: map[bool]string{true: "", false: "secondary"}[i.Active]})},
			{Text: i.Created},
			{HTML: actions},
		}})
	}
	return components.DataTableProps{
		ID: "investor-integrations", Label: data.Labels.T("screen.integrations_title"), Lines: data.TableLines(), Complete: true,
		Columns: []components.TableColumn{
			{Label: data.Labels.T("field.name"), Key: "name"},
			{Label: data.Labels.T("field.endpoint"), Key: "endpoint"},
			{Label: data.Labels.T("field.status"), Key: "status"},
			{Label: data.Labels.T("field.date"), Key: "created"},
			{Label: data.Labels.T("field.actions"), Key: "actions"},
		},
		Rows: rows, Empty: components.EmptyProps{Title: data.Labels.T("screen.integrations_empty"), Message: data.Labels.T("screen.integrations_empty_lead")},
	}
}

func callsTable(data IntegrationsData) components.DataTableProps {
	rows := make([]components.TableRow, 0, len(data.Calls))
	for _, c := range data.Calls {
		action := template.HTML("")
		if c.Failed {
			action = data.CellForm(c.ReprocessURL, data.Labels.T("control.reprocess"), "outline")
		}
		rows = append(rows, components.TableRow{Key: c.ID, Cells: []components.TableCell{
			{Text: c.At}, {Text: c.Integration}, {Text: c.Receiver},
			{HTML: components.Badge(components.BadgeProps{Label: c.Status, Variant: map[bool]string{true: "destructive", false: "outline"}[c.Failed]})},
			{Text: strconv.Itoa(c.Attempts)}, {Text: c.Exception}, {HTML: action},
		}})
	}
	return components.DataTableProps{
		ID: "investor-integration-calls", Label: data.Labels.T("screen.calls_title"), Lines: data.TableLines(), Complete: true, PageSize: 25,
		Columns: []components.TableColumn{
			{Label: data.Labels.T("field.date"), Key: "at"},
			{Label: data.Labels.T("noun.integration"), Key: "integration"},
			{Label: data.Labels.T("field.receiver"), Key: "receiver", Hideable: true},
			{Label: data.Labels.T("field.status"), Key: "status"},
			{Label: data.Labels.T("field.attempts"), Key: "attempts", Align: "end"},
			{Label: data.Labels.T("field.error"), Key: "error", Hideable: true},
			{Label: "", Key: "action"},
		},
		Rows: rows, Empty: components.EmptyProps{Title: data.Labels.T("screen.calls_empty")},
	}
}
@endgo

@extends('layouts.app')

@section('content')
<section class="mx-auto w-full max-w-7xl px-4 py-8 sm:px-6 lg:px-8">
	{!! .AdminNav("integrations") !!}

	<header class="mt-6">
		<h1 class="text-2xl font-semibold tracking-tight">{{ .Labels.T("screen.integrations_title") }}</h1>
		<p class="text-muted-foreground mt-1 max-w-prose text-sm">{{ .Labels.T("screen.integrations_lead") }}</p>
	</header>

	@if(.Secret != "")
		<div class="card border-primary mt-6 grid gap-2 p-5" role="status">
			<h2 class="text-base font-semibold">{{ .Labels.T("screen.secret_title") }} · {{ .SecretFor }}</h2>
			<p class="text-sm">{{ .Labels.T("screen.secret_once") }}</p>
			<p class="flex items-center gap-2 font-mono text-sm break-all"><span id="integration-secret">{{ .Secret }}</span>
				{!! components.CopyButton(components.CopyButtonProps{SourceID: "integration-secret", Label: .Labels.T("control.copy"), CopiedLabel: .Labels.T("control.copied"), Size: "sm", Variant: "outline"}) !!}</p>
		</div>
	@endif

	@if(!.KeyWired)
		<div class="mt-6">{!! components.Alert(components.AlertProps{Variant: "destructive", Title: .Labels.T("screen.integrations_no_key")}) !!}</div>
	@endif

	<div class="mt-6">{!! components.DataTable(integrationsTable(.)) !!}</div>

	<form class="card mt-6 flex flex-wrap items-end gap-3 p-5" method="post" action="{{ .StoreURL }}">
		@csrf
		{!! components.Field(components.FieldProps{Name: "name", Label: .Labels.T("screen.new_integration"), Placeholder: "api.olhodeaguia.com", Required: true, Page: .Form()}) !!}
		{!! components.Button(components.ButtonProps{Label: .Labels.T("control.create_integration"), Type: "submit"}) !!}
	</form>

	<div class="mt-8">
		<h2 class="text-lg font-semibold">{{ .Labels.T("screen.calls_title") }}</h2>
		@if(!.CallsWired)
			<p class="text-muted-foreground mt-1 text-sm">{{ .Labels.T("screen.calls_not_wired") }}</p>
		@else
			{!! components.DataTable(callsTable(.)) !!}
		@endif
	</div>
</section>
@endsection
