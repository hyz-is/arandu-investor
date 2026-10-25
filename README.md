<p align="center">
  <img src=".github/logo.svg" alt="Arandu" width="180">
</p>

# Arandu Investor

Angel-investor revenue sharing for an Arandu application: the investors and
their contracts, the application's money in and out, the costs of running it,
and a monthly closing per contract that pays each investor their share of the
**net** into an [arandu-wallet](https://github.com/hyz-is/arandu-wallet) wallet
they withdraw from by PIX.

It is one install per application. Every investor's contract says what share of
the net they hold and which products' revenue counts; the costs the admin
declares are spread over the revenue of each period, so every line of an
investor's statement carries its part of them.

## How a period closes

A contract closes on its billing day (1–28), once a month. Closing the period
`[start, end)`:

1. **Gross** is every entry of the contract's products dated in the period:
   sales, renewals, refunds (negative) and adjustments.
2. **Fees** are what was taken on the way: the gateway, the invoice issuer,
   taxes, expenses typed by hand.
3. **Costs** are the declared costs that ran in the period — monthly, yearly
   (a twelfth a month) or once, prorated by the days of the billing month —
   each one shared out over the products it applies to by their revenue.
4. **Net** is gross − fees − costs. The cost ratio (costs over gross, in parts
   per million) is what every statement line carries as its part of the costs.
5. The investor's **amount** is the contract's share of its **base**, rounded
   down to the centavo: the gross (`share_base = gross`, fees and costs
   ignored) or the net (`share_base = net`, the default of contracts signed
   before v0.4). It is deposited into their `investor` wallet in
   arandu-wallet, idempotently, and becomes an **invoice**.

A period whose net is zero or negative closes with nothing due, and the loss is
**not** carried into the next one. An invoice is never summed with the next:
it is withdrawn whole, with no minimum, and becomes *overdue* once a later
period closes while it is still unpaid. An entry that arrives late — dated in a
period already closed — is counted in the next closing, never twice.

Money is `int64` centavos, shares are basis points (1500 = 15%), and no
income tax is withheld.

## What the investor is shown

A contract with `show_costs = false` shows the investor the revenue and
their share and nothing else: no fee, cost, tax, expense or net reaches their
statement, projection, invoices, movements, monthly report or JSON, and the
declared costs are refused to them. The admin reads everything. Changing the
base or the visibility is an amendment (`AmendContract`), a new version of
the contract, never an edit.

## Install

It needs arandu-wallet v0.13.0 or newer, which brings the withdrawal requests
an investor is paid through and takes them only through this package:

```bash
go get github.com/hyz-is/arandu-wallet@v0.13.0
go get github.com/hyz-is/arandu-investor
```

## Wire it

An Arandu application registers a module explicitly. There is no service
provider, no container and no discovery, so these are the lines to paste into
`bootstrap/app.go` and there are no others.

```go
import (
	investor "github.com/hyz-is/arandu-investor"
	wallet "github.com/hyz-is/arandu-wallet"
)
```

In `Build`, after the session store, the Disk and the wallet module exist and
before `k.Register`:

```go
	investorModule, err := investor.New(investor.Config{
		Files:  contractsDisk,         // the application's filesystem.Disk, local or S3
		Wallet: walletModule.Service(), // the one arandu-wallet instance
		Payer:  investor.Payer{Name: "Empresa Ltda", Document: "00.000.000/0001-00"},
	}, db, sessions)
	if err != nil {
		return App{}, err
	}
```

And the registration, inside the `k.Register(...)` call already there:

```go
		investorModule,
```

Then, once, before the application serves:

```bash
aru migrate
```

The package owns fifteen tables, which is why `arandu.mod.toml` says
`migrations = true`. arandu-wallet's own migrations run in the same step.

## Give people access

The policy is in `policy.go`, and roles reach it through the Subject, which
[arandu-permission](https://github.com/hyz-is/arandu-permission) fills:

| role or action | what it opens |
| --- | --- |
| role `investor.admin`, or action `investor.admin` (`AdminAction`) | the registry, contracts, entries, costs, closings, every investor's invoices and reports |
| role `wallet.operator` | arandu-wallet's operator actions; the admin who pays withdrawals and closes periods needs it too |
| `investor.payout_methods.manage`, `investor.integrations.manage` | the admin (`investor.admin`) |
| `investor.withdrawals.operate` | the admin who is also `wallet.operator` |
| `investor.payout_accounts.manage` | only the investor, on their own accounts; the admin reads them |
| `investor.entries.ingest` | only an integration's machine subject, never a person |

The action is what an arandu-permission group carries: mount its `Roles()` in
`Config.Middleware` (or `AdminMiddleware`), so the actions are resolved on each
request, and the people of that group are the admin.

An investor needs no role. A signed-in user whose `user_id` is on an investor's
registration reads that investor's panel, contracts, statements, projection,
invoices and reports, and nobody else's. Anybody else is refused. The tenant of
every statement is the Grant's, never a value from the request.

## Record the application's money

The application's own code — the place its payments are confirmed — records
each movement through the service. Sending the same `ExternalRef` twice records
it once:

```go
	_, err := investorModule.Service().RecordEntry(ctx, actor, investor.EntryRequest{
		ExternalRef: "mp:" + payment.ID,
		Kind:        investor.KindSale, // or KindRenewal, KindRefund, ...
		ProductID:   "placaflow",
		OccurredAt:  payment.ApprovedAt,
		Gross:       19900, // centavos
		Fee:         798,   // what the gateway took
		FeeDetail:   "gateway",
	})
```

An entry is never edited; a wrong one is undone by a reversal. The admin types
what did not come through the application on the books screen.

## Close the periods

The admin closes one contract by hand, or every contract due on a day with
"close the contracts due today". An application that wants it unattended runs
the same call from its scheduler once a day:

```go
	closed, failed, err := investorModule.Service().CloseDue(ctx, operator, investor.DayOf(time.Now(), loc))
```

A contract that fails to close does not stop the others: it is reported in
`failed` and closed on the next run.

## Withdrawals

The investor declares a PIX key or a bank account on their panel — always in
the name and document of their registration — and asks for an invoice
("Solicitar saque"). arandu-wallet holds
the amount. The wallet is opened with `PayoutVia: "investor"`, so a request
that does not come through this package — the wallet's own route — is refused,
and no part of an invoice leaves around these rules. The admin, on the withdrawals screen, takes the request, makes the
PIX outside the system, and records the end-to-end identifier with the receipt
attached; or rejects it with a reason, and the invoice can be asked for again.
The investor downloads the receipt from their panel ("Ver comprovante"). With
`Config.Activity`, every one of these acts is in arandu-activitylog.

## Payout methods

The admin configures the ways investors are paid on the payout methods
screen. A method has versions: the draft is edited field by field -- add,
change, move, remove, from the closed catalogue of `FieldTypes` -- previewed
with the same renderer the investor's form uses, and published with the
diff and the number of accounts that hold the method in front of the admin.
A published version never changes; every account keeps the version it was
declared with, and is drawn and checked by it. PIX and TED are seeded active,
Crypto as a draft.

An investor's accounts are cards: declared with an active method, in the
name and document of their registration, never edited -- replaced or
removed, never while a withdrawal waits on them -- and one of them is the
default a withdrawal is paid into.

## Withdrawals

The operator works the queue: oldest first, filtered by state, method,
investor and days, searched by name, document, request or payment
identifier, paged in the database. Taking a request marks who took it; the
withdrawal's page draws the account as its version reads it, with copy
buttons and the holder to check; paying needs the receipt and the
identifier the method's proof pattern accepts (the PIX end-to-end id, the
TED control number, the transaction hash, with the quote and the amount sent
for crypto). The investor cancels a request nobody took yet.

## The internal API of entries

Another system -- the Olho de Águia's API, the application's own billing --
records entries through two receivers of hesape's webhook module that this
package answers:

```go
	webhooks, err := webhook.New(webhook.Config{Key: appKey, Receivers: investorModule.Receivers()}, db, guard)
	investorModule.UseCalls(webhooks.CallService())
```

The admin creates an integration on the integrations screen and gives the
sender its id and its secret, shown once. A call is signed in the Arandu
dialect: `X-Arandu-Timestamp` (Unix seconds), `X-Arandu-Delivery-Id` (one
per call) and `X-Arandu-Signature: sha256=<hex HMAC-SHA256 of
"timestamp.delivery-id.body">` under the secret. The tenant is the one whose
integration's secret checked; anything the body says about a tenant is
ignored. An unknown integration and a bad signature both answer 401.

`POST {Prefix}/ingest/{integration}` takes up to 500 entries:

```json
{"entries": [
  {"external_ref": "mp:1234567890", "kind": "sale", "product_id": "oda",
   "occurred_at": "2026-10-24T14:03:00-03:00", "gross": 19900, "fee": 798,
   "fee_detail": "gateway", "description": "Plano mensal"}
]}
```

and answers each entry on its own:

```json
{"results": [{"index": 0, "external_ref": "mp:1234567890", "status": "recorded",
  "entry_id": "…", "public_ref": "3F2A-9C01-B7E4", "next_period": false}],
 "recorded": 1, "duplicates": 0, "rejected": 0}
```

`duplicate` is an `external_ref` recorded before: send a batch again, with a
new delivery id, and nothing is recorded twice. `rejected` carries the errors
by field. `next_period: true` is an entry dated in a period already closed:
it is counted in the next closing. A repeat with the same delivery id of a
call already processed answers 200 with no body.

`GET {Prefix}/ingest/{integration}/reconciliation?since=<RFC 3339>&cursor=`
pages, by keyset, through the entries recorded since then, with
`next_cursor` while there are more.

What to send:

| the sender's event | `kind` |
| --- | --- |
| the first charge of a customer | `sale` |
| a recurring charge | `renewal` |
| a refund or a chargeback | `refund`, `gross` negative |
| the gateway's fee | `fee` on the same line, with `fee_detail` |

A sender's job, after its payment is approved:

```ts
const body = JSON.stringify({ entries: [{ external_ref: `mp:${payment.id}`, kind,
  product_id: "oda", occurred_at: payment.date_approved, gross: cents(payment.transaction_amount),
  fee: cents(payment.fee_details?.reduce((s, f) => s + f.amount, 0) ?? 0), fee_detail: "gateway" }] });
const ts = Math.floor(Date.now() / 1000).toString();
const id = crypto.randomUUID();
const sig = createHmac("sha256", secret).update(`${ts}.${id}.${body}`).digest("hex");
await fetch(`${base}/investor/ingest/${integrationId}`, { method: "POST", body, headers: {
  "Content-Type": "application/json", "X-Arandu-Timestamp": ts,
  "X-Arandu-Delivery-Id": id, "X-Arandu-Signature": `sha256=${sig}` } });
// on a network error or a 5xx, retry with a new delivery id: duplicates are answered, not recorded.
```

A call that failed is processed again from the integrations screen.

## Close the periods every day

The package creates no scheduler. The application runs `CloseDue` from its
own, once a day, in the timezone the periods count by:

```go
	// routes/console.go, in Schedule
	tasks = append(tasks, hfoundation.Task{
		ID: "investor-close-due", Spec: "0 6 * * *", Scope: hfoundation.Global, Timeout: 10 * time.Minute,
		Singleton: true, Action: policies.InvestorClose,
		Run: func(ctx context.Context, _ auth.Grant) error {
			loc, _ := time.LoadLocation("America/Sao_Paulo")
			_, failed, err := investorModule.Service().CloseDue(ctx, operator, investor.DayOf(time.Now(), loc))
			for id, why := range failed {
				log.Error("closing a contract", "contract", id, "error", why) // tried again on the next run
			}
			return err
		},
	})
```

`operator` is the subject the closings are made as: the admin who is also
arandu-wallet's operator. Running it twice on a day closes nothing twice and
logs nothing twice.

## Reports

Each investor has a monthly report and a yearly income report (*informe de
rendimentos*), both `.xlsx`, written with the standard library.

## Screens

Eighteen screens, in pt-BR and English, built on Kyse components with
`components.DataTable`: the investor's panel, invoices and withdrawals,
movements, accounts and the form of one, contracts, documents, a contract's
statement and projection; the admin's registry, investor, books, costs,
withdrawals queue, one withdrawal, payout methods, the builder of one, and
integrations.
Every `GET` route answers the screen to a browser and JSON to a client that
asks for it; every form posts to the same routes the JSON API uses.

## Publish the views

Look at what would be written, then write it:

```bash
aru vendor:publish --tag=view
aru vendor:publish --tag=view --apply
```

The files land under `resources/views/modules/investor/`, and from that point
they are yours. Compile them:

```bash
aru view:build
```

and import the two directories it wrote into, with the other imports:

```go
	_ "your/module/path/storage/framework/views/modules/investor"
	_ "your/module/path/storage/framework/views/modules/investor/admin"
```

Without them the views are not in the binary, and the module refuses to boot
rather than answering the first request that reaches one with a 500. The
refusal names the view, the command and the import.

The sentences come from `resources/lang/<locale>/investor.json`, shipped in
English and Brazilian Portuguese: the screens, the data tables (columns,
search, pager), the validation messages, the reports and the activity
descriptions. To change one, put the key in the application's own catalogue
and pass it as `Config.Translator`; it is asked first, key by key.

The language is `Config.Locale` when the application fixes one, else the one
`translation.Middleware` or `translation.InLocale` put on the request, else
English. A product that speaks only Brazilian Portuguese sets it once:

```go
investor.Config{
	Locale:         "pt-BR", // screens, messages, reports, activity log
	TitleSeparator: " — ",   // "Saques dos investidores — <APP_NAME>"
	// ...
}
```

Validation messages are written in English where they are produced -- by this
package, the framework's helpers and arandu-wallet -- so a JSON client reads
them as it always did, and each route draws them again in the request's
language before the router puts them in the flash or in a 422.
`Labels.Message`, `Labels.Errors` and `Labels.Summary` do the same for an
application that calls the service directly. The error banner names each
field by its label ("Chave PIX: Preencha este campo.").

## Configuration

| field | required | meaning |
| --- | --- | --- |
| `Files` | yes | the Disk the signed contracts are kept on, under the tenant's prefix. |
| `Wallet` | yes | arandu-wallet's service. The package keeps no balance of its own. |
| `Prefix` | no | where the routes are mounted. Defaults to `/investor`. |
| `PageSize` | no | rows per page. Defaults to 25, refused above 200. |
| `Location` | no | the timezone days are counted in. Defaults to `America/Sao_Paulo`. |
| `Payer` | no | the paying company, printed on the income report. |
| `Translator` | no | the application's catalogue, asked before the shipped one. |
| `Locale` | no | the language of every screen, message, report and activity description (`"pt-BR"`). Empty follows the request, then English. |
| `TitleSeparator` | no | joins a screen's title to the application's `APP_NAME` in the document title (`" — "` gives "Saques dos investidores — Alpr.sh"). Empty titles a screen with its own title. |
| `Paths` | no | the segments of every route. Empty fields keep `DefaultPaths`; `PortuguesePaths` is the set in pt-BR (`/contratos`, `/faturas/{id}/saque`, `/faturas/{id}/comprovante`, `/conta-de-recebimento`, `/investidores`, `/saques`). |
| `AdminPrefix` | no | where the admin's routes are mounted. Defaults to `Prefix` + `Paths.Admin`. |
| `Middleware`, `AdminMiddleware` | no | run after `RequireAuth`, on every route and on the admin's only. |
| `Chrome` | no | what the application's layout draws around a screen (its sidebar, its menu), carried on the page as `Screen.Chrome()`. |
| `Activity` | no | arandu-activitylog's logger; every act that changes something is recorded in the log `investor`. |
| `Key` | no | the application's key (APP_KEY), at least 32 bytes: the integrations' secrets are sealed with a key derived from it. Without it no integration is made. |
| `Now` | no | the clock; nil is `time.Now`. |

An application that keeps the investor's screens in its customer panel and the
admin's in its operator console mounts the two halves itself:

```go
investorModule.InvestorRoutes(panel)   // under Prefix, with the panel's guards
investorModule.AdminRoutes(console)    // under AdminPrefix, with the console's
```

The pages embed hesape's `view.Page` and answer `HasErrors` and
`ErrorSummary` too, so they fit the layout of an application on Arandu
Framework v0.62 and of an older one. `Module.URLs()` builds every address, for
an application that links to the screens from its own pages.

`New` returns an error rather than starting half-wired.

## Routes

Every route sits behind `RequireAuth`: a visitor with no session is sent to
`/auth/login`, and a handler reads who is asking with `ctx.User()`. The paths below are the
defaults; `Config.Paths` and `Config.AdminPrefix` move them, and the route names
never change. The policy
then decides; a refusal is 403, a record that is not there 404, a rejected
input goes back with the messages in the flash (422 with the messages keyed by
field to a JSON client).

| method | path | what |
| --- | --- | --- |
| `GET` | `/investor/me` | the investor's panel |
| `GET` | `/investor/me/contracts`, `/me/invoices` | the investor's contracts and invoices |
| `POST` | `/investor/me/payout-accounts` | declare a PIX key, or a bank account with `kind=bank` |
| `GET` | `/investor/me/reports/{year}[/{month}]` | income report, monthly report |
| `GET` | `/investor/contracts/{id}/statement`, `/projection`, `/file` | a contract's statement, open period, signed copy |
| `GET` | `/investor/costs` | the declared costs |
| `POST` | `/investor/invoices/{id}/withdrawal` | ask for an invoice to be paid |
| `GET` | `/investor/invoices/{id}/receipt` | the receipt of a paid withdrawal |
| `GET`, `POST` | `/investor/admin/investors` | the registry, register an investor |
| `GET`, `PUT` | `/investor/admin/investors/{id}` | one investor |
| `POST`, `DELETE` | `/investor/admin/investors/{id}/suspension` | suspend, reactivate |
| `GET`, `POST` | `/investor/admin/investors/{id}/contracts` | contracts, register one (multipart, with the PDF) |
| `POST` | `/investor/admin/contracts/{id}/amendments` | register an amendment |
| `POST` | `/investor/admin/contracts/{id}/closings` | close one contract's period |
| `POST` | `/investor/admin/closings/due` | close every contract due on a day |
| `GET`, `POST` | `/investor/admin/entries` | the books, a typed entry |
| `POST` | `/investor/admin/entries/{id}/reversal` | reverse an entry |
| `GET`, `POST` | `/investor/admin/costs` | the costs, declare one |
| `POST` | `/investor/admin/costs/{id}/end` | end a cost |
| `GET` | `/investor/admin/investors/{id}/invoices`, `/reports/{year}[/{month}]` | one investor's invoices and reports |
| `GET` | `/investor/admin/withdrawals` | the withdrawal queue |
| `POST` | `/investor/admin/withdrawals/{id}/processing`, `/payment`, `/rejection` | take, pay (multipart, with the receipt and the identifier), reject |
| `GET` | `/investor/admin/withdrawals/{id}` | one withdrawal: the account, the holder, the states |
| `GET` | `/investor/me/accounts`, `/me/accounts/new?method=` | the investor's accounts, the form of one |
| `POST`, `DELETE` | `/investor/me/accounts`, `/me/accounts/{id}` | declare (`method`, `detail_<key>`), remove |
| `POST` | `/investor/me/accounts/{id}/default`, `/replacement` | make default, replace |
| `GET` | `/investor/me/movements`, `/me/documents` | the investor's movements, documents |
| `POST` | `/investor/invoices/{id}/cancellation` | cancel the request for an invoice |
| `GET`, `POST` | `/investor/admin/payout-methods` | the methods, create one |
| `GET`, `PUT` | `/investor/admin/payout-methods/{id}` | the builder, the method itself |
| `POST`, `PUT`, `DELETE` | `/investor/admin/payout-methods/{id}/fields[/{key}[/move]]` | a field of the draft |
| `PUT`, `POST` | `/investor/admin/payout-methods/{id}/rules`, `/publication` | the draft's rules, publish |
| `POST`, `DELETE` | `/investor/admin/payout-methods/{id}/activation` | offer, deactivate |
| `GET`, `POST` | `/investor/admin/integrations` | the integrations, create one (its secret shown once) |
| `POST`, `DELETE` | `/investor/admin/integrations/{id}/secret`, `/{id}` | rotate the secret, disable |
| `POST` | `/investor/admin/integrations/{id}/calls/{call}/reprocessing` | process a call again |
| `POST`, `GET` | `/investor/ingest/{integration}[/reconciliation]` | the internal API, on hesape's webhook module |
| `POST` | `/investor/me/payout-accounts` | obsolete: a PIX key or a bank account, through PIX and TED |

## The data path

Each entity embeds `model.Model` and declares its table beside it.
`aru model:build` generates the queries — `InvestorQuery.go` with
`Investors(db)`, and one per entity — which are committed and never edited by
hand; `aru model:build --check` fails when one is out of date.

`InvestorService` owns `*data.DB` and follows
`validate -> security.Authorize -> Grant -> Model terminal` in every exported
method, which the unit suite audits. Handlers never hold the database or start
a query. Every query starts at `Investors(s.db)` or its sibling and reads the
tenant from the Grant through `data.Tenant(g)`.

## Example

```bash
go run -tags example ./example
```

It opens SQLite in a temporary directory, migrates arandu-wallet and this
package, and runs one investor through a whole period: the contract with its
PDF, a sale and a renewal with the gateway's fee, a monthly cost, the closing
on the billing day, and the withdrawal of the invoice by PIX with the receipt.
It leaves nothing behind. The build tag is there so that installing this
package never compiles it.

## Tests

```bash
GOWORK=off go test ./... -race
```

The unit suite audits the data path, holds the policy, checks the
calculation, and builds every published view with the view compiler an
application uses — then renders each screen with sample data. The feature suite
runs the closings, statements, withdrawals and routes against SQLite with
arandu-wallet installed beside it.

## Licence

MIT. See [LICENSE.md](LICENSE.md).
