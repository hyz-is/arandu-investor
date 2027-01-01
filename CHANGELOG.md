# Changelog

Everything worth knowing about a release of Arandu Investor is recorded here.

The format follows [Keep a Changelog](https://keepachangelog.com/en/1.1.0/) and
the versions follow [Semantic Versioning](https://semver.org/spec/v2.0.0.html).

A published module version is immutable: Go serves it from the proxy forever, so
a release is corrected by another release and never by moving a tag.

## [0.11.1] - 2027-01-01

### Fixed

- **A contract is not closed on the day it was registered, nor on a billing day
  before it.** `CloseDue` ("close the contracts due today") and `Close` closed
  the period that ended on a billing day even when the contract had been
  registered on that day or later, so the investor was paid a month early. The
  first closing is now the first billing day strictly after both the start of
  the contract and the day its first version was registered, in
  `Config.Location`; entries dated before it are counted in that closing. An
  amendment does not put a closing off.
- `CloseDue` leaves out a contract with no ended period instead of reporting it
  in `failed`; `Close` refuses it with `nothing_to_close`, as before.
- The day `nothing_to_close` names is the next closing. It was a month late for
  a contract that started on the days before its billing day.

## [0.11.0] - 2026-12-13

### Added

- **Costs can be turned off** (`Config.WithoutCosts`, off by default). For an
  application whose contracts share the net of the fees alone and whose
  investors are shown no cost of running it:
  - a closing and a projection count no declared cost, including one declared
    before the option was turned on; an invoice closed earlier keeps its figures;
  - the routes `investor.costs.index`, `investor.admin.costs.index`,
    `investor.admin.costs.store` and `investor.admin.costs.end` are not
    registered, so their addresses answer 404;
  - `CreateCost`, `EndCost`, `Costs` and `AdminCosts` answer `ErrCostsOff`,
    which wraps `ErrNotFound`, after the policy has decided;
  - the monthly report has no "Costs" and no "Share of costs" column;
  - no JSON answer carries `cost`, `costs`, `cost_ratio_ppm`,
    `projected_costs` or `estimated_cost_ratio_ppm`;
  - `Boot` does not require the costs' screen (`modules.investor.admin.costs`).
- `Screen.ShowCosts`, which every published view reads: the statement, the
  projection, the investor's withdrawals and the admin's investor screen leave
  out every cost column, figure and sentence when it is false, and `AdminNav`
  leaves out the link to the costs. A view published by an earlier release
  still compiles and still draws the costs; publish again, or check
  `.ShowCosts` in it, to leave them out.
- The sentences `screen.statement_lead_without_costs` and
  `screen.projection_lead_without_costs`, in English and Brazilian Portuguese.

## [0.10.0] - 2026-11-24

### Added

- **Two modes of contract.** `Contract.Kind` is `ContractKind`: `KindInvestment`
  (the default, and what every contract that exists is) or `KindPartnership`, a
  partner who brings work and receives a share of the net. `ContractRequest.Kind`
  sets it; empty is an investment. The screens and the JSON say the mode.
- **Retention at source for a partnership with a person.** The INSS of the
  contribuinte individual (11%, up to the ceiling, with the month's payments
  counted together) and the IRRF of the monthly table (the simplified discount,
  the dependents and the reduction of Lei 15.270/2025) are held from the
  partner's part when the invoice is created. The invoice carries the part
  (`GrossPart()`), the base, rate and amount of each tax, the table used and the
  month, and the amount paid; the wallet is credited with it and the withdrawal
  asks for it. An investment holds nothing back, and a partner that is a company
  holds nothing back either. The calculation is behind `Withholder`
  (`Config.Withholder`; nil is `DefaultWithholder()`), with tables kept by the
  day they take effect (`WithholdingTable`, `NewBrazilWithholder`) and the table
  of 2026, `Withholding2026`, from the official sources named in the README. An
  accountant has to confirm it before the first real payment.
- `Investor.Dependents`, set by `CreateRequest.Dependents` and
  `UpdateRequest.Dependents` (nil keeps what there is).
- `InvestorService.InvoiceRPA` and the route `investor.invoices.rpa` (`GET
  /invoices/{id}/rpa`, `Paths.RPA`): the receipt of the payment to an autonomous
  worker of an invoice that held a retention, kept on the Disk of `Config.Files`.
  The annual income report carries the INSS and the IRRF by the month they were
  credited, and the monthly report gets their columns when the month has a
  retention.
- **Loss carried forward** (`ContractRequest.CarryLoss`, off by default): a period
  whose net is negative keeps the loss and takes it off the next periods until it
  is used up. `ComputeFiguresCarrying` is the calculation, `Invoice.CarriedIn`
  and `CarriedOut` the figures, `Statement.CarriedLoss` and
  `Projection.CarriedIn` what the open period starts with.
- **A pay day per contract** (`ContractRequest.PayDay`, 1 to 28, empty follows the
  application): `NextPayDay` and `InvestorService.NextPayoutOf`, which the
  summary reads before `Config.NextPayout`.
- **Separate products**: `InvestorService.SeparateProduct`, `JoinProduct` and
  `SeparateProducts`. A contract and a cost of "the whole application" do not
  cover a separate product; naming it covers it. `Scope.Separate` carries them.
  The activity log records `product.separated` and `product.joined`.
- Migrations, run by `aru migrate`: `20261124_0003_add_investor_dependents`,
  `20261124_0004_add_contract_kind_and_terms` (the kind, defaulting to
  `investment`, the carry option and the pay day),
  `20261124_0005_add_invoice_carry_and_withholding`,
  `20261124_0006_create_investor_separate_products` and
  `20261124_0007_widen_investor_separate_products_time_precision`.

### Changed

- `Invoice.Amount` is still what the investor is paid; for a partnership that is
  the part less the retention, and `GrossPart()` is the part. Nothing differs for
  an investment.
- The published views show the mode, the pay day and the retention columns, and
  the admin's forms ask for the mode, the pay day and the carry option. An
  application that published the views takes the new ones with
  `aru vendor:publish --tag=view --apply`; the page data only gained fields.
- `Contract`, `Invoice` and `Investor` gained fields, `ContractRow`, `InvoiceRow`
  and the page data of the screens too, and `Paths` the segment `RPA`.

## [0.9.2] - 2026-11-24

### Security

- An invoice already paid to the previous owner of a registration was offered
  for withdrawal to the new owner. The invoice's "paid" was read from the
  withdrawal request among the requests of whoever asked, and arandu-wallet
  lists a holder's own requests alone, so the new owner saw no request and the
  invoice as `available`; asking for it overwrote the request that carried the
  first payment's receipt. Now an invoice is recorded as `withdrawn` when its
  withdrawal is paid (`PayInvestorWithdrawal`) and when a transfer settles the
  previous owner's requests, an invoice that names a request the asker cannot
  see is not offered for a new one, and a request that paid an invoice is never
  replaced.
- A transfer and a closing of the same investor could cross: the closing loaded
  the owner before its transaction and deposited into a wallet the transfer had
  just left. The investor's row is now locked, and read again, inside the
  transaction of both, and a transfer checks the previous owner's wallet and
  withdrawals again as its last act. Two transfers at once cannot both pass.
- `InvestorsTransfer` (`investor.investors.transfer`) is no longer opened by the
  admin role or by `AdminAction`: it is held by the action alone, which the
  application grants to those it trusts with it.
- The activity entry of a transfer is written in the transaction of the
  transfer, so a transfer the log does not show did not happen.
- The activity entry `payout_account.added` carried the PIX key and the bank
  account number in its label; both are masked now.

### Changed

- A transfer is refused when its day is before the day the registration was
  made or before the day of the last transfer
  (`validation.transfer_day_before_created`, `validation.transfer_day_before_last`).
  The history is read by the day, then by the instant, then by the identifier.
- A refused login user and a refused document are told apart when the database
  refuses a write at the unique index.
- The open withdrawals of the previous owner are looked for by status, so a
  holder with many paid requests cannot hide an open one.
- The README says arandu-wallet, arandu-activitylog and this package have to be
  wired over the one `*data.DB` for the atomicity above to hold.

## [0.9.1] - 2026-11-24

### Fixed

- `investor_transfers`, created by 0.9.0, kept its date-time columns in whole
  seconds on PostgreSQL, as the module's other tables did before they were
  widened. The migration `20261124_0002_widen_investor_transfers_time_precision`
  raises them to microseconds; run `aru migrate`. Nothing else changes.

## [0.9.0] - 2026-11-24

### Added

- `InvestorService.Transfer` passes an investor to another person: the login
  user, the kind, the document, the names and the e-mail become the new
  owner's, with the day it takes effect (`EffectiveOn`, never a day to come)
  and a reason. The contracts, the entries, the invoices and the closings stay
  with the registration. It needs the new action `InvestorsTransfer`
  (`investor.investors.transfer`), which the admin role and the admin action
  open.
- The table `investor_transfers` (a migration, run by `aru migrate`) keeps the
  registration as it was before each transfer, and `InvestorService.Transfers`
  lists them by the day they took effect. The act is recorded in the activity log as
  `investor.transferred`, with the owner before and the owner after, the
  documents masked.
- Run `aru migrate`: the migration `20261124_0001_create_investor_transfers`
  creates `investor_transfers`.
- The previous owner's payout accounts in arandu-wallet are disabled by the
  transfer. A transfer is refused, with nothing changed, while the previous
  owner's investor wallet holds money or one of their withdrawals is open, when
  the new login user or document is another investor's, and when the day is
  still to come.

## [0.8.1] - 2026-11-21

### Fixed

- Ordering the admin's registry of investors by its type or its status was a
  500. The table offers both orderings in its headers (`?sort=kind` and
  `?sort=status`), and `InvestorService.List` allowed only `name` and
  `created_at`, so it returned a plain error that the router answered with a
  panic. `kind` (the investor's `person_kind`) and `status` are now ordering
  columns of the registry.
- A column the registry does not order by is a refused request, not a fault:
  `List` answers `validation.Errors{"sort": ...}` (the new line
  `validation.investors_sort`, in English and Brazilian Portuguese), which the
  router sends back to the form, where it used to be an unexpected error.

## [0.8.0] - 2026-11-20

### Changed

- The investor's panel is split into pages, each with only what is its own, and
  a menu at the top of every one reaches the others. `GET /me` is the summary:
  what is to receive, what was received and, when the application says it, the
  next payment. The lists moved out of it: `GET /me/withdrawals` (the closed
  periods with the request to withdraw, and the payout accounts),
  `GET /me/contract` (every version of the contract) and `GET /me/reports` (the
  files to download). Each is drawn by a published view of its own
  (`modules/investor/withdrawals`, `contract` and `reports`); `dashboard` is the
  summary and holds `SectionMenu`, which the other pages and the statement and
  projection draw in their header.
- `DashboardPageData` carries what the summary draws (`NextPayout`,
  `WithdrawableCount` and the four totals) and no longer the contracts,
  invoices, accounts and report links, which are the data of the new pages
  (`WithdrawalsPageData`, `ContractPageData`, `ReportsPageData`). The summary
  reads the invoices and nothing more.
- Asking for a withdrawal and declaring a payout account, both forms of the
  withdrawals page, send the browser back to that page and not to the summary.

### Added

- `Config.Sections` adds the application's own pages to the menu, each after a
  section it names (`Section.After`), and `Module.SectionLinks` answers the same
  list in the request's language for a page the application draws itself.
  `Screen.Sections` and `Screen.Section` carry it on every investor screen.
- `Config.NextPayout` tells the summary when the investor is paid next, which
  only the application knows. Nil draws the money asked for and not yet paid
  in its place.
- `Paths.Contract` (`/contract`, `/contrato`) and the routes
  `investor.me.withdrawals`, `investor.me.contract` and `investor.me.reports`.
  The JSON routes `/me/contracts` and `/me/invoices` are as they were.
- The lines `section.*` and the `screen.*` lines of the summary, in English and
  Brazilian Portuguese.

## [0.7.1] - 2026-11-20

### Fixed

- The module's own tables are widened to microseconds where an earlier framework
  default created them in whole seconds, as the other hyz-is modules' are. A
  migration (`20261120_0001_widen_investor_time_precision`) alters the date-time
  columns of the eight tables that are below microseconds on PostgreSQL; a table
  created in microseconds is left alone and SQLite has nothing to widen.

## [0.7.0] - 2026-11-19

### Added

- `MonthlyCharged`, a cost charged on one day of every month (the day of its
  `StartsOn`, 1 to 28, from `StartsOn` to `EndsOn`). Each charge is counted
  whole in the period its day falls in, whatever the billing day, and is never
  prorated by the days the period has: a server invoiced on the 23rd is a cost of
  the period of the 23rd. The costs screen offers it as "Mensal, no dia da
  cobrança" / "Monthly, on the day it is charged"; `CostRequest` refuses a
  `StartsOn` after the 28th for it.

## [0.6.2] - 2026-11-19

### Fixed

- A contract amended to start earlier is closed from the earliest start of its
  versions, as the investor's screens already read it. Before, the closing
  counted from the first version's start, so an aporte dated back by an
  amendment closed nothing in its first period.

## [0.5.0] - 2026-10-26

### Changed

- The published views draw their lists with the Kyse `v0.45.0` data table
  (shadcn/ui's): a toolbar with the search box and the faceted filters, the
  Asc, Desc and Hide menu on a sortable header, the columns menu, a footer with
  the row count, the page sizes and the full pager. Require Kyse `v0.45.0` and
  Framework `v0.67.0` with Hesape `v0.88.0` (the view layer's script from
  Hesape `v0.87.0` makes the menus, the selection and the swap work); the
  manifest floor is `framework = ">= 0.67"`.
- The lists that hold all their rows (the investor's contracts, invoices,
  withdrawable invoices and payout accounts, the statement, the projected
  costs, the admin's costs, withdrawals queue and an investor's contracts and
  invoices) are `Complete`: the browser searches, orders, filters and pages
  them, with `PageSize`, and `PageSizes` where a year at a time is useful. The
  admin's costs, registry, withdrawals and the investor's invoices get faceted
  filters (`TableRow.Facets`) drawn from the rows.
- The admin's books are paged, searched, filtered and ordered by the server as
  before, and the table is drawn from one state value
  (`components.DataTableValues`) built from the address, so every control keeps
  the others. The columns Source and External reference are no longer hidden at
  first: with the new state the hidden columns travel in the address (`hide`),
  and a list that starts with columns hidden could not show them again.
- The admin's registry steps to the next page of a list longer than one page
  through the table's own pager (`NextOnly`) instead of a button outside it.
- Numeric columns are aligned with `Align: "end"`; `"right"` is not a value of
  the new table. The empty header cells over the actions are named
  (`field.actions`). The requested-at column of the withdrawals queues orders by
  date (`SortValue`).
- The catalogue's `table` group follows the new table: `showing`, `per_page`
  and `page` are gone; `filter`, `rows`, `selected_count`, `rows_per_page`,
  `first`, `last`, `select_row`, `reset`, `clear_filters`, `no_facet_results`,
  `facet_selected`, `open_menu`, `actions_header`, `toggle_columns`, `asc`,
  `desc` and `hide` are new, in `en` and `pt-BR`. `Screen.TableLines` answers
  the new `components.DataTableLines`.

### Added

- `CompleteFilters`: the faceted filters of a list that holds all its rows,
  built from `TableRow.Facets`, with the count beside each value.
- `NextOnly`: the `components.Paginator` of a list read by cursor.
- `AdminEntriesPageData.PageSize` and `Hide`: the page size the books were
  read with and the hideable columns the address asked to hide
  (`?hide=source`), which the table draws its state from.

## [0.4.0] - 2026-10-25

### Changed

- Require Go `1.26.10`, the release that fixes the standard library
  vulnerabilities a module built on the Arandu kernel reaches (CVE-2026-111943
  in crypto/x509 and the net/http HTTP/2 and CONNECT fixes), Framework
  `v0.66.0` and Hesape `v0.85.0`; the manifest floor is
  `framework = ">= 0.66"`.

## [0.3.0] - 2026-10-23

### Added

- `Config.Locale`: the language every screen, validation message, report and
  activity description is written in, whatever the request negotiated
  (`"pt-BR"`). Empty follows `translation.Middleware` or
  `translation.InLocale`, then English.
- `Config.TitleSeparator`: the document title joins the screen's title to the
  application's `APP_NAME` the request carries ("Saques dos investidores —
  Alpr.sh"). `ChromeRequest.Title` stays the screen's own title.
- Validation messages in the request's language. Every route draws the
  messages of `validation.Errors` -- this package's, the framework helpers'
  ("is required") and arandu-wallet's -- again from the new `validation` group
  of the catalogue before the router answers them. `Labels.Message`,
  `Labels.Errors`, `Labels.Summary`, `Labels.Field`, `Labels.Month` and
  `Lines` for an application that calls the service itself.
- The error banner (`Screen.All`, `Screen.ErrorSummary`) names each field by
  its label in the catalogue: "Chave PIX: Preencha este campo.".
- The reports read the catalogue (`report` and `month` groups), and so do
  their file names; `Screen.SearchLabel` names every table's search box
  ("Buscar em Extrato"), and the search boxes say `control.search_placeholder`
  ("Buscar…").
- `DashboardPageData.ReportMonths` and `ReportYears`, `ReportLink`: the panel
  offers a monthly report only from the month the investor's first contract
  started (the latest 12) and an income report only from that year on; none
  before a contract exists (`screen.reports_empty`).
- `ContractRow.Period`: the contract's period, "20/09/2026 — em aberto" for a
  contract with no end; `ContractRow.Ends` reads `screen.open_ended` instead
  of a dash.
- A complete pt-BR catalogue, with tests that every locale has every key, that
  no pt-BR line is left in English, and that every message the code writes has
  a line.

### Changed

- `FallbackLocale` is `"en"`, as in the other hyz-is modules: a request that
  negotiated no locale is answered in English unless `Config.Locale` says
  otherwise. It was `"pt-BR"`.
- The investor's panel titles itself with `screen.dashboard_title`; the
  investor's name and document moved to the line above it.
- The statement's filters are a grid: one column on a phone, two on a tablet,
  one row on a desktop, every input on the same baseline. The card is a flex
  column in Basecoat, which pushed them to its right.
- Suspending a suspended investor, or reactivating an active one, answers
  "is already suspended" / "is already active" under `status`, without the
  identifier the model's error carried; reversing a reversal answers
  "is itself a reversal; record the original again instead" under `entry`.

## [0.2.0] - 2026-10-23

### Fixed

- Every screen answered 500 under Arandu Framework v0.62 and Hesape v0.78:
  the layouts there assert `hesape/view.Layout` (`Any`, `All`, `Flashed`,
  `FieldError`, `OldOr`), and the pages embedded `framework/view.Page`, which
  answers none of them. `Screen` now embeds `hesape/view.Page`, and answers
  `HasErrors` and `ErrorSummary` as well, so a page fits both contracts.

### Added

- `Config.Paths`, the segments every route is built from, with
  `DefaultPaths` (English, the addresses of v0.1) and `PortuguesePaths`
  (`/contratos`, `/faturas/{id}/saque`, `/faturas/{id}/comprovante`,
  `/conta-de-recebimento`, `/investidores`, `/saques`...); `Config.AdminPrefix`,
  where the admin's routes are mounted when they belong on another side of the
  application.
- `Module.InvestorRoutes` and `Module.AdminRoutes`, each half of `Routes`, for
  an application that mounts the investor's screens in its panel and the
  admin's in its operator console with each side's guards; `Config.Middleware`
  and `Config.AdminMiddleware`, run after `RequireAuth`.
- `Config.Chrome` and `ChromeRequest`: what the application's layout draws
  around a screen, carried on the page as `Screen.Chrome()`.
- `Module.URLs()`, `NewURLs` and `URLs`: every address of the package, for an
  application that links to them; `Screen.URLs`.
- `AdminAction` (`investor.admin`): the admin held as an arandu-permission
  action, opening what `AdminRole` opens; `IsAdmin`.
- Bank accounts beside PIX keys: `AddBankAccount`, `BankAccountRequest`,
  `BankAccountTypes`, `PayoutPix`, `PayoutBank`; the payout account route takes
  `kind=bank` with `bank`, `branch`, `account_number` and `account_type`.
- `Config.Activity`: every act that changes something is recorded in
  arandu-activitylog under the Grant it was authorized with, in the log
  `ActivityLogName` (`investor`), with the events `Event*`.
- The investor's panel lists the payout accounts, the invoices that can be
  asked for with "Solicitar saque", and every withdrawal with its state and
  "Ver comprovante"; the admin's queue is a data table with "Iniciar
  pagamento", "Marcar como pago" with the receipt, and "Rejeitar".
  `Screen.WithdrawForm`, `Screen.PayForm`, `Screen.BankAccountTypeOptions`;
  `DashboardPageData.PayoutAccountsURL`; `AccountOption.Kind`.

### Changed

- Requires Framework v0.62.1, Hesape v0.78.0, Kyse v0.41.0, arandu-wallet
  v0.17.0, arandu-br v0.4.1 and arandu-activitylog v0.4.0; the manifest's
  framework floor is `>= 0.62`.
- `Screen` embeds `hesape/view.Page` instead of `framework/view.Page`, and
  `FormState` likewise. Route names and the default addresses are unchanged.

## [0.1.1] - 2026-10-13

### Fixed

- An investor could ask arandu-wallet's own route for a withdrawal of any
  part of their wallet, around the rule that an invoice is withdrawn whole and
  around the invoice's record of it. The investor's wallet is now opened with
  `PayoutVia: "investor"` (arandu-wallet v0.13.0), and this package asks with
  the same name, so the wallet refuses every request that did not come through
  `WithdrawInvoice`. `PayoutVia` is exported.

### Changed

- Requires arandu-wallet v0.13.0.

## [0.1.0] - 2026-10-12

The first release: angel-investor revenue sharing over arandu-wallet.

### Added

- Investors, natural persons (CPF) and companies (CNPJ), each tied to the
  login user who reads their panel; suspended investors keep their history and
  are left out of new closings.
- Contracts with the share in basis points, the billing day (1–28), the
  products whose revenue counts or the whole application, and the signed PDF
  kept on the application's Disk under the tenant's prefix. Amendments are new
  versions of the same contract; the old one is kept as superseded.
- The books: sales, renewals, refunds, fees, expenses, taxes and adjustments,
  recorded by the application's code (`RecordEntry`, idempotent by external
  reference) or typed by the admin, and undone only by reversals.
- Costs, monthly, yearly or once, for the whole application or some products,
  prorated by the days of the billing month and shared out over the products
  by their revenue.
- The closing of a contract's period on its billing day: gross, fees, costs,
  net and the cost ratio every statement line carries; the investor's share of
  the net deposited in their `investor` wallet in arandu-wallet as an invoice.
  A net of zero or less closes with nothing due and no loss carried over. Late
  entries count in the next closing, never twice. `CloseDue` closes every
  contract due on a day.
- The statement of a contract, with each line's part of the costs, and the
  projection of the open period.
- Withdrawals through arandu-wallet's withdrawal requests: the investor
  declares a PIX key in the name of their registration and asks for an invoice,
  whole; the operator takes it, pays it outside the system and attaches the
  receipt, or rejects it with a reason. Unpaid invoices turn overdue once a
  later period closes.
- The monthly report and the yearly income report as `.xlsx`.
- Eight screens on Kyse components and `components.DataTable` — the investor's
  panel, statement and projection; the admin's registry, investor, books,
  costs and withdrawals — in pt-BR and English, with the application's
  catalogue asked first.
- The actions `InvestorsManage`, `EntriesManage`, `CostsManage`,
  `DashboardView`, `ContractView` and `ReportsView`, and the role
  `investor.admin`.
- The migrations `20261012_0001_create_investors`,
  `20261012_0002_create_investor_contracts`,
  `20261012_0003_create_investor_contract_products`,
  `20261012_0004_create_investor_entries`,
  `20261012_0005_create_investor_cost_items`,
  `20261012_0006_create_investor_cost_item_products`,
  `20261012_0007_create_investor_invoices` and
  `20261012_0008_create_investor_invoice_entries`.

