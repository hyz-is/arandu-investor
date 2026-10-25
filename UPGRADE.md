# Upgrade Guide

## Unreleased

## v0.4.0

`go get github.com/hyz-is/arandu-investor@v0.4.0` with arandu-wallet v0.18.0,
Framework v0.63.0 and Hesape v0.84.0, then `aru migrate`, then republish the
views with `aru vendor:publish --tag=view` (compare, then `--apply`) and run
`aru view:build`.

- `ContractRequest.ShareBase` is required: a contract or an amendment without
  it is refused with `share_base` "must be gross or net". Code that registers
  contracts passes `investor.ShareOfNet` to keep the calculation it had, or
  `investor.ShareOfGross`. `ContractRequest.ShowCosts` is false when left out,
  which hides the costs from the investor: pass `true` to keep showing them.
  The forms take `share_base` and `show_costs=1`.
- The contracts already registered stay `net` with the costs shown. Moving
  one to the gross, or hiding its costs, is an amendment
  (`AmendContract`), never an update of the row.
- The statement's JSON lines carry `public_ref` instead of `description` and
  `external_ref`; a published statement view that drew `r.Description`
  draws nothing there now and draws `r.PublicRef` instead.
- `aru migrate` creates `investor_payout_methods`,
  `investor_payout_method_versions`, `investor_payout_account_links` and
  `investor_withdrawals`, seeds PIX and TED (active) and Crypto (draft) for
  every tenant that has investors, in the language of `Config.Locale`, and
  links every `pix` and `bank` account in arandu-wallet to PIX v1 or TED v1,
  the most recent enabled one as the default. Check it with
  `SELECT kind, COUNT(*) FROM wallet_payout_accounts GROUP BY kind` against
  `SELECT COUNT(*) FROM investor_payout_account_links`.
- Obsolete, still answering in this version: `POST Prefix + Me +
  PayoutAccounts` (`investor.me.payout_accounts.store`) with `kind=bank` or
  the PIX fields, and `AddPixAccount` / `AddBankAccount`. Post to
  `investor.me.accounts.store` with `method=<slug>` and `detail_<key>` inputs,
  or call `DeclarePayoutAccount`.
- Paying a PIX now needs its real end-to-end identifier (E + 31 letters and
  digits); a TED needs its control number. An identifier that does not match
  the method's pattern is refused under `end_to_end_id`.
- Paying, taking and rejecting ask for `WithdrawalsOperate`: the admin who is
  also arandu-wallet's operator (`wallet.operator`). Give both to the finance
  group in arandu-permission.
- `InvestorService.Withdrawals` is gone: call `WithdrawalQueue`.
- The queue reads `investor_withdrawals`. A withdrawal operated through
  arandu-wallet's own routes reaches it the next time the queue or the
  withdrawal is read here, from the 200 latest requests the wallet answers.
- Views to merge into published copies: `statement`, `projection`,
  `dashboard`, `admin/investor`, `admin/entries` and `admin/withdrawals`
  (rewritten as a server-side table); new: `accounts`, `account-form`,
  `invoices`, `movements`, `contracts`, `documents`,
  `admin/payout-methods`, `admin/payout-method` and `admin/withdrawal`.
  `aru vendor:publish --tag=view` lists them; publish the new ones with
  `--apply`, merge the changed ones by hand, then `aru view:build`.
- The internal API: pass `Config.Key` (APP_KEY), put
  `investorModule.Receivers()` in `webhook.Config.Receivers`, register the
  webhook module, exempt its receive paths from CSRF
  (`webhooks.CSRFExemptPaths()`), run its migrations and its scheduled
  clean, and call `investorModule.UseCalls(webhooks.CallService())`. Give the
  admin `investor.integrations.manage` and the webhook module's `CallList`,
  `CallView` and `CallProcess` actions. Then create an integration on the
  admin's screen and give its id and secret to the sender.
