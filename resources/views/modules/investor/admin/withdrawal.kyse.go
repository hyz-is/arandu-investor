//go:build kyse

package admin

import (
	"github.com/arandu-io/kyse/components"

	investor "github.com/hyz-is/arandu-investor"
)

@go
// WithdrawalData is what the handler hands this page.
type WithdrawalData = investor.AdminWithdrawalPageData

func historyTable(data WithdrawalData) components.DataTableProps {
	rows := make([]components.TableRow, 0, len(data.History))
	for _, h := range data.History {
		rows = append(rows, components.TableRow{Key: h.StatusKey + h.At, Cells: []components.TableCell{
			{Text: h.At}, {Text: h.Status}, {Text: h.By},
		}})
	}
	return components.DataTableProps{
		ID: "investor-withdrawal-history", Label: data.Labels.T("screen.withdrawal_history"), Lines: data.TableLines(), Complete: true,
		Columns: []components.TableColumn{
			{Label: data.Labels.T("field.date"), Key: "at"},
			{Label: data.Labels.T("field.status"), Key: "status"},
			{Label: data.Labels.T("field.by"), Key: "by"},
		},
		Rows: rows,
	}
}
@endgo

@extends('layouts.app')

@section('content')
<section class="mx-auto w-full max-w-5xl px-4 py-8 sm:px-6 lg:px-8">
	{!! .AdminNav("withdrawals") !!}

	<header class="mt-6 flex flex-wrap items-start justify-between gap-4">
		<div>
			<p class="text-muted-foreground text-xs font-medium uppercase tracking-wide">{{ .Labels.T("screen.admin_withdrawal_title") }} · <span class="font-mono">{{ .Row.ID }}</span></p>
			<h1 class="mt-1 text-2xl font-semibold tracking-tight">{{ .Row.Amount }} · {{ .InvestorName }}</h1>
			<p class="text-muted-foreground mt-1 text-sm">{{ .Method }} · {{ .Period }} · {{ .Row.Status }}</p>
		</div>
		<a class="btn" data-variant="outline" data-size="sm" href="{{ .BackURL }}">{{ .Labels.T("control.back") }}</a>
	</header>

	<div class="card mt-6 grid gap-4 p-5">
		<h2 class="text-base font-semibold">{{ .Labels.T("screen.withdrawal_account") }}</h2>
		{!! .PayoutDetails(.Schema, .Details, true) !!}
		<dl class="grid gap-3 border-t pt-4 sm:grid-cols-2">
			<div class="grid gap-1"><dt class="text-muted-foreground text-xs">{{ .Labels.T("field.holder_name") }}</dt><dd class="text-sm">{{ .HolderName }}</dd></div>
			<div class="grid gap-1"><dt class="text-muted-foreground text-xs">{{ .Labels.T("field.holder_document") }}</dt><dd class="font-mono text-sm">{{ .HolderDocument }}</dd></div>
			<div class="grid gap-1"><dt class="text-muted-foreground text-xs">{{ .Labels.T("noun.investor") }}</dt><dd class="text-sm">{{ .InvestorName }} · <span class="font-mono">{{ .InvestorDocument }}</span></dd></div>
		</dl>
		@if(.HolderMustMatch && !.HolderMatches)
			{!! components.Alert(components.AlertProps{Variant: "destructive", Title: .Labels.T("screen.holder_mismatch")}) !!}
		@endif
	</div>

	@if(.Row.Open || .Row.Processing)
		<div class="card mt-6 grid gap-3 p-5">
			<h2 class="text-base font-semibold">{{ .Labels.T("screen.withdrawal_actions") }}</h2>
			@if(.Row.Open)
				{!! .CellForm(.Row.ProcessURL, .Labels.T("control.process"), "") !!}
			@endif
			@if(.Row.Processing)
				<form class="grid gap-3" method="post" action="{{ .Row.PayURL }}" enctype="multipart/form-data">
					@csrf
					{!! components.Field(components.FieldProps{Name: "end_to_end_id", ID: "pay-proof", Label: .Labels.T("field.end_to_end_id"), Hint: .Labels.T("proof_hint." + .ProofKey), Required: true, Page: .Form()}) !!}
					@if(.Crypto)
						<div class="grid gap-3 sm:grid-cols-3">
							{!! components.Field(components.FieldProps{Name: "asset", ID: "pay-asset", Label: .Labels.T("field.asset"), Value: .Details["asset"], Required: true, Page: .Form()}) !!}
							{!! components.Field(components.FieldProps{Name: "asset_amount", ID: "pay-asset-amount", Label: .Labels.T("field.asset_amount"), Required: true, Page: .Form()}) !!}
							{!! components.Field(components.FieldProps{Name: "quote", ID: "pay-quote", Label: .Labels.T("field.quote"), Hint: .Labels.T("screen.quote_hint"), Required: true, Page: .Form()}) !!}
						</div>
					@endif
					<div class="grid gap-2">
						<label class="label" for="pay-receipt">{{ .Labels.T("field.receipt") }}</label>
						<input class="input" id="pay-receipt" type="file" name="receipt" accept="application/pdf,image/jpeg,image/png" required>
					</div>
					<div>{!! components.Button(components.ButtonProps{Label: .Labels.T("control.pay"), Type: "submit"}) !!}</div>
				</form>
			@endif
			<details>
				<summary class="btn cursor-pointer" data-variant="destructive" data-size="sm">{{ .Labels.T("control.reject") }}</summary>
				<div class="mt-2">{!! .CellForm(.Row.RejectURL, .Labels.T("control.confirm_reject"), "destructive", investor.CellInput{Name: "reason", Placeholder: .Labels.T("field.reason"), Label: .Labels.T("field.reason"), Required: true}) !!}</div>
			</details>
		</div>
	@endif

	@if(.Row.Paid)
		<div class="card mt-6 grid gap-2 p-5 text-sm">
			<h2 class="text-base font-semibold">{{ .Labels.T("screen.withdrawal_paid") }}</h2>
			<p>{{ .Labels.T("field.end_to_end_id") }}: <span class="font-mono">{{ .Proof }}</span></p>
			@if(.Crypto)
				<p>{{ .Labels.T("field.asset") }}: {{ .Asset }} · {{ .Labels.T("field.asset_amount") }}: {{ .AssetAmount }} · {{ .Labels.T("field.quote") }}: {{ .Quote }}</p>
			@endif
			@if(.Row.ReceiptURL != "")
				<p>{!! components.Link(components.LinkProps{Label: .Labels.T("control.view_receipt"), URL: .Row.ReceiptURL, Variant: "hover"}) !!}</p>
			@endif
		</div>
	@endif

	<div class="mt-6">{!! components.DataTable(historyTable(.)) !!}</div>
</section>
@endsection
