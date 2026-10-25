//go:build kyse

package investor

import (
	"html/template"
	"strconv"

	"github.com/arandu-io/kyse/components"

	investor "github.com/hyz-is/arandu-investor"
)

@go
// ContractsData is what the handler hands this page.
type ContractsData = investor.ContractsPageData

func contractsList(data ContractsData) components.DataTableProps {
	rows := make([]components.TableRow, 0, len(data.Contracts))
	for _, c := range data.Contracts {
		links := string(components.Link(components.LinkProps{Label: data.Labels.T("control.statement"), URL: c.StatementURL, Variant: "hover"})) +
			" · " + string(components.Link(components.LinkProps{Label: data.Labels.T("control.projection"), URL: c.ProjectionURL, Variant: "hover"}))
		if c.FileURL != "" {
			links += " · " + string(components.Link(components.LinkProps{Label: data.Labels.T("field.file"), URL: c.FileURL, Variant: "hover"}))
		}
		variant := "outline"
		if c.Active {
			variant = ""
		}
		rows = append(rows, components.TableRow{Key: c.ID, Cells: []components.TableCell{
			{Text: c.Number, SortValue: c.Number + "-" + strconv.Itoa(1000+c.Version)},
			{Text: "v" + strconv.Itoa(c.Version)},
			{Text: c.Terms},
			{Text: c.Products},
			{Text: c.Period},
			{HTML: components.Badge(components.BadgeProps{Label: c.Status, Variant: variant})},
			{HTML: template.HTML(links)},
		}})
	}
	return components.DataTableProps{
		ID: "investor-my-contracts", Label: data.Labels.T("screen.contracts_title"),
		ColumnsLabel: data.Labels.T("control.columns"), Lines: data.TableLines(), Complete: true,
		Columns: []components.TableColumn{
			{Label: data.Labels.T("field.number"), Key: "number", Sortable: true},
			{Label: data.Labels.T("field.version"), Key: "version"},
			{Label: data.Labels.T("field.share"), Key: "share"},
			{Label: data.Labels.T("field.products"), Key: "products", Hideable: true},
			{Label: data.Labels.T("field.period"), Key: "period", Hideable: true},
			{Label: data.Labels.T("field.status"), Key: "status"},
			{Label: "", Key: "links"},
		},
		Rows:  rows,
		Empty: components.EmptyProps{Title: data.Labels.T("screen.contracts_empty")},
	}
}
@endgo

@extends('layouts.app')

@section('content')
<section class="mx-auto w-full max-w-7xl px-4 py-8 sm:px-6 lg:px-8">
	<header class="flex flex-wrap items-end justify-between gap-4">
		<h1 class="text-2xl font-semibold tracking-tight">{{ .Labels.T("screen.contracts_title") }}</h1>
		<a class="btn" data-variant="outline" data-size="sm" href="{{ .URLs.Me() }}">{{ .Labels.T("control.back") }}</a>
	</header>
	<div class="mt-6">{!! components.DataTable(contractsList(.)) !!}</div>
</section>
@endsection