- The field type `crypto_address` (bech32, base58check, EIP-55 checksums)
  the specification named is not in the catalogue: validating a crypto
  address is a reusable capability no module of the ecosystem owns yet. The
  seeded Crypto method draws the address as text, up to 128 characters,
  until that owner exists.

## v0.3.0

`go get github.com/hyz-is/arandu-investor@v0.3.0`, then republish the views
with `aru vendor:publish --tag=view --apply` and run `aru view:build`: the
dashboard, the statement and every table with a search box changed. Merge the
new markup into views you edited (`.ReportMonths`, `.ReportYears`, `c.Period`,
`SearchLabel: data.SearchLabel(...)`, the statement's filter grid).

- `FallbackLocale` changed value from `"pt-BR"` to `"en"`. An application that
  relied on the screens being in Portuguese without saying so sets
  `Config.Locale: "pt-BR"`; one that negotiates the locale per request keeps
  working as it did.
- To title the screens "Título — <APP_NAME>", set `Config.TitleSeparator`
  (`" — "`). The name is the one the Application puts on the request; nothing
  else is configured.
- Nothing else is incompatible: route names, addresses and tables are
  v0.2.0's. English validation messages are unchanged, except the two
  `status` messages and the `entry` message named in the changelog, which no
  longer carry an identifier.

## v0.2.0

Require Framework v0.62.1 and Hesape v0.78.0 (`go get` them with this
release), then republish the views with `aru vendor:publish --tag=view
--apply` and run `aru view:build`: the dashboard and the admin's withdrawals
changed.

- `Screen.Page` is `hesape/view.Page` now. A published view or a layout that
  named `framework/view.Page`, or called `HasErrors`/`ErrorSummary` on it,
  keeps working through `Screen`; code that built a `Screen` by hand passes a
  `hesape/view.Page` (`view.New(ctx, title)` from `hesape/view`).
- `FormState` embeds `hesape/view.Page`.
- Nothing moved: route names and the default addresses are v0.1.1's. To serve
  the routes in Portuguese, set `Config.Paths: investor.PortuguesePaths`.
- To keep the admin out of the investors' side, set `Config.AdminPrefix` and
  mount `Module.InvestorRoutes` and `Module.AdminRoutes` in their own groups
  instead of `Module.Routes`.
- What `apidiff` reports as incompatible, and what to write instead:
  - `Screen.Page`, `FormState.Page`, `DashboardPageData.Page`,
    `StatementPageData.Page`, `ProjectionPageData.Page`,
    `AdminInvestorsPageData.Page`, `AdminInvestorPageData.Page`,
    `AdminCostsPageData.Page`, `AdminEntriesPageData.Page` and
    `AdminWithdrawalsPageData.Page` are `hesape/view.Page`; build them with
    hesape's `view.New`.
  - `github.com/arandu-io/framework/view.Page.WithToken` promoted through those
    pages now answers `hesape/view.Page`.
  - `Config` and `Module` are no longer comparable: `Config` holds the
    middleware and the chrome function. Compare their fields, never the values.
  - `New` and `(*Module).Routes` keep their signatures; the framework types in
    them are the v0.62.1 ones.
- An admin may now hold `investor.AdminAction` through arandu-permission
  instead of the role `investor.admin`. arandu-wallet still asks for its role
  `wallet.operator` to pay a withdrawal or deposit an invoice.

## v0.1.1

Run `aru migrate` for arandu-wallet v0.13.0's `20261013_0018_add_wallet_payout_via`.
An investor's wallet opened by v0.1.0 has an empty `payout_via` and still takes
requests from the wallet's own route; set it once:
`UPDATE wallets SET payout_via = 'investor' WHERE slug = 'investor';`

## v0.1.0

The first release. Install arandu-wallet v0.12.0 or newer beside it, wire both
in `bootstrap/app.go` as the README shows, run `aru migrate`, publish the views
with `aru vendor:publish --tag=view --apply`, run `aru view:build`, and import
the two view directories it writes. Give the admin the roles `investor.admin`
and `wallet.operator` through arandu-permission.
