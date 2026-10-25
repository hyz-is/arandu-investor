//go:build kyse

package admin

import (
	"html/template"

	"github.com/arandu-io/kyse/components"

	investor "github.com/hyz-is/arandu-investor"
)

@go
// WithdrawalsData is what the handler hands this page.
type WithdrawalsData = investor.AdminWithdrawalsPageData

func withdrawalVariant(key string) string {
	switch key {
	case "requested":
		return ""
	case "rejected", "cancelled":
		return "destructive"
	case "paid":
		return "outline"
	}
	return "secondary"
}

func one(v string) []string {
	if v == "" {
		return nil
	}
	return []string{v}
}

// queueTable is the operator's work, paged, filtered, searched and ordered
// by the server, the oldest first: the requests waiting to be taken or paid
// unless the filter asks for others. Each row opens the withdrawal, where
// the account is checked and the payment recorded with its proof.
func queueTable(data WithdrawalsData) components.DataTableProps {
	rows := make([]components.TableRow, 0, len(data.Rows))
	for _, w := range data.Rows {
		action := components.Link(components.LinkProps{Label: data.Labels.T("control.open"), URL: w.URL, Variant: "hover"})
		if w.Open {
			action += data.CellForm(w.ProcessURL, data.Labels.T("control.process"), "")
		}
		if w.ReceiptURL != "" {
			action += " " + components.Link(components.LinkProps{Label: data.Labels.T("control.view_receipt"), URL: w.ReceiptURL, Variant: "hover"})
		}
		rows = append(rows, components.TableRow{Key: w.ID, Cells: []components.TableCell{
			{Text: w.RequestedAt},
			{Text: w.Investor},
			{Text: w.Document},
			{Text: w.Amount},
			{Text: w.Method},
			{HTML: components.Badge(components.BadgeProps{Label: w.Status, Variant: withdrawalVariant(w.StatusKey)})},
			{Text: w.ProofID},
			{HTML: template.HTML(`<div class="flex flex-wrap items-center gap-2">`) + action + template.HTML(`</div>`)},
		}})
	}
	return components.DataTableProps{
		ID: "investor-withdrawals", Label: data.Labels.T("screen.admin_withdrawals_title"), URL: data.URL,
		Caption: data.Labels.T("screen.admin_withdrawals_lead"), ColumnsLabel: data.Labels.T("control.columns"), Lines: data.TableLines(),
		Query: data.Query, SearchName: "q", SearchPlaceholder: data.Labels.T("screen.withdrawals_search"),
		SearchLabel: data.SearchLabel(data.Labels.T("screen.admin_withdrawals_title")),
		Filters: []components.DataTableFilter{
			{Key: "status", Label: data.Labels.T("field.status"), Options: data.WithdrawalStatusOptions(), Selected: data.Statuses},
			{Key: "method", Label: data.Labels.T("field.payout_kind"), Options: data.MethodOptions, Selected: one(data.Method)},
			{Key: "investor", Label: data.Labels.T("noun.investor"), Options: data.InvestorOptions, Selected: one(data.Investor)},
			{Key: "period", Label: data.Labels.T("field.period"), Options: data.PeriodOptions, Selected: one(data.Period)},
		},
		Page: data.CurrentPage, Pages: data.Pages, Total: data.Total,
		Columns: []components.TableColumn{
			{Label: data.Labels.T("field.requested_at"), Key: "requested_at"},
			{Label: data.Labels.T("noun.investor"), Key: "investor"},
			{Label: data.Labels.T("field.document"), Key: "document", Hideable: true},
			{Label: data.Labels.T("field.amount"), Key: "amount", Align: "end"},
			{Label: data.Labels.T("field.payout_kind"), Key: "method", Hideable: true},
			{Label: data.Labels.T("field.status"), Key: "status"},
			{Label: data.Labels.T("field.end_to_end_id"), Key: "proof", Hideable: true, Hidden: true},
			{Label: data.Labels.T("field.actions"), Key: "actions"},
		},
		Rows:  rows,
		Empty: components.EmptyProps{Title: data.Labels.T("screen.withdrawals_empty"), Message: data.Labels.T("screen.withdrawals_empty_lead")},
	}
}
@endgo

@extends('layouts.app')

@section('content')
<section class="mx-auto w-full max-w-7xl px-4 py-8 sm:px-6 lg:px-8">
	{!! .AdminNav("withdrawals") !!}

	<header class="mt-6">
		<h1 class="text-2xl font-semibold tracking-tight">{{ .Labels.T("screen.admin_withdrawals_title") }}</h1>
		<p class="text-muted-foreground mt-1 max-w-prose text-sm">{{ .Labels.T("screen.admin_withdrawals_lead") }}</p>
	</header>

	<div class="mt-6">{!! components.DataTable(queueTable(.)) !!}</div>
</section>
@endsection
