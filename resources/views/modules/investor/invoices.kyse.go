//go:build kyse

package investor

import (
	"html/template"

	"github.com/arandu-io/kyse/components"

	investor "github.com/hyz-is/arandu-investor"
)

@go
// InvoicesData is what the handler hands this page.
type InvoicesData = investor.InvoicesPageData

func invoiceVariant(key string) string {
	switch key {
	case "available":
		return ""
	case "overdue", "rejected":
		return "destructive"
	case "withdrawn", "paid":
		return "outline"
	}
	return "secondary"
}

// invoicesTable is the investor's invoices, paged and filtered by the
// server, each with what can be done about its withdrawal.
func invoicesTable(data InvoicesData) components.DataTableProps {
	rows := make([]components.TableRow, 0, len(data.Rows))
	for _, i := range data.Rows {
		action := template.HTML("")
		switch {
		case i.Withdrawable && len(data.Accounts) > 0:
			action = data.WithdrawForm(i.WithdrawURL, data.Accounts)
		case i.Withdrawable:
			action = components.Link(components.LinkProps{Label: data.Labels.T("control.no_account"), URL: data.URLs.Accounts(), Variant: "hover"})
		case i.WithdrawalKey == "requested":
			action = data.CellForm(data.URLs.CancelWithdrawal(i.ID), data.Labels.T("control.cancel_withdrawal"), "outline")
		}
		withdrawal := template.HTML("")
		if i.Withdrawal != "" {
			withdrawal = components.Badge(components.BadgeProps{Label: i.Withdrawal, Variant: invoiceVariant(i.WithdrawalKey)})
		}
		if i.ReceiptURL != "" {
			withdrawal += " " + components.Link(components.LinkProps{Label: data.Labels.T("control.view_receipt"), URL: i.ReceiptURL, Variant: "hover"})
		}
		if i.RejectedReason != "" {
			withdrawal += template.HTML(`<span class="text-muted-foreground block text-xs">`) + template.HTML(template.HTMLEscapeString(i.RejectedReason)) + template.HTML(`</span>`)
		}
		cells := []components.TableCell{{Text: i.Period}, {Text: i.Gross}}
		if data.ShowCosts {
			cells = append(cells, components.TableCell{Text: i.Fees}, components.TableCell{Text: i.Costs}, components.TableCell{Text: i.Net})
		}
		cells = append(cells,
			components.TableCell{Text: i.Amount},
			components.TableCell{HTML: components.Badge(components.BadgeProps{Label: i.Status, Variant: invoiceVariant(i.StatusKey)})},
			components.TableCell{HTML: withdrawal},
			components.TableCell{HTML: action})
		rows = append(rows, components.TableRow{Key: i.ID, Cells: cells})
	}
	columns := []components.TableColumn{
		{Label: data.Labels.T("field.period"), Key: "period"},
		{Label: data.Labels.T("field.revenue"), Key: "gross", Align: "end"},
	}
	if data.ShowCosts {
		columns = append(columns,
			components.TableColumn{Label: data.Labels.T("field.fees"), Key: "fees", Hideable: true, Align: "end"},
			components.TableColumn{Label: data.Labels.T("field.costs"), Key: "costs", Hideable: true, Align: "end"},
			components.TableColumn{Label: data.Labels.T("field.net"), Key: "net", Hideable: true, Align: "end"})
	}
	columns = append(columns,
		components.TableColumn{Label: data.Labels.T("field.amount"), Key: "amount", Align: "end"},
		components.TableColumn{Label: data.Labels.T("field.status"), Key: "status"},
		components.TableColumn{Label: data.Labels.T("field.withdrawal"), Key: "withdrawal"},
		components.TableColumn{Label: data.Labels.T("field.actions"), Key: "actions"})
	var status, year []string
	if data.Status != "" {
		status = []string{data.Status}
	}
	if data.Year != "" {
		year = []string{data.Year}
	}
	return components.DataTableProps{
		ID: "investor-invoices-page", Label: data.Labels.T("screen.invoices_title"), URL: data.URL,
		ColumnsLabel: data.Labels.T("control.columns"), Lines: data.TableLines(),
		Filters: []components.DataTableFilter{
			{Key: "status", Label: data.Labels.T("field.status"), Options: data.StatusOptions, Selected: status},
			{Key: "year", Label: data.Labels.T("field.year"), Options: data.YearOptions, Selected: year},
		},
		Page: data.CurrentPage, Pages: data.Pages, Total: data.Total,
		Columns: columns, Rows: rows,
		Empty: components.EmptyProps{Title: data.Labels.T("screen.invoices_empty"), Message: data.Labels.T("screen.invoices_empty_lead")},
	}
}
@endgo

@extends('layouts.app')

@section('content')
<section class="mx-auto w-full max-w-7xl px-4 py-8 sm:px-6 lg:px-8">
	<header class="flex flex-wrap items-end justify-between gap-4">
		<div>
			<h1 class="text-2xl font-semibold tracking-tight">{{ .Labels.T("screen.invoices_page_title") }}</h1>
			<p class="text-muted-foreground mt-1 max-w-prose text-sm">{{ .Labels.T("screen.invoices_page_lead") }}</p>
		</div>
		<a class="btn" data-variant="outline" data-size="sm" href="{{ .URLs.Me() }}">{{ .Labels.T("control.back") }}</a>
	</header>
	<div class="mt-6">{!! components.DataTable(invoicesTable(.)) !!}</div>
</section>
@endsection
