//go:build kyse

package admin

import (
	"strconv"

	"github.com/arandu-io/kyse/components"

	investor "github.com/hyz-is/arandu-investor"
)

@go
// PayoutMethodsData is what the handler hands this page.
type PayoutMethodsData = investor.AdminPayoutMethodsPageData

func methodVariant(key string) string {
	switch key {
	case "active":
		return ""
	case "inactive":
		return "secondary"
	}
	return "outline"
}

// methodsTable is every payout method: few enough to be the whole list.
func methodsTable(data PayoutMethodsData) components.DataTableProps {
	rows := make([]components.TableRow, 0, len(data.Rows))
	for _, m := range data.Rows {
		version := "—"
		if m.Version > 0 {
			version = "v" + strconv.Itoa(m.Version)
		}
		if m.HasDraft {
			version += " · " + data.Labels.T("builder.draft")
		}
		rows = append(rows, components.TableRow{Key: m.ID, Cells: []components.TableCell{
			{HTML: components.Link(components.LinkProps{Label: m.Name, URL: m.URL, Variant: "hover"}), SortValue: m.Name},
			{Text: m.Slug},
			{HTML: components.Badge(components.BadgeProps{Label: m.Status, Variant: methodVariant(m.StatusKey)}), SortValue: m.StatusKey},
			{Text: version},
			{Text: strconv.Itoa(m.Accounts), SortValue: strconv.Itoa(100000 + m.Accounts)},
			{Text: strconv.Itoa(m.Investors), SortValue: strconv.Itoa(100000 + m.Investors)},
		}})
	}
	return components.DataTableProps{
		ID: "investor-payout-methods", Label: data.Labels.T("screen.payout_methods_title"),
		ColumnsLabel: data.Labels.T("control.columns"), Lines: data.TableLines(), Complete: true, PageSize: 50,
		SearchName: "q", SearchPlaceholder: data.Labels.T("control.search_placeholder"),
		SearchLabel: data.SearchLabel(data.Labels.T("screen.payout_methods_title")),
		Columns: []components.TableColumn{
			{Label: data.Labels.T("field.name"), Key: "name", Sortable: true},
			{Label: data.Labels.T("field.slug"), Key: "slug", Sortable: true},
			{Label: data.Labels.T("field.status"), Key: "status", Sortable: true},
			{Label: data.Labels.T("field.version"), Key: "version"},
			{Label: data.Labels.T("field.accounts"), Key: "accounts", Sortable: true, Align: "end"},
			{Label: data.Labels.T("noun.investors"), Key: "investors", Sortable: true, Align: "end", Hideable: true},
		},
		Rows:  rows,
		Empty: components.EmptyProps{Title: data.Labels.T("screen.methods_empty")},
	}
}
@endgo

@extends('layouts.app')

@section('content')
<section class="mx-auto w-full max-w-7xl px-4 py-8 sm:px-6 lg:px-8">
	{!! .AdminNav("payout_methods") !!}

	<header class="mt-6">
		<h1 class="text-2xl font-semibold tracking-tight">{{ .Labels.T("screen.payout_methods_title") }}</h1>
		<p class="text-muted-foreground mt-1 max-w-prose text-sm">{{ .Labels.T("screen.payout_methods_lead") }}</p>
	</header>

	<div class="mt-6">{!! components.DataTable(methodsTable(.)) !!}</div>

	<form class="card mt-8 grid gap-3 p-5" method="post" action="{{ .StoreURL }}">
		@csrf
		<h2 class="text-base font-semibold">{{ .Labels.T("screen.new_method") }}</h2>
		<p class="text-muted-foreground text-sm">{{ .Labels.T("screen.new_method_lead") }}</p>
		<div class="grid gap-3 sm:grid-cols-2 lg:grid-cols-4">
			{!! components.Field(components.FieldProps{Name: "name", Label: .Labels.T("field.name"), Required: true, Page: .Form()}) !!}
			{!! components.Field(components.FieldProps{Name: "slug", Label: .Labels.T("field.slug"), Hint: .Labels.T("screen.slug_hint"), Required: true, Page: .Form()}) !!}
			{!! components.Select(components.SelectProps{Name: "icon", Label: .Labels.T("field.icon"), Options: .IconOptions(), Value: "other", Required: true, Page: .Form()}) !!}
			{!! components.Field(components.FieldProps{Name: "position", Label: .Labels.T("field.position"), Type: "number", Value: "10", Page: .Form()}) !!}
		</div>
		{!! components.Field(components.FieldProps{Name: "description", Label: .Labels.T("field.description"), Page: .Form()}) !!}
		<div>{!! components.Button(components.ButtonProps{Label: .Labels.T("control.create_method"), Type: "submit"}) !!}</div>
	</form>
</section>
@endsection
