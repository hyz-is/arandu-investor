//go:build kyse

package investor

import (
	"github.com/arandu-io/kyse/components"

	investor "github.com/hyz-is/arandu-investor"
)

@go
// StatementData is what the handler hands this page.
type StatementData = investor.StatementPageData

func statementTable(data StatementData) components.DataTableProps {
	rows := make([]components.TableRow, 0, len(data.Rows))
	for _, r := range data.Rows {
		cells := []components.TableCell{
			{Text: r.Day, SortValue: r.DaySortValue},
			{Text: r.Kind},
			{Text: r.Product},
			{Text: r.PublicRef},
			{Text: r.Gross, SortValue: r.GrossSort},
		}
		if data.ShowCosts {
			cost := r.Cost
			if r.Estimate {
				cost += " *"
			}
			fee := r.Fee
			if r.FeeDetail != "" {
				fee += " (" + r.FeeDetail + ")"
			}
			cells = append(cells,
				components.TableCell{Text: fee, SortValue: r.FeeSort},
				components.TableCell{Text: cost, SortValue: r.CostSort},
				components.TableCell{Text: r.Net, SortValue: r.NetSort})
		}
		rows = append(rows, components.TableRow{Key: r.ID, Cells: cells})
	}
	columns := []components.TableColumn{
		{Label: data.Labels.T("field.occurred_on"), Key: "day", Sortable: true},
		{Label: data.Labels.T("field.kind"), Key: "kind", Sortable: true},
		{Label: data.Labels.T("field.product"), Key: "product", Sortable: true, Hideable: true},
		{Label: data.Labels.T("field.public_ref"), Key: "ref", Hideable: true},
		{Label: data.Labels.T("field.gross"), Key: "gross", Sortable: true, Align: "end"},
	}
	lead := data.Labels.T("screen.statement_revenue_lead")
	if data.ShowCosts {
		lead = data.Labels.T("screen.statement_lead")
		columns = append(columns,
			components.TableColumn{Label: data.Labels.T("field.fee"), Key: "fee", Sortable: true, Hideable: true, Align: "end"},
			components.TableColumn{Label: data.Labels.T("field.cost_share"), Key: "cost", Sortable: true, Hideable: true, Align: "end"},
			components.TableColumn{Label: data.Labels.T("field.line_net"), Key: "net", Sortable: true, Align: "end"})
	}
	return components.DataTableProps{
		ID: "investor-statement", Label: data.Labels.T("screen.statement_title"), URL: data.URL,
		Caption: lead, ColumnsLabel: data.Labels.T("control.columns"),
		Lines: data.TableLines(), Complete: true, PageSize: 50, PageSizes: []int{25, 50, 100, 500},
		SearchName: "q", SearchPlaceholder: data.Labels.T("control.search_placeholder"),
		SearchLabel: data.SearchLabel(data.Labels.T("screen.statement_title")),
		Columns: columns,
		Rows:    rows,
		Empty:   components.EmptyProps{Title: data.Labels.T("screen.statement_empty")},
	}
}

// statementKinds are the kinds the filter offers: the ones that bring
// revenue in when the costs are hidden, every kind otherwise.
func statementKinds(data StatementData) []components.SelectOption {
	if data.ShowCosts {
		return data.KindOptions()
	}
	return data.RevenueKindOptions()
}
@endgo

@extends('layouts.app')

@section('content')
<section class="mx-auto w-full max-w-7xl px-4 py-8 sm:px-6 lg:px-8">
	<header class="flex flex-wrap items-start justify-between gap-4">
		<div>
			<p class="text-muted-foreground text-xs font-medium uppercase tracking-wide">{{ .Labels.T("noun.contract") }} {{ .Contract.Number }} · v{{ .Contract.Version }} · {{ .Contract.Terms }}</p>
			<h1 class="mt-1 text-2xl font-semibold tracking-tight">{{ .Labels.T("screen.statement_title") }}</h1>
			@if(.ShowCosts)
				<p class="text-muted-foreground mt-1 max-w-prose text-sm">{{ .Labels.T("screen.statement_lead") }}</p>
			@else
				<p class="text-muted-foreground mt-1 max-w-prose text-sm">{{ .Labels.T("screen.statement_revenue_lead") }}</p>
			@endif
		</div>
		<nav class="flex gap-2">
			<a class="btn" data-variant="outline" data-size="sm" href="{{ .Contract.ProjectionURL }}">{{ .Labels.T("control.projection") }}</a>
		</nav>
	</header>

	{{-- A card is a flex column in Basecoat, so a row of filters is a grid
	   here: one column on a phone, two on a tablet, the four fields and the
	   button on one line on a desktop, every input on the same baseline. --}}
	<form class="card mt-6 grid grid-cols-1 items-end gap-4 p-4 sm:grid-cols-2 lg:grid-cols-5" method="get" action="{{ .URL }}">
		{!! components.Field(components.FieldProps{Name: "from", Label: .Labels.T("field.from"), Type: "date", Value: .From}) !!}
		{!! components.Field(components.FieldProps{Name: "to", Label: .Labels.T("field.to"), Type: "date", Value: .To}) !!}
		{!! components.Select(components.SelectProps{
			Name: "kind", Label: .Labels.T("field.kind"), Value: .Kind,
			Options: statementKinds(.), Placeholder: .Labels.T("control.all"),
		}) !!}
		{!! components.Field(components.FieldProps{Name: "product", Label: .Labels.T("field.product"), Value: .Product}) !!}
		<div class="sm:col-span-2 lg:col-span-1">
			{!! components.Button(components.ButtonProps{Label: .Labels.T("control.filter"), Type: "submit", Variant: "outline", ComponentProps: components.ComponentProps{Class: "w-full"}}) !!}
		</div>
	</form>

	@if(.ShowCosts)
		<dl class="mt-6 grid gap-3 sm:grid-cols-2 lg:grid-cols-4">
			<div class="card p-4"><dt class="text-muted-foreground text-xs">{{ .Labels.T("field.gross") }}</dt><dd class="mt-1 text-lg font-semibold tabular-nums">{{ .Gross }}</dd></div>
			<div class="card p-4"><dt class="text-muted-foreground text-xs">{{ .Labels.T("field.fees") }}</dt><dd class="mt-1 text-lg font-semibold tabular-nums">{{ .Fees }}</dd></div>
			<div class="card p-4"><dt class="text-muted-foreground text-xs">{{ .Labels.T("field.costs") }}</dt><dd class="mt-1 text-lg font-semibold tabular-nums">{{ .Costs }}</dd></div>
			<div class="card p-4"><dt class="text-muted-foreground text-xs">{{ .Labels.T("field.net") }}</dt><dd class="mt-1 text-lg font-semibold tabular-nums">{{ .Net }}</dd></div>
		</dl>
	@else
		<dl class="mt-6 grid gap-3 sm:grid-cols-2">
			<div class="card p-4"><dt class="text-muted-foreground text-xs">{{ .Labels.T("field.revenue") }}</dt><dd class="mt-1 text-lg font-semibold tabular-nums">{{ .Gross }}</dd></div>
			<div class="card p-4"><dt class="text-muted-foreground text-xs">{{ .Labels.T("field.share") }}</dt><dd class="mt-1 text-lg font-semibold">{{ .Contract.Terms }}</dd></div>
		</dl>
	@endif

	<div class="mt-6">{!! components.DataTable(statementTable(.)) !!}</div>

	@if(.HasEstimates)
		<p class="text-muted-foreground mt-3 text-xs">* {{ .Labels.T("screen.estimate_note") }}</p>
	@endif
</section>
@endsection
