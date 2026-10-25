//go:build kyse

package investor

import (
	"html/template"

	"github.com/arandu-io/kyse/components"
	"github.com/arandu-io/kyse/icons"

	investor "github.com/hyz-is/arandu-investor"
)

@go
// AccountsData is what the handler hands this page.
type AccountsData = investor.AccountsPageData

// accountIcon draws the icon of a method: one of a closed set.
func accountIcon(icon string) template.HTML {
	switch icon {
	case "pix":
		return icons.PixLogo(icons.Props{})
	case "bank":
		return icons.Bank(icons.Props{})
	case "crypto":
		return icons.CurrencyBtc(icons.Props{})
	case "wallet":
		return icons.Wallet(icons.Props{})
	}
	return icons.CreditCard(icons.Props{})
}

func accountBadge(c investor.AccountCard) template.HTML {
	variant := "outline"
	switch c.StatusKey {
	case "default":
		variant = ""
	case "method_inactive", "removed":
		variant = "secondary"
	}
	return components.Badge(components.BadgeProps{Label: c.Status, Variant: variant})
}
@endgo

@extends('layouts.app')

@section('content')
<section class="mx-auto w-full max-w-5xl px-4 py-8 sm:px-6 lg:px-8">
	<header class="flex flex-wrap items-end justify-between gap-4">
		<div>
			<p class="text-muted-foreground text-xs font-medium uppercase tracking-wide">{{ .Labels.T("noun.investor") }} · {{ .Holder }} · <span class="font-mono">{{ .HolderDocument }}</span></p>
			<h1 class="mt-1 text-2xl font-semibold tracking-tight">{{ .Labels.T("screen.accounts_title") }}</h1>
			<p class="text-muted-foreground mt-1 max-w-prose text-sm">{{ .Labels.T("screen.accounts_page_lead") }}</p>
		</div>
		<a class="btn" data-variant="outline" data-size="sm" href="{{ .URLs.Me() }}">{{ .Labels.T("control.back") }}</a>
	</header>

	@if(len(.Accounts) == 0)
		<div class="mt-8">
			{!! components.Empty(components.EmptyProps{Title: .Labels.T("screen.accounts_empty"), Message: .Labels.T("screen.accounts_empty_lead")}) !!}
		</div>
	@else
		<ul class="mt-8 grid gap-4 md:grid-cols-2">
			@foreach(.Accounts as account)
				<li class="card grid gap-3 p-5" data-account="{{ account.ID }}">
					<div class="flex items-start gap-3">
						<span class="text-muted-foreground mt-0.5 shrink-0" data-icon="{{ account.Icon }}" aria-hidden="true">{!! accountIcon(account.Icon) !!}</span>
						<div class="min-w-0 flex-1">
							<p class="text-sm font-medium">{{ account.Method }}</p>
							<p class="text-muted-foreground font-mono text-sm break-all">{{ account.Label }}</p>
						</div>
						{!! accountBadge(account) !!}
					</div>
					@if(account.Open)
						<p class="text-muted-foreground text-xs">{{ .Labels.T("screen.account_open_withdrawal") }}</p>
					@endif
					@if(account.Active)
						<div class="flex flex-wrap items-center gap-2">
							@if(account.CanDefault)
								<form method="post" action="{{ account.DefaultURL }}">
									@csrf
									{!! components.Button(components.ButtonProps{Label: .Labels.T("control.make_default"), Type: "submit", Variant: "outline", Size: "sm"}) !!}
								</form>
							@endif
							@if(account.CanReplace)
								<a class="btn" data-variant="outline" data-size="sm" href="{{ account.ReplaceURL }}">{{ .Labels.T("control.replace") }}</a>
							@endif
							@if(account.CanRemove)
								<details class="relative">
									<summary class="btn cursor-pointer" data-variant="ghost" data-size="sm">{{ .Labels.T("control.remove") }}</summary>
									<form class="card mt-2 grid gap-2 p-3" method="post" action="{{ account.RemoveURL }}">
										@csrf
										<input type="hidden" name="_method" value="DELETE">
										<p class="text-sm">{{ .Labels.T("screen.account_remove_confirm") }}</p>
										{!! components.Button(components.ButtonProps{Label: .Labels.T("control.confirm_remove"), Type: "submit", Variant: "destructive", Size: "sm"}) !!}
									</form>
								</details>
							@else
								@if(account.RemoveBlocked != "")
									<p class="text-muted-foreground text-xs">{{ account.RemoveBlocked }}</p>
								@endif
							@endif
						</div>
					@endif
				</li>
			@endforeach
		</ul>
	@endif

	<div class="card mt-8 grid gap-3 p-5" id="nova-conta">
		<h2 class="text-base font-semibold">{{ .Labels.T("control.add_account") }}</h2>
		<p class="text-muted-foreground text-sm">{{ .Labels.T("screen.account_holder_note") }} {{ .Holder }} ({{ .HolderDocument }}).</p>
		@if(len(.Methods) == 0)
			<p class="text-muted-foreground text-sm">{{ .Labels.T("screen.methods_none") }}</p>
		@else
			<ul class="grid gap-2 sm:grid-cols-2">
				@foreach(.Methods as method)
					<li>
						<a class="card flex items-start gap-3 p-4 hover:bg-accent" href="{{ method.URL }}">
							<span class="text-muted-foreground shrink-0" aria-hidden="true">{!! accountIcon(method.Icon) !!}</span>
							<span class="min-w-0">
								<span class="block text-sm font-medium">{{ method.Name }}</span>
								<span class="text-muted-foreground block text-xs">{{ method.Description }}</span>
							</span>
						</a>
					</li>
				@endforeach
			</ul>
		@endif
	</div>
</section>
@endsection
