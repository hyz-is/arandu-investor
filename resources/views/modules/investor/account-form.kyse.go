//go:build kyse

package investor

import (
	"github.com/arandu-io/kyse/components"

	investor "github.com/hyz-is/arandu-investor"
)

@go
// AccountFormData is what the handler hands this page.
type AccountFormData = investor.AccountFormPageData
@endgo

@extends('layouts.app')

@section('content')
<section class="mx-auto w-full max-w-3xl px-4 py-8 sm:px-6 lg:px-8">
	<header>
		@if(.Replacing != nil)
			<h1 class="text-2xl font-semibold tracking-tight">{{ .Labels.T("screen.account_replace_title") }}</h1>
			<p class="text-muted-foreground mt-1 text-sm">{{ .Labels.T("screen.account_replace_lead") }} <span class="font-mono">{{ .Replacing.Label }}</span></p>
		@else
			<h1 class="text-2xl font-semibold tracking-tight">{{ .Labels.T("screen.account_new_title") }}</h1>
			<p class="text-muted-foreground mt-1 text-sm">{{ .Labels.T("screen.account_new_lead") }}</p>
		@endif
	</header>

	@if(.Replacing == nil && len(.Methods) > 1)
		<nav class="mt-6 flex flex-wrap gap-2" aria-label="{{ .Labels.T("field.payout_kind") }}">
			@foreach(.Methods as method)
				@if(method.Slug == .Method.Slug)
					<a class="btn" data-size="sm" aria-current="page" href="{{ method.URL }}">{{ method.Name }}</a>
				@else
					<a class="btn" data-variant="outline" data-size="sm" href="{{ method.URL }}">{{ method.Name }}</a>
				@endif
			@endforeach
		</nav>
	@endif

	<form class="card mt-6 grid gap-4 p-5" method="post" action="{{ .Action }}">
		@csrf
		<input type="hidden" name="method" value="{{ .Method.Slug }}">
		<div>
			<h2 class="text-base font-semibold">{{ .Method.Name }}</h2>
			<p class="text-muted-foreground text-sm">{{ .Method.Description }}</p>
		</div>
		@if(.Method.HolderMustMatch)
			{!! components.Alert(components.AlertProps{Title: .Labels.T("screen.holder_must_match"), Message: .Holder + " · " + .HolderDocument}) !!}
		@endif
		{!! .PayoutFields(.Schema, nil) !!}
		<div class="flex flex-wrap gap-2">
			{!! components.Button(components.ButtonProps{Label: .Labels.T("control.save_account"), Type: "submit"}) !!}
			<a class="btn" data-variant="ghost" href="{{ .BackURL }}">{{ .Labels.T("control.cancel") }}</a>
		</div>
	</form>
</section>
@endsection
