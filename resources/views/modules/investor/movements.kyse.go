//go:build kyse

package investor

import (
	"github.com/arandu-io/kyse/components"

	investor "github.com/hyz-is/arandu-investor"
)

@go
// MovementsData is what the handler hands this page.
type MovementsData = investor.MovementsPageData

func chosen(v string) []string {
	if v == "" {
		return nil
	}
	return []string{v}
}

// movementsTable is the entries of the investor's contracts, paged,
// filtered and searched by the server. Under a contract that hides the
// costs it carries no fee and no cost.
func movementsTable(data MovementsData) components.DataTableProps {
	rows := make([]components.TableRow, 0, len(data.Rows))
	for _, r := range data.Rows {
		cells := []components.TableCell{{Text: r.Day}, {Text: r.Kind}, {Text: r.Product}, {Text: r.Gross}}
		if data.ShowCosts {
			cells = append(cells, components.TableCell{Text: r.Fee}, components.TableCell{Text: r.Cost})
		}
		cells = append(cells, components.TableCell{Text: r.Period}, components.TableCell{Text: r.PublicRef})
		rows = append(rows, components.TableRow{Key: r.ID, Cells: cells})
	}
	columns := []components.TableColumn{
		{Label: data.Labels.T("field.occurred_on"), Key: "day"},
		{Label: data.Labels.T("field.kind"), Key: "kind"},
		{Label: data.Labels.T("field.product"), Key: "product", Hideable: true},
		{Label: data.Labels.T("field.revenue"), Key: "gross", Align: "end"},
	}
	if data.ShowCosts {
		columns = append(columns,
			components.TableColumn{Label: data.Labels.T("field.fee"), Key: "fee", Hideable: true, Align: "end"},
			components.TableColumn{Label: data.Labels.T("field.cost_share"), Key: "cost", Hideable: true, Align: "end"})
	}
	columns = append(columns,
		components.TableColumn{Label: data.Labels.T("field.closing_period"), Key: "period", Hideable: true},
		components.TableColumn{Label: data.Labels.T("field.public_ref"), Key: "ref"})
	return components.DataTableProps{
		ID: "investor-movements", Label: data.Labels.T("screen.movements_title"), URL: data.URL,
		Caption: data.Labels.T("screen.movements_lead"), ColumnsLabel: data.Labels.T("control.columns"), Lines: data.TableLines(),
		Query: data.Query, SearchName: "q", SearchPlaceholder: data.Labels.T("screen.movements_search"),
		SearchLabel: data.SearchLabel(data.Labels.T("screen.movements_title")),
		Filters: []components.DataTableFilter{
			{Key: "kind", Label: data.Labels.T("field.kind"), Options: data.KindOptions, Selected: chosen(data.Kind)},
			{Key: "product", Label: data.Labels.T("field.product"), Options: data.ProductOptions, Selected: chosen(data.Product)},
			{Key: "period", Label: data.Labels.T("field.closing_period"), Options: data.PeriodOptions, Selected: chosen(data.Period)},
		},
		Page: data.CurrentPage, Pages: data.Pages, Total: data.Total,
		Columns: columns, Rows: rows,
		Empty: components.EmptyProps{Title: data.Labels.T("screen.movements_empty")},
	}
}
@endgo

@extends('layouts.app')

@section('content')
<section class="mx-auto w-full max-w-7xl px-4 py-8 sm:px-6 lg:px-8">
	<header class="flex flex-wrap items-end justify-between gap-4">
		<div>
			<h1 class="text-2xl font-semibold tracking-tight">{{ .Labels.T("screen.movements_title") }}</h1>
			<p class="text-muted-foreground mt-1 max-w-prose text-sm">{{ .Labels.T("screen.movements_lead") }}</p>
		</div>
		<a class="btn" data-variant="outline" data-size="sm" href="{{ .URLs.Me() }}">{{ .Labels.T("control.back") }}</a>
	</header>
	<div class="mt-6">{!! components.DataTable(movementsTable(.)) !!}</div>
</section>
@endsection
