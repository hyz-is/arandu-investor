//go:build kyse

package investor

import (
	"strconv"

	"github.com/arandu-io/kyse/components"

	investor "github.com/hyz-is/arandu-investor"
)

@go
// DocumentsData is what the handler hands this page.
type DocumentsData = investor.DocumentsPageData

func documentsTable(data DocumentsData, id, label, empty string, list []investor.DocumentRow) components.DataTableProps {
	rows := make([]components.TableRow, 0, len(list))
	for i, d := range list {
		rows = append(rows, components.TableRow{Key: id + "-" + strconv.Itoa(i), Cells: []components.TableCell{
			{Text: d.Name},
			{Text: d.Date},
			{HTML: components.Link(components.LinkProps{Label: data.Labels.T("control.download"), URL: d.URL, Variant: "hover"})},
		}})
	}
	return components.DataTableProps{
		ID: id, Label: label, Lines: data.TableLines(), Complete: true,
		Columns: []components.TableColumn{
			{Label: data.Labels.T("field.name"), Key: "name", Sortable: true},
			{Label: data.Labels.T("field.date"), Key: "date"},
			{Label: "", Key: "link"},
		},
		Rows:  rows,
		Empty: components.EmptyProps{Title: empty},
	}
}
@endgo

@extends('layouts.app')

@section('content')
<section class="mx-auto w-full max-w-5xl px-4 py-8 sm:px-6 lg:px-8">
	<header class="flex flex-wrap items-end justify-between gap-4">
		<div>
			<h1 class="text-2xl font-semibold tracking-tight">{{ .Labels.T("screen.documents_title") }}</h1>
			<p class="text-muted-foreground mt-1 max-w-prose text-sm">{{ .Labels.T("screen.documents_lead") }}</p>
		</div>
		<a class="btn" data-variant="outline" data-size="sm" href="{{ .URLs.Me() }}">{{ .Labels.T("control.back") }}</a>
	</header>

	<div class="mt-6">{!! components.DataTable(documentsTable(., "investor-documents-contracts", .Labels.T("screen.contracts_title"), .Labels.T("screen.contracts_empty"), .Contracts)) !!}</div>
	<div class="mt-8">{!! components.DataTable(documentsTable(., "investor-documents-receipts", .Labels.T("screen.receipts_title"), .Labels.T("screen.receipts_empty"), .Receipts)) !!}</div>

	<div class="mt-8 grid gap-6 md:grid-cols-2">
		<div class="card p-5">
			<h2 class="text-base font-semibold">{{ .Labels.T("screen.monthly_report") }}</h2>
			@if(len(.ReportMonths) == 0)
				<p class="text-muted-foreground mt-3 text-sm">{{ .Labels.T("screen.reports_empty") }}</p>
			@else
				<ul class="mt-3 flex flex-wrap gap-2">
				@foreach(.ReportMonths as month)
					<li><a class="btn" data-variant="outline" data-size="sm" href="{{ month.URL }}">{{ month.Label }}</a></li>
				@endforeach
				</ul>
			@endif
		</div>
		<div class="card p-5">
			<h2 class="text-base font-semibold">{{ .Labels.T("screen.annual_report") }}</h2>
			@if(len(.ReportYears) == 0)
				<p class="text-muted-foreground mt-3 text-sm">{{ .Labels.T("screen.reports_empty") }}</p>
			@else
				<ul class="mt-3 flex flex-wrap gap-2">
				@foreach(.ReportYears as year)
					<li><a class="btn" data-variant="outline" data-size="sm" href="{{ year.URL }}">{{ year.Label }}</a></li>
				@endforeach
				</ul>
			@endif
		</div>
	</div>
</section>
@endsection
