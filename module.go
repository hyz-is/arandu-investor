// Package investor is an Arandu module: one entity with its generated query, one
// policy that decides about it, one service that orchestrates each use case, and
// the routes that reach them.
//
// The files are laid out by role rather than by layer, so the whole package
// reads top to bottom:
//
//	module.go      -> registration, routes, handlers and migrations
//	config.go      -> what the application passes in
//	model.go       -> the entity, and what it may answer with
//	policy.go      -> who may do what
//	service.go     -> the use cases, and Model access after authorization
//	views.go       -> the files the application takes ownership of
//
// An application registers it explicitly. There is no service provider, no
// container and no discovery: the wiring is three lines somebody wrote, and
// reading them is how they learn what the application is made of.
package investor

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"mime"
	stdhttp "net/http"
	"net/url"
	"strconv"
	"strings"
	"time"

	"github.com/arandu-io/framework/data"
	"github.com/arandu-io/framework/foundation"
	fhttp "github.com/arandu-io/framework/http"
	"github.com/arandu-io/framework/http/middleware"
	"github.com/arandu-io/framework/security"
	"github.com/arandu-io/framework/validation"
	"github.com/arandu-io/hesape/database/migrations"
	"github.com/arandu-io/hesape/database/schema"
	hview "github.com/arandu-io/hesape/view"
	"github.com/arandu-io/hesape/webhook"
	"github.com/arandu-io/kyse/components"
	wallet "github.com/hyz-is/arandu-wallet"
)

// Module is what the application registers.
//
// It implements foundation.Module, which is Name and Routes and nothing else --
// that pair is the whole public contract between a package and the framework.
//
// It also implements foundation.Migratable, because it owns a table, and
// foundation.Publishable, because it hands view sources to the project. The
// other optional interfaces are declared beside Module in the framework and are
// opted into the same way, by implementing them: Bootable to prepare state at
// boot, Background to run a loop of its own, Schedulable to declare work for
// the scheduler, Health to report on the storage it depends on, Closable to
// give resources back at shutdown.
type Module struct {
	cfg      Config
	svc      *InvestorService
	sessions *security.SessionStore
}

// Compile-time proof that the module honors the contracts it claims.
var (
	_ foundation.Module      = (*Module)(nil)
	_ foundation.Migratable  = (*Module)(nil)
	_ foundation.Bootable    = (*Module)(nil)
	_ foundation.Publishable = (*Module)(nil)
)

// New returns the module, or the reason it cannot be built.
//
// The collaborators are parameters and not fields somebody fills in afterwards:
// a module that could be registered half-wired is a module whose first request
// is the thing that reports the missing half.
//
// It returns an error rather than panicking or carrying on, because everything
// it refuses is a wiring mistake, and a wiring mistake found at boot costs one
// restart. The same mistake found later is a request that reached a nil handle.
func New(cfg Config, db *data.DB, sessions *security.SessionStore) (*Module, error) {
	if err := cfg.Validate(); err != nil {
		return nil, err
	}
	if db == nil {
		return nil, errors.New("investor: New needs a database handle: this package owns a table, and there is no in-memory mode that would let it start without one")
	}
	if sessions == nil {
		return nil, errors.New("investor: New needs a session store: every route is mounted behind RequireAuth, which reads it to admit a request and to put who is asking on it")
	}
	cfg = cfg.withDefaults()
	svc := NewInvestorService(db)
	svc.files = cfg.Files
	svc.loc = cfg.Location
	svc.wallets = cfg.Wallet
	svc.payer = cfg.Payer
	svc.activity = cfg.Activity
	if len(cfg.Key) > 0 {
		seal, err := newSealer(cfg.Key)
		if err != nil {
			return nil, err
		}
		svc.sealer = seal
	}
	if cfg.Now != nil {
		now := cfg.Now
		svc.now = func() time.Time { return now().UTC() }
	}
	m := &Module{
		cfg:      cfg,
		svc:      svc,
		sessions: sessions,
	}
	labels := m.Labels(cfg.Locale)
	svc.describe = func(event string) string { return labels.T("activity." + strings.ReplaceAll(event, ".", "_")) }
	svc.labels = func(ctx context.Context) Labels { return m.Labels(m.locale(ctx)) }
	return m, nil
}

// UseCalls hands the module hesape's webhook CallService, where the internal
// API's calls are stored, so the integrations screen lists them and
// processes a failed one again. It is the one piece of wiring after New,
// because the webhook module is built from the receivers this module
// answers:
//
//	webhooks, err := webhook.New(webhook.Config{Key: appKey, Receivers: investorModule.Receivers()}, db, guard)
//	investorModule.UseCalls(webhooks.CallService())
//
// Without it the screen says the calls are not wired and the receivers
// still take calls.
func (m *Module) UseCalls(calls *webhook.CallService) { m.svc.calls = calls }

// Service is the use cases, for an application that calls them from its own
// code: the events endpoint it owns, a job, a command. Every method asks the
// policy, so handing it out opens nothing.
func (m *Module) Service() *InvestorService { return m.svc }

// Name is the module identifier: a lowercase slug, stable, no spaces.
//
// It is what `aru route:list` groups by and what the route names are prefixed with,
// so changing it changes addresses that other code has already written down.
func (m *Module) Name() string { return "investor" }

// Routes registers every route of the module: the investor's and the admin's.
//
// They are named, so a URL is built from a name rather than written out a
// second time somewhere else -- two spellings of one address disagree, and the
// failure when they do is a link to a 404.
//
// Every route needs somebody signed in, so the guard is mounted once, on the
// router they are registered on, rather than route by route: r is replaced by
// the guarded group before the first registration, and no unguarded router is
// left in scope for the next route to be added to. RequireAuth sends a request
// with no session to the sign-in screen, and puts the subject of one that has a
// session on its context, where a handler reads it with ctx.User;
// Config.Middleware runs after it, and Config.AdminMiddleware after that on
// the admin's routes.
func (m *Module) Routes(r *fhttp.Router) {
	m.InvestorRoutes(r)
	m.AdminRoutes(r)
}

// InvestorRoutes registers the investor's own routes alone, under Prefix, for
// an application that mounts them inside its own side -- a customer's panel --
// with that side's guards on r.
func (m *Module) InvestorRoutes(r *fhttp.Router) { m.register(r, false) }

// AdminRoutes registers the admin's routes alone, under AdminPrefix, for an
// application that mounts them inside its operator console with that
// console's guards on r.
func (m *Module) AdminRoutes(r *fhttp.Router) { m.register(r, true) }

func (m *Module) register(r *fhttp.Router, admin bool) {
	guards := []fhttp.Middleware{middleware.RequireAuth(m.sessions)}
	for _, mw := range m.cfg.Middleware {
		guards = append(guards, mw)
	}
	if admin {
		for _, mw := range m.cfg.AdminMiddleware {
			guards = append(guards, mw)
		}
	}
	r = r.Group("", guards...)
	handlers := m.handlers()
	for _, rt := range routeTable(m.cfg) {
		if rt.admin != admin {
			continue
		}
		r.Action(rt.method, rt.path, m.localized(handlers[rt.name])).Name(rt.name)
	}
}

// handlers are the handlers of the route table, by route name.
func (m *Module) handlers() map[string]func(*fhttp.Context) error {
	return map[string]func(*fhttp.Context) error{
		"investor.me":                         m.mine,
		"investor.me.contracts":               m.myContracts,
		"investor.contracts.file":             m.contractFile,
		"investor.contracts.statement":        m.statement,
		"investor.contracts.projection":       m.projection,
		"investor.costs.index":                m.costs,
		"investor.me.invoices":                m.myInvoices,
		"investor.invoices.withdraw":          m.withdrawInvoice,
		"investor.me.reports.monthly":         m.myMonthlyReport,
		"investor.me.reports.annual":          m.myAnnualReport,
		"investor.me.payout_accounts.store":   m.storePayoutAccount,
		"investor.invoices.receipt":           m.invoiceReceipt,
		"investor.admin.investors.index":      m.index,
		"investor.admin.investors.store":      m.store,
		"investor.admin.investors.show":       m.show,
		"investor.admin.investors.update":     m.update,
		"investor.admin.investors.suspend":    m.suspend,
		"investor.admin.investors.reactivate": m.reactivate,
		"investor.admin.contracts.index":      m.contracts,
		"investor.admin.contracts.store":      m.storeContract,
		"investor.admin.contracts.amend":      m.amendContract,
		"investor.admin.entries.index":        m.entries,
		"investor.admin.entries.store":        m.storeEntry,
		"investor.admin.entries.reverse":      m.reverseEntry,
		"investor.admin.costs.index":          m.adminCosts,
		"investor.admin.costs.store":          m.storeCost,
		"investor.admin.costs.end":            m.endCost,
		"investor.admin.closings.store":       m.closeContract,
		"investor.admin.closings.due":         m.closeDue,
		"investor.admin.invoices.index":       m.invoices,
		"investor.admin.reports.monthly":      m.monthlyReport,
		"investor.admin.reports.annual":       m.annualReport,
		"investor.admin.withdrawals.index":    m.withdrawals,
		"investor.admin.withdrawals.process":  m.startWithdrawal,
		"investor.admin.withdrawals.pay":      m.payWithdrawal,
		"investor.admin.withdrawals.reject":   m.rejectWithdrawal,

		"investor.invoices.cancel":                     m.cancelWithdrawal,
		"investor.me.accounts.index":                   m.myAccounts,
		"investor.me.accounts.create":                  m.newAccount,
		"investor.me.accounts.store":                   m.storeAccount,
		"investor.me.accounts.default":                 m.defaultAccount,
		"investor.me.accounts.edit":                    m.editAccount,
		"investor.me.accounts.replace":                 m.replaceAccount,
		"investor.me.accounts.destroy":                 m.destroyAccount,
		"investor.me.movements":                        m.movements,
		"investor.me.documents":                        m.documents,
		"investor.admin.withdrawals.show":              m.withdrawal,
		"investor.admin.payout_methods.index":          m.payoutMethods,
		"investor.admin.payout_methods.store":          m.storePayoutMethod,
		"investor.admin.payout_methods.show":           m.payoutMethod,
		"investor.admin.payout_methods.update":         m.updatePayoutMethod,
		"investor.admin.payout_methods.fields.store":   m.storeField,
		"investor.admin.payout_methods.fields.update":  m.updateField,
		"investor.admin.payout_methods.fields.destroy": m.destroyField,
		"investor.admin.payout_methods.fields.move":    m.moveField,
		"investor.admin.payout_methods.rules":          m.updateRules,
		"investor.admin.payout_methods.publish":        m.publishMethod,
		"investor.admin.payout_methods.activate":       m.activateMethod,
		"investor.admin.payout_methods.deactivate":     m.deactivateMethod,
		"investor.admin.integrations.index":            m.integrations,
		"investor.admin.integrations.store":            m.storeIntegration,
		"investor.admin.integrations.rotate":           m.rotateIntegration,
		"investor.admin.integrations.destroy":          m.disableIntegration,
		"investor.admin.integrations.reprocess":        m.reprocessCall,
	}
}

// screen is what every page of this package is drawn with: the page hesape's
// view.New builds, the application's chrome from Config.Chrome, the sentences
// in the language the request negotiated, and where the package is mounted.
func (m *Module) screen(ctx *fhttp.Context, who security.Subject, titleKey string, admin bool) (Screen, error) {
	labels := m.Labels(m.locale(ctx.Ctx()))
	title := labels.T(titleKey)
	page := hview.New(ctx, title)
	page.Title = m.documentTitle(title, page.AppName)
	page.Authenticated = who.ID != ""
	sc := Screen{Page: page, Labels: labels, Prefix: m.cfg.Prefix, URLs: m.URLs()}
	if m.cfg.Chrome != nil {
		chrome, err := m.cfg.Chrome(ctx, ChromeRequest{Title: title, Admin: admin, Subject: who, Page: page})
		if err != nil {
			return Screen{}, err
		}
		sc.chrome = chrome
	}
	return sc, nil
}

// documentTitle is what the browser tab shows for a screen: its title, and
// the application's name after Config.TitleSeparator when both are there.
func (m *Module) documentTitle(title, appName string) string {
	if m.cfg.TitleSeparator == "" || strings.TrimSpace(appName) == "" {
		return title
	}
	return title + m.cfg.TitleSeparator + appName
}

// localized answers a rejected input in the request's language: the messages
// of validation.Errors -- this package's, the framework helpers', and
// arandu-wallet's -- are drawn again from the catalogue before the router
// puts them in the flash, or in a 422 for a client that asked for JSON. Every
// other answer passes through untouched.
func (m *Module) localized(handler func(*fhttp.Context) error) func(*fhttp.Context) error {
	return func(ctx *fhttp.Context) error {
		err := handler(ctx)
		var errs validation.Errors
		if err == nil || !errors.As(err, &errs) {
			return err
		}
		return m.Labels(m.locale(ctx.Ctx())).Errors(errs)
	}
}

// today is the day it is in the application's timezone.
func (m *Module) today() Day { return DayOf(m.svc.now(), m.cfg.Location) }

// PublishCommand is what an application runs to take ownership of the views
// this package offers.
//
// It is spelled out as a constant so that whatever says it -- the refusal
// below, or a message an application writes for its own operators -- says one
// thing. A person who is told two different commands for one job tries both.
//
// The command reads the modules the application registered and writes what each
// one declares, which is why it is the application's command and not this
// package's: nothing outside the application knows which modules it holds.
const PublishCommand = "aru vendor:publish --apply"

// Boot refuses to serve when a view this package renders is not in the binary.
//
// A compiled view registers itself from init(), so by the time anything boots
// the question has one answer already: either the application published the
// files, compiled them and imported the package they became, or it did not.
// Asking here turns "did anybody run the install command" into one refusal at
// start-up that names the views and the command, instead of a 500 on the first
// request that reached one of them -- which is where it used to be answered,
// once per page, to whoever happened to open it.
//
// It also holds the destination. Every file the archive offers has to land
// under the module directory named after this module: an archive that reached
// resources/views/home.kyse.go would land on a page the application wrote, and
// what publishes the files writes what the archive says.
func (m *Module) Boot(context.Context) error {
	prefix := viewRoot + "/" + moduleDir + "/" + m.Name() + "/"
	var stray []string
	for _, path := range PublishedPaths() {
		if !strings.HasPrefix(path, prefix) {
			stray = append(stray, path)
		}
	}
	if len(stray) > 0 {
		return fmt.Errorf("investor: %s would be published outside %s, where it lands on a file the application wrote",
			strings.Join(stray, ", "), prefix)
	}

	registered := make(map[string]bool)
	for _, name := range hview.Registered() {
		registered[name] = true
	}
	var missing []string
	for _, name := range ViewNames() {
		if !registered[name] {
			missing = append(missing, name)
		}
	}
	if len(missing) > 0 {
		// The compiled packages are named because the import is the half of the
		// install nothing else can do: the command writes the sources, the view
		// compiler turns them into Go, and a package the application does not
		// import is not linked at all.
		imports := make([]string, 0, len(ViewPackages()))
		for _, pkg := range ViewPackages() {
			imports = append(imports, "<module path>/"+pkg)
		}
		return fmt.Errorf("investor: no view is registered as %s. Run `%s`, then `aru view:build`, then import %s in bootstrap/app.go",
			strings.Join(missing, ", "), PublishCommand, strings.Join(imports, ", "))
	}
	return nil
}

// Handlers are thin on purpose: read the input, ask the service, answer. No
// rule, database handle or Model construction lives here. A handler that
// reached data directly would skip the service's policy boundary, and the
// layout makes that visible rather than relying on review.
//
// Who is asking comes from ctx.User, which reads the subject RequireAuth put on
// the request. No handler loads the session again or takes an identity from the
// input. The second value ctx.User answers is not consulted: behind the guard
// there is always a subject, and were there none, the zero subject it answers
// would be refused by security.Authorize before any policy ran.
//
// An error from the service is returned as it is, and the router answers it:
// validation.Errors goes back where the request came from with the messages in
// the flash, ErrNotFound is 404 because it wraps model.ErrModelNotFound, and a
// policy refusal is 403. The answer is the status and its standard sentence,
// never the error's own text -- telling a client why a policy said no tells it
// what exists, one request at a time, and the reason belongs in the log. Any
// other error is one nobody expected, and it reaches the error page rather than
// a 200 with an empty body.

// index answers a page of records.
func (m *Module) index(ctx *fhttp.Context) error {
	query := data.Query{
		Sort:   ctx.Query("sort"),
		Cursor: ctx.Query("cursor"),
		Limit:  m.cfg.PageSize,
	}

	who, _ := ctx.User()
	records, err := m.svc.List(ctx.Ctx(), who, query)
	if err != nil {
		return err
	}

	// A full page is the only one that can have a successor. A short page is
	// the last one, and offering a cursor for it would be offering a next page
	// that comes back empty.
	cursor := ""
	if len(records) == m.cfg.PageSize {
		cursor = records[len(records)-1].ID
	}
	if ctx.WantsJSON() {
		return ctx.JSON(stdhttp.StatusOK, collectionFromPointers(records, cursor))
	}
	sc, err := m.screen(ctx, who, "screen.admin_investors_title", true)
	if err != nil {
		return err
	}
	rows := make([]InvestorRow, 0, len(records))
	for _, r := range records {
		rows = append(rows, investorRow(m.URLs(), sc.Labels, r))
	}
	return ctx.View(ViewAdminInvestors, AdminInvestorsPageData{
		Screen: sc, Rows: rows, StoreURL: m.URLs().Investors(),
		Next: cursor, NextURL: nextPageURL(m.URLs().Investors(), cursor),
	})
}

// nextPageURL is the address of the page after the one shown, empty on the
// last.
func nextPageURL(base, cursor string) string {
	if cursor == "" {
		return ""
	}
	return base + "?cursor=" + url.QueryEscape(cursor)
}

// show answers one record.
func (m *Module) show(ctx *fhttp.Context) error {
	who, _ := ctx.User()
	record, err := m.svc.Find(ctx.Ctx(), who, ctx.Param("id"))
	if err != nil {
		return err
	}
	if ctx.WantsJSON() {
		return ctx.JSON(stdhttp.StatusOK, resourceFromPointer(record))
	}
	contracts, err := m.svc.InvestorContracts(ctx.Ctx(), who, record.ID)
	if err != nil {
		return err
	}
	invoices, err := m.svc.InvoiceViews(ctx.Ctx(), who, record.ID)
	if err != nil {
		return err
	}
	accounts, err := m.svc.PayoutAccountViews(ctx.Ctx(), who, record.ID)
	if err != nil {
		return err
	}
	sc, err := m.screen(ctx, who, "screen.admin_investor_title", true)
	if err != nil {
		return err
	}
	now := m.svc.now().In(m.cfg.Location)
	u := m.URLs()
	return ctx.View(ViewAdminInvestor, AdminInvestorPageData{
		Screen:              sc,
		Accounts:            accountCards(m.URLs(), sc.Labels, accounts),
		Investor:            investorRow(m.URLs(), sc.Labels, record),
		LegalName:           record.LegalName,
		LegalRepresentative: record.LegalRepresentative,
		Contracts:           contractRows(m.URLs(), sc.Labels, contracts),
		Invoices:            invoiceRows(m.URLs(), sc.Labels, invoices),
		ContractStoreURL:    u.InvestorContracts(record.ID),
		UpdateURL:           u.Investor(record.ID),
		SuspensionURL:       u.Suspension(record.ID),
		ReportsURL:          u.InvestorReports(record.ID),
		Year:                now.Year(),
		Month:               int(now.Month()),
		Today:               string(m.today()),
	})
}

// mine answers the investor whose login user is asking.
func (m *Module) mine(ctx *fhttp.Context) error {
	who, _ := ctx.User()
	record, err := m.svc.Mine(ctx.Ctx(), who)
	if err != nil {
		return err
	}
	if ctx.WantsJSON() {
		return ctx.JSON(stdhttp.StatusOK, resourceFromPointer(record))
	}
	contracts, err := m.svc.InvestorContracts(ctx.Ctx(), who, record.ID)
	if err != nil {
		return err
	}
	invoices, err := m.svc.InvoiceViews(ctx.Ctx(), who, record.ID)
	if err != nil {
		return err
	}
	accounts, err := m.svc.PayoutAccountViews(ctx.Ctx(), who, record.ID)
	if err != nil {
		return err
	}
	sc, err := m.screen(ctx, who, "screen.dashboard_title", false)
	if err != nil {
		return err
	}
	now := m.svc.now().In(m.cfg.Location)
	available, held, year, withdrawn := invoiceTotals(invoices, now.Year())
	row := investorRow(m.URLs(), sc.Labels, record)
	months, years := reportLinks(m.URLs().MyReports(), contracts, now)
	return ctx.View(ViewDashboard, DashboardPageData{
		Screen:            sc,
		Investor:          row.Name,
		Document:          row.Document,
		Available:         brl(available),
		Held:              brl(held),
		ReceivedYear:      brl(year),
		WithdrawnTotal:    brl(withdrawn),
		Contracts:         contractRows(m.URLs(), sc.Labels, contracts),
		Invoices:          invoiceRows(m.URLs(), sc.Labels, invoices),
		Accounts:          usableAccountOptions(accounts),
		Year:              now.Year(),
		Month:             int(now.Month()),
		ReportsURL:        m.URLs().MyReports(),
		PixURL:            m.URLs().PayoutAccounts(),
		PayoutAccountsURL: m.URLs().PayoutAccounts(),
		ReportMonths:      months,
		ReportYears:       years,
		ShowCosts:         anyCostsShown(invoices),
	})
}

// anyCostsShown says whether any of the invoices carries its costs, so a
// table of them draws the columns.
func anyCostsShown(views []InvoiceView) bool {
	for _, v := range views {
		if v.ShowCosts {
			return true
		}
	}
	return false
}

// store registers one investor.
func (m *Module) store(ctx *fhttp.Context) error {
	in := CreateRequest{
		UserID:              ctx.Input("user_id"),
		Kind:                PersonKind(ctx.Input("person_kind")),
		Document:            ctx.Input("document"),
		Name:                ctx.Input("name"),
		LegalName:           ctx.Input("legal_name"),
		LegalRepresentative: ctx.Input("legal_representative"),
		Email:               ctx.Input("email"),
	}

	who, _ := ctx.User()
	record, err := m.svc.Create(ctx.Ctx(), who, in)
	if err != nil {
		return err
	}
	if !ctx.WantsJSON() {
		return ctx.Redirect(m.URLs().Investor(record.ID))
	}
	return ctx.JSON(stdhttp.StatusCreated, resourceFromPointer(record))
}

// update changes the names and the e-mail of one investor.
func (m *Module) update(ctx *fhttp.Context) error {
	in := UpdateRequest{
		Name:                ctx.Input("name"),
		LegalName:           ctx.Input("legal_name"),
		LegalRepresentative: ctx.Input("legal_representative"),
		Email:               ctx.Input("email"),
	}
	who, _ := ctx.User()
	record, err := m.svc.Update(ctx.Ctx(), who, ctx.Param("id"), in)
	if err != nil {
		return err
	}
	if !ctx.WantsJSON() {
		return ctx.Redirect(m.URLs().Investor(record.ID))
	}
	return ctx.JSON(stdhttp.StatusOK, resourceFromPointer(record))
}

// suspend leaves one investor out of the closings that follow.
func (m *Module) suspend(ctx *fhttp.Context) error {
	who, _ := ctx.User()
	record, err := m.svc.SetActive(ctx.Ctx(), who, ctx.Param("id"), false)
	if err != nil {
		return err
	}
	if !ctx.WantsJSON() {
		return ctx.Redirect(m.URLs().Investor(record.ID))
	}
	return ctx.JSON(stdhttp.StatusOK, resourceFromPointer(record))
}

// reactivate brings one suspended investor back.
func (m *Module) reactivate(ctx *fhttp.Context) error {
	who, _ := ctx.User()
	record, err := m.svc.SetActive(ctx.Ctx(), who, ctx.Param("id"), true)
	if err != nil {
		return err
	}
	if !ctx.WantsJSON() {
		return ctx.Redirect(m.URLs().Investor(record.ID))
	}
	return ctx.JSON(stdhttp.StatusOK, resourceFromPointer(record))
}

// contractForm reads a contract or an amendment out of a multipart form: the
// terms as fields, the signed copy as the part named "file". The body is read
// up to the limit the service enforces, plus room for the fields.
func contractForm(ctx *fhttp.Context) (ContractRequest, io.ReadCloser, error) {
	ctx.Request.Body = stdhttp.MaxBytesReader(ctx.Response, ctx.Request.Body, MaxContractBytes+(1<<20))
	if err := ctx.Request.ParseMultipartForm(MaxContractBytes); err != nil {
		return ContractRequest{}, nil, validation.Errors{"file": {message("multipart")}}
	}
	share, _ := strconv.ParseInt(ctx.Request.FormValue("share_bps"), 10, 64)
	// A form types the share as a percentage, "15" or "12,5": two decimals of
	// a percentage are basis points, the same arithmetic as reais in centavos.
	if raw := ctx.Request.FormValue("share_percent"); raw != "" {
		share, _ = parseReais(raw)
	}
	day, _ := strconv.Atoi(ctx.Request.FormValue("billing_day"))
	in := ContractRequest{
		Number:      ctx.Request.FormValue("number"),
		SignedOn:    ctx.Request.FormValue("signed_on"),
		StartsOn:    ctx.Request.FormValue("starts_on"),
		EndsOn:      ctx.Request.FormValue("ends_on"),
		ShareBps:    share,
		BillingDay:  day,
		AllProducts: ctx.Request.FormValue("all_products") == "1" || ctx.Request.FormValue("all_products") == "true",
		Products:    splitProducts(ctx.Request.MultipartForm.Value["products"]),
		ShareBase:   ShareBase(ctx.Request.FormValue("share_base")),
		ShowCosts:   ctx.Request.FormValue("show_costs") == "1" || ctx.Request.FormValue("show_costs") == "true",
	}
	// A form ticks "the whole application" by default; naming products is
	// what narrows it.
	if len(in.Products) > 0 {
		in.AllProducts = false
	}
	file, header, err := ctx.Request.FormFile("file")
	if err != nil {
		return in, nil, nil
	}
	in.FileName = header.Filename
	in.FileType = header.Header.Get("Content-Type")
	return in, file, nil
}

// splitProducts reads product identifiers sent as repeated fields, as a
// comma-separated line, or both.
func splitProducts(values []string) []string {
	var out []string
	for _, v := range values {
		for _, p := range strings.Split(v, ",") {
			if p = strings.TrimSpace(p); p != "" {
				out = append(out, p)
			}
		}
	}
	return out
}

// contracts answers every version of every contract of one investor.
func (m *Module) contracts(ctx *fhttp.Context) error {
	who, _ := ctx.User()
	items, err := m.svc.InvestorContracts(ctx.Ctx(), who, ctx.Param("id"))
	if err != nil {
		return err
	}
	return ctx.JSON(stdhttp.StatusOK, ContractList{items: items})
}

// myContracts answers the contracts of the investor who is asking.
func (m *Module) myContracts(ctx *fhttp.Context) error {
	who, _ := ctx.User()
	me, err := m.svc.Mine(ctx.Ctx(), who)
	if err != nil {
		return err
	}
	items, err := m.svc.InvestorContracts(ctx.Ctx(), who, me.ID)
	if err != nil {
		return err
	}
	if ctx.WantsJSON() {
		return ctx.JSON(stdhttp.StatusOK, ContractList{items: items})
	}
	sc, err := m.screen(ctx, who, "screen.contracts_title", false)
	if err != nil {
		return err
	}
	return ctx.View(ViewContracts, ContractsPageData{Screen: sc, Contracts: contractRows(m.URLs(), sc.Labels, items)})
}

// storeContract registers the original version of a contract.
func (m *Module) storeContract(ctx *fhttp.Context) error {
	in, file, err := contractForm(ctx)
	if err != nil {
		return err
	}
	if file != nil {
		defer file.Close()
	}
	who, _ := ctx.User()
	record, err := m.svc.CreateContract(ctx.Ctx(), who, ctx.Param("id"), in, file)
	if err != nil {
		return err
	}
	if !ctx.WantsJSON() {
		return ctx.Redirect(m.URLs().Investor(record.InvestorID))
	}
	return ctx.JSON(stdhttp.StatusCreated, NewContractResource(*record, cleanProducts(in.Products)))
}

// amendContract registers a new version of a contract.
func (m *Module) amendContract(ctx *fhttp.Context) error {
	in, file, err := contractForm(ctx)
	if err != nil {
		return err
	}
	if file != nil {
		defer file.Close()
	}
	who, _ := ctx.User()
	record, err := m.svc.AmendContract(ctx.Ctx(), who, ctx.Param("id"), in, file)
	if err != nil {
		return err
	}
	if !ctx.WantsJSON() {
		return ctx.Redirect(m.URLs().Investor(record.InvestorID))
	}
	return ctx.JSON(stdhttp.StatusCreated, NewContractResource(*record, cleanProducts(in.Products)))
}

// contractFile streams the signed copy of one contract version, as a download.
func (m *Module) contractFile(ctx *fhttp.Context) error {
	who, _ := ctx.User()
	record, file, err := m.svc.ContractFile(ctx.Ctx(), who, ctx.Param("id"))
	if err != nil {
		return err
	}
	defer file.Body.Close()
	header := ctx.Response.Header()
	header.Set("Content-Type", record.FileType)
	header.Set("Content-Disposition", mime.FormatMediaType("attachment", map[string]string{"filename": record.FileName}))
	header.Set("Cache-Control", "private, no-store")
	header.Set("X-Content-Type-Options", "nosniff")
	ctx.Response.WriteHeader(stdhttp.StatusOK)
	_, err = io.Copy(ctx.Response, file.Body)
	return err
}

// statement answers a contract's statement, filtered by ?from=&to=&kind=&product=.
func (m *Module) statement(ctx *fhttp.Context) error {
	from, errFrom := ParseDay(ctx.Query("from"))
	to, errTo := ParseDay(ctx.Query("to"))
	if errFrom != nil || errTo != nil {
		return validation.Errors{"period": {message("period_days", dayLayout)}}
	}
	who, _ := ctx.User()
	st, err := m.svc.StatementOf(ctx.Ctx(), who, ctx.Param("id"), StatementFilter{
		From: from, To: to, Kind: EntryKind(ctx.Query("kind")), ProductID: ctx.Query("product"),
	})
	if err != nil {
		return err
	}
	if ctx.WantsJSON() {
		return ctx.JSON(stdhttp.StatusOK, statementResource{st})
	}
	sc, err := m.screen(ctx, who, "screen.statement_title", false)
	if err != nil {
		return err
	}
	contract := contractRows(m.URLs(), sc.Labels, []ContractResource{NewContractResource(st.Contract, nil)})[0]
	rows := statementRows(sc.Labels, st)
	estimates := false
	for _, r := range rows {
		estimates = estimates || r.Estimate
	}
	return ctx.View(ViewStatement, StatementPageData{
		Screen: sc, Contract: contract, Rows: rows,
		Gross: brl(st.Gross), Fees: brl(st.Fees), Costs: brl(st.Costs), Net: brl(st.Net),
		From: string(from), To: string(to), Kind: ctx.Query("kind"), Product: ctx.Query("product"),
		URL: contract.StatementURL, HasEstimates: estimates, ShowCosts: st.ShowCosts,
	})
}

// projection answers a contract's open period.
func (m *Module) projection(ctx *fhttp.Context) error {
	who, _ := ctx.User()
	p, err := m.svc.ProjectionOf(ctx.Ctx(), who, ctx.Param("id"))
	if err != nil {
		return err
	}
	if ctx.WantsJSON() {
		return ctx.JSON(stdhttp.StatusOK, projectionResource{p})
	}
	sc, err := m.screen(ctx, who, "screen.projection_title", false)
	if err != nil {
		return err
	}
	costs := make([]ProjectedCostRow, 0, len(p.Costs))
	for _, c := range p.Costs {
		scope := sc.Labels.T("field.all_products")
		if !bool(c.Item.AllProducts) {
			scope = strings.Join(c.Products, ", ")
		}
		costs = append(costs, ProjectedCostRow{
			Name: c.Item.Name, Category: c.Item.Category, Scope: scope, Amount: brl(c.Amount),
			Recurrence: sc.Labels.T("recurrence." + string(c.Item.Recurrence)),
		})
	}
	return ctx.View(ViewProjection, ProjectionPageData{
		Screen:      sc,
		Contract:    contractRows(m.URLs(), sc.Labels, []ContractResource{NewContractResource(p.Contract, nil)})[0],
		PeriodStart: dayText(p.PeriodStart), PeriodEnd: dayText(p.PeriodEnd.AddDays(-1)),
		Costs: costs, Gross: brl(p.Gross), Fees: brl(p.Fees), ProjectedCosts: brl(p.ProjectedCosts),
		Ratio: ratioText(p.EstimatedCostRatioPPM), EstimatedNet: brl(p.EstimatedNet), EstimatedAmount: brl(p.EstimatedAmount),
		ShowCosts: p.ShowCosts,
	})
}

// adminCosts is the declared costs, with the form that declares one.
func (m *Module) adminCosts(ctx *fhttp.Context) error {
	who, _ := ctx.User()
	views, err := m.svc.AdminCosts(ctx.Ctx(), who)
	if err != nil {
		return err
	}
	if ctx.WantsJSON() {
		return ctx.JSON(stdhttp.StatusOK, costsResource(views))
	}
	sc, err := m.screen(ctx, who, "screen.admin_costs_title", true)
	if err != nil {
		return err
	}
	return ctx.View(ViewAdminCosts, AdminCostsPageData{
		Screen: sc, Rows: costRows(m.URLs(), sc.Labels, views, m.today()),
		StoreURL: m.URLs().AdminCosts(), Today: string(m.today()),
	})
}

// entries is the admin's books, a page at a time, searched, filtered and
// ordered on the server.
func (m *Module) entries(ctx *fhttp.Context) error {
	page, _ := strconv.Atoi(ctx.Query("page"))
	from, errFrom := ParseDay(ctx.Query("from"))
	to, errTo := ParseDay(ctx.Query("to"))
	if errFrom != nil || errTo != nil {
		return validation.Errors{"period": {message("period_days", dayLayout)}}
	}
	period := ctx.Query("period")
	if p := periodFrom(period, m.today()); !p.IsZero() {
		from = p
	}
	q := EntriesQuery{
		Search: ctx.Query("q"), Kind: EntryKind(ctx.Query("kind")), ProductID: ctx.Query("product"),
		Source: EntrySource(ctx.Query("source")), From: from, To: to,
		Sort: ctx.Query("sort"), Dir: ctx.Query("dir"), Page: page, PerPage: m.cfg.PageSize,
	}
	who, _ := ctx.User()
	rows, total, err := m.svc.EntriesPage(ctx.Ctx(), who, q)
	if err != nil {
		return err
	}
	if ctx.WantsJSON() {
		items := make([]map[string]any, 0, len(rows))
		for _, e := range rows {
			items = append(items, entryFields(*e))
		}
		return ctx.JSON(stdhttp.StatusOK, fieldsResource{"items": items, "total": total})
	}
	if page < 1 {
		page = 1
	}
	pages := (total + m.cfg.PageSize - 1) / m.cfg.PageSize
	sc, err := m.screen(ctx, who, "screen.admin_books_title", true)
	if err != nil {
		return err
	}
	u := m.URLs()
	return ctx.View(ViewAdminEntries, AdminEntriesPageData{
		Screen: sc, Rows: entryRows(m.URLs(), sc.Labels, rows),
		Query: q.Search, Kind: string(q.Kind), Sort: q.Sort, Dir: q.Dir,
		Product: q.ProductID, Source: string(q.Source), Period: period,
		SourceOptions: sc.sourceOptions(), PeriodOptions: sc.periodOptions(),
		CurrentPage: page, Pages: pages, Total: total,
		URL: u.Entries(), StoreURL: u.Entries(), CloseDueURL: u.CloseDue(),
		Today: string(m.today()),
	})
}

// costs answers the declared costs.
func (m *Module) costs(ctx *fhttp.Context) error {
	who, _ := ctx.User()
	views, err := m.svc.Costs(ctx.Ctx(), who)
	if err != nil {
		return err
	}
	return ctx.JSON(stdhttp.StatusOK, costsResource(views))
}

// myInvoices answers the invoices of the investor who is asking, with their
// withdrawals, a page at a time: ?status=, ?year= and ?page=.
func (m *Module) myInvoices(ctx *fhttp.Context) error {
	who, _ := ctx.User()
	me, err := m.svc.Mine(ctx.Ctx(), who)
	if err != nil {
		return err
	}
	if ctx.WantsJSON() && ctx.Query("page") == "" && ctx.Query("status") == "" && ctx.Query("year") == "" {
		list, err := m.svc.InvoiceViews(ctx.Ctx(), who, me.ID)
		if err != nil {
			return err
		}
		return ctx.JSON(stdhttp.StatusOK, invoiceViewsResource(list))
	}
	page, _ := strconv.Atoi(ctx.Query("page"))
	year, _ := strconv.Atoi(ctx.Query("year"))
	views, total, err := m.svc.InvoicePage(ctx.Ctx(), who, me.ID, InvoiceFilter{
		Status: InvoiceStatus(ctx.Query("status")), Year: year, Page: page, PerPage: m.cfg.PageSize,
	})
	if err != nil {
		return err
	}
	if ctx.WantsJSON() {
		return ctx.JSON(stdhttp.StatusOK, invoiceViewsResource(views))
	}
	accounts, err := m.svc.MyPayoutAccounts(ctx.Ctx(), who)
	if err != nil {
		return err
	}
	contracts, err := m.svc.InvestorContracts(ctx.Ctx(), who, me.ID)
	if err != nil {
		return err
	}
	sc, err := m.screen(ctx, who, "screen.invoices_title", false)
	if err != nil {
		return err
	}
	first := 0
	for _, c := range contracts {
		if y := c.Contract().StartsOn.Time().Year(); first == 0 || y < first {
			first = y
		}
	}
	if page < 1 {
		page = 1
	}
	return ctx.View(ViewInvoices, InvoicesPageData{
		Screen: sc, Rows: invoiceRows(m.URLs(), sc.Labels, views), Accounts: usableAccountOptions(accounts),
		Status: ctx.Query("status"), Year: ctx.Query("year"),
		StatusOptions: invoiceStatusOptions(sc.Labels), YearOptions: yearOptions(first, m.svc.now().In(m.cfg.Location).Year()),
		CurrentPage: page, Pages: pageCount(total, m.cfg.PageSize), Total: total, URL: m.URLs().MyInvoices(),
		ShowCosts: anyCostsShown(views),
	})
}

// withdrawInvoice asks for one invoice to be paid out, whole, to the account
// given.
func (m *Module) withdrawInvoice(ctx *fhttp.Context) error {
	who, _ := ctx.User()
	view, err := m.svc.WithdrawInvoice(ctx.Ctx(), who, ctx.Param("id"), ctx.Input("account_id"))
	if err != nil {
		return err
	}
	if !ctx.WantsJSON() {
		return ctx.Redirect(m.URLs().Me())
	}
	return ctx.JSON(stdhttp.StatusCreated, invoiceViewsResource([]InvoiceView{*view}))
}

// invoices answers one investor's invoices, for the admin.
func (m *Module) invoices(ctx *fhttp.Context) error {
	who, _ := ctx.User()
	list, err := m.svc.InvoiceViews(ctx.Ctx(), who, ctx.Param("id"))
	if err != nil {
		return err
	}
	return ctx.JSON(stdhttp.StatusOK, invoiceViewsResource(list))
}

// spreadsheet streams an .xlsx the report writes.
func spreadsheet(ctx *fhttp.Context, name string, write func(io.Writer) error) error {
	var body bytes.Buffer
	if err := write(&body); err != nil {
		return err
	}
	header := ctx.Response.Header()
	header.Set("Content-Type", "application/vnd.openxmlformats-officedocument.spreadsheetml.sheet")
	header.Set("Content-Disposition", mime.FormatMediaType("attachment", map[string]string{"filename": name}))
	header.Set("Cache-Control", "private, no-store")
	ctx.Response.WriteHeader(stdhttp.StatusOK)
	_, err := ctx.Response.Write(body.Bytes())
	return err
}

func yearMonth(ctx *fhttp.Context) (int, int) {
	year, _ := strconv.Atoi(ctx.Param("year"))
	month, _ := strconv.Atoi(ctx.Param("month"))
	return year, month
}

// myMonthlyReport streams the asking investor's report of a month.
func (m *Module) myMonthlyReport(ctx *fhttp.Context) error {
	who, _ := ctx.User()
	me, err := m.svc.Mine(ctx.Ctx(), who)
	if err != nil {
		return err
	}
	year, month := yearMonth(ctx)
	return spreadsheet(ctx, m.Labels(m.locale(ctx.Ctx())).reportFile(year, month), func(w io.Writer) error {
		return m.svc.MonthlyReport(ctx.Ctx(), who, me.ID, year, month, w)
	})
}

// myAnnualReport streams the asking investor's income report of a year.
func (m *Module) myAnnualReport(ctx *fhttp.Context) error {
	who, _ := ctx.User()
	me, err := m.svc.Mine(ctx.Ctx(), who)
	if err != nil {
		return err
	}
	year, _ := yearMonth(ctx)
	return spreadsheet(ctx, m.Labels(m.locale(ctx.Ctx())).reportFile(year, 0), func(w io.Writer) error {
		return m.svc.AnnualReport(ctx.Ctx(), who, me.ID, year, w)
	})
}

// monthlyReport streams one investor's report of a month, for the admin.
func (m *Module) monthlyReport(ctx *fhttp.Context) error {
	who, _ := ctx.User()
	year, month := yearMonth(ctx)
	return spreadsheet(ctx, m.Labels(m.locale(ctx.Ctx())).reportFile(year, month), func(w io.Writer) error {
		return m.svc.MonthlyReport(ctx.Ctx(), who, ctx.Param("id"), year, month, w)
	})
}

// annualReport streams one investor's income report of a year, for the admin.
func (m *Module) annualReport(ctx *fhttp.Context) error {
	who, _ := ctx.User()
	year, _ := yearMonth(ctx)
	return spreadsheet(ctx, m.Labels(m.locale(ctx.Ctx())).reportFile(year, 0), func(w io.Writer) error {
		return m.svc.AnnualReport(ctx.Ctx(), who, ctx.Param("id"), year, w)
	})
}

// centavos reads an amount in centavos from a field, or in reais from the
// field of the same name ending in _brl, which is what a form types.
func centavos(ctx *fhttp.Context, field string) int64 {
	if raw := ctx.Input(field + "_brl"); raw != "" {
		v, _ := parseReais(raw)
		return v
	}
	v, _ := strconv.ParseInt(strings.TrimSpace(ctx.Input(field)), 10, 64)
	return v
}

// storeEntry records an entry typed by the admin.
func (m *Module) storeEntry(ctx *fhttp.Context) error {
	at, err := m.occurredAt(ctx)
	if err != nil {
		return err
	}
	who, _ := ctx.User()
	e, err := m.svc.RecordManualEntry(ctx.Ctx(), who, EntryRequest{
		ExternalRef: ctx.Input("external_ref"), Kind: EntryKind(ctx.Input("kind")),
		ProductID: ctx.Input("product_id"), OccurredAt: at,
		Gross: centavos(ctx, "gross"), Fee: centavos(ctx, "fee"),
		FeeDetail: ctx.Input("fee_detail"), Description: ctx.Input("description"),
	})
	if err != nil {
		return err
	}
	if !ctx.WantsJSON() {
		return ctx.Redirect(m.URLs().Entries())
	}
	return ctx.JSON(stdhttp.StatusCreated, entryResource{*e})
}

// occurredAt is when a typed entry happened: the instant the API sends, or
// noon of the day a form sends, in the application's timezone.
func (m *Module) occurredAt(ctx *fhttp.Context) (time.Time, error) {
	if raw := ctx.Input("occurred_at"); raw != "" {
		at, err := time.Parse(time.RFC3339, raw)
		if err != nil {
			return time.Time{}, validation.Errors{"occurred_at": {message("date_time")}}
		}
		return at, nil
	}
	day, err := ParseDay(ctx.Input("occurred_on"))
	if err != nil || day.IsZero() {
		return time.Time{}, validation.Errors{"occurred_on": {message("day", dayLayout)}}
	}
	t := day.Time()
	return time.Date(t.Year(), t.Month(), t.Day(), 12, 0, 0, 0, m.cfg.Location), nil
}

// reverseEntry undoes an entry.
func (m *Module) reverseEntry(ctx *fhttp.Context) error {
	who, _ := ctx.User()
	e, err := m.svc.ReverseEntry(ctx.Ctx(), who, ctx.Param("id"), ctx.Input("reason"))
	if err != nil {
		return err
	}
	if !ctx.WantsJSON() {
		return ctx.Redirect(m.URLs().Entries())
	}
	return ctx.JSON(stdhttp.StatusCreated, entryResource{*e})
}

// storeCost declares a cost.
func (m *Module) storeCost(ctx *fhttp.Context) error {
	if err := ctx.Request.ParseForm(); err != nil {
		return validation.Errors{"form": {message("form_unreadable")}}
	}
	products := splitProducts(ctx.Request.PostForm["products"])
	who, _ := ctx.User()
	c, err := m.svc.CreateCost(ctx.Ctx(), who, CostRequest{
		Name: ctx.Input("name"), Category: ctx.Input("category"), Amount: centavos(ctx, "amount"),
		Recurrence: Recurrence(ctx.Input("recurrence")), StartsOn: ctx.Input("starts_on"),
		EndsOn: ctx.Input("ends_on"), AllProducts: len(products) == 0 && (ctx.Input("all_products") == "1" || ctx.Input("all_products") == "true"),
		Products: products,
	})
	if err != nil {
		return err
	}
	if !ctx.WantsJSON() {
		return ctx.Redirect(m.URLs().AdminCosts())
	}
	return ctx.JSON(stdhttp.StatusCreated, costsResource([]CostView{{Item: *c}}))
}

// endCost ends a cost on the day given.
func (m *Module) endCost(ctx *fhttp.Context) error {
	who, _ := ctx.User()
	c, err := m.svc.EndCost(ctx.Ctx(), who, ctx.Param("id"), ctx.Input("ends_on"))
	if err != nil {
		return err
	}
	if !ctx.WantsJSON() {
		return ctx.Redirect(m.URLs().AdminCosts())
	}
	return ctx.JSON(stdhttp.StatusOK, costsResource([]CostView{{Item: *c}}))
}

// closeContract closes one contract's period up to ?as_of (today when absent).
func (m *Module) closeContract(ctx *fhttp.Context) error {
	asOf, err := m.asOf(ctx)
	if err != nil {
		return err
	}
	who, _ := ctx.User()
	inv, err := m.svc.Close(ctx.Ctx(), who, ctx.Param("id"), asOf)
	if err != nil {
		return err
	}
	if !ctx.WantsJSON() {
		return ctx.Redirect(m.URLs().Investor(inv.InvestorID))
	}
	return ctx.JSON(stdhttp.StatusCreated, invoicesResource([]*Invoice{inv}))
}

// closeDue closes every contract due on the day.
func (m *Module) closeDue(ctx *fhttp.Context) error {
	asOf, err := m.asOf(ctx)
	if err != nil {
		return err
	}
	who, _ := ctx.User()
	closed, failed, err := m.svc.CloseDue(ctx.Ctx(), who, asOf)
	if err != nil {
		return err
	}
	if !ctx.WantsJSON() {
		return ctx.Redirect(m.URLs().Entries())
	}
	return ctx.JSON(stdhttp.StatusOK, closingsResource{closed: closed, failed: failed})
}

// storePayoutAccount declares an account the asking investor is paid into: a
// PIX key, or a bank account when the form says kind=bank. A form without a
// kind is a PIX key, which is what earlier releases took.
func (m *Module) storePayoutAccount(ctx *fhttp.Context) error {
	who, _ := ctx.User()
	if ctx.Input("method") != "" {
		return m.storeAccount(ctx)
	}
	var (
		account *wallet.PayoutAccount
		err     error
	)
	if ctx.Input("kind") == PayoutBank {
		account, err = m.svc.AddBankAccount(ctx.Ctx(), who, BankAccountRequest{
			Bank: ctx.Input("bank"), Branch: ctx.Input("branch"),
			Number: ctx.Input("account_number"), Type: ctx.Input("account_type"),
		})
	} else {
		account, err = m.svc.AddPixAccount(ctx.Ctx(), who, ctx.Input("pix_key_type"), ctx.Input("pix_key"))
	}
	if err != nil {
		return err
	}
	if !ctx.WantsJSON() {
		return ctx.Redirect(m.URLs().Me())
	}
	return ctx.JSON(stdhttp.StatusCreated, fieldsResource{"id": account.ID, "kind": account.Kind, "label": account.Label})
}

// invoiceReceipt streams the receipt of an invoice's paid withdrawal.
func (m *Module) invoiceReceipt(ctx *fhttp.Context) error {
	who, _ := ctx.User()
	req, file, err := m.svc.InvoiceReceipt(ctx.Ctx(), who, ctx.Param("id"))
	if err != nil {
		return err
	}
	defer file.Body.Close()
	header := ctx.Response.Header()
	header.Set("Content-Type", req.ReceiptType)
	header.Set("Content-Disposition", mime.FormatMediaType("attachment", map[string]string{"filename": req.ReceiptName}))
	header.Set("Cache-Control", "private, no-store")
	header.Set("X-Content-Type-Options", "nosniff")
	ctx.Response.WriteHeader(stdhttp.StatusOK)
	_, err = io.Copy(ctx.Response, file.Body)
	return err
}

// withdrawals is the operator's queue of investors' withdrawals, a page at a
// time: ?status= (repeated; requested and processing when absent), ?method=,
// ?investor=, ?period= (7d, 30d, 90d, year) or ?from=&to=, ?q= and ?page=.
func (m *Module) withdrawals(ctx *fhttp.Context) error {
	from, errFrom := ParseDay(ctx.Query("from"))
	to, errTo := ParseDay(ctx.Query("to"))
	if errFrom != nil || errTo != nil {
		return validation.Errors{"period": {message("period_days", dayLayout)}}
	}
	period := ctx.Query("period")
	if p := periodFrom(period, m.today()); !p.IsZero() {
		from = p
	}
	var statuses []wallet.WithdrawalStatus
	var chosen []string
	for _, st := range ctx.Request.URL.Query()["status"] {
		if st = strings.TrimSpace(st); st != "" {
			statuses = append(statuses, wallet.WithdrawalStatus(st))
			chosen = append(chosen, st)
		}
	}
	page, _ := strconv.Atoi(ctx.Query("page"))
	q := WithdrawalQuery{
		Statuses: statuses, MethodID: ctx.Query("method"), InvestorID: ctx.Query("investor"),
		From: from, To: to, Search: ctx.Query("q"), Page: page, PerPage: m.cfg.PageSize,
	}
	who, _ := ctx.User()
	records, total, err := m.svc.WithdrawalQueue(ctx.Ctx(), who, q)
	if err != nil {
		return err
	}
	if ctx.WantsJSON() {
		items := make([]map[string]any, 0, len(records))
		for _, r := range records {
			items = append(items, withdrawalFields(r))
		}
		return ctx.JSON(stdhttp.StatusOK, fieldsResource{"items": items, "total": total})
	}
	methods, err := m.svc.PayoutMethods(ctx.Ctx(), who)
	if err != nil {
		return err
	}
	investors, err := m.svc.List(ctx.Ctx(), who, data.Query{Limit: maxLimit})
	if err != nil {
		return err
	}
	sc, err := m.screen(ctx, who, "screen.admin_withdrawals_title", true)
	if err != nil {
		return err
	}
	byID := map[string]*PayoutMethod{}
	methodOptions := make([]components.SelectOption, 0, len(methods))
	for _, v := range methods {
		byID[v.Method.ID] = v.Method
		methodOptions = append(methodOptions, components.SelectOption{Value: v.Method.ID, Label: v.Method.Name})
	}
	investorOptions := make([]components.SelectOption, 0, len(investors))
	for _, i := range investors {
		investorOptions = append(investorOptions, components.SelectOption{Value: i.ID, Label: i.DisplayName()})
	}
	if page < 1 {
		page = 1
	}
	status := ""
	if len(chosen) > 0 {
		status = chosen[0]
	}
	return ctx.View(ViewAdminWithdrawal, AdminWithdrawalsPageData{
		Screen: sc, Rows: queueRows(m.URLs(), sc.Labels, records, byID, m.cfg.Location),
		Status: status, Statuses: chosen, URL: m.URLs().Withdrawals(),
		Method: q.MethodID, Investor: q.InvestorID, Period: period, Query: q.Search,
		MethodOptions: methodOptions, InvestorOptions: investorOptions, PeriodOptions: sc.periodOptions(),
		CurrentPage: page, Pages: pageCount(total, m.cfg.PageSize), Total: total,
	})
}

// periodFrom is the first day of a preset period ending today: the last 7,
// 30 or 90 days, or the year so far. Anything else is no day.
func periodFrom(preset string, today Day) Day {
	switch preset {
	case "7d":
		return today.AddDays(-6)
	case "30d":
		return today.AddDays(-29)
	case "90d":
		return today.AddDays(-89)
	case "year":
		return Day(string(today)[:4] + "-01-01")
	}
	return ""
}

// withdrawalFields are the fields of one withdrawal a response carries.
func withdrawalFields(r *WithdrawalRecord) map[string]any {
	return map[string]any{
		"id": r.RequestID, "invoice_id": r.InvoiceID, "investor_id": r.InvestorID, "method_id": r.MethodID,
		"amount": r.Amount, "status": string(r.Status), "proof_id": r.ProofID,
		"requested_at": r.RequestedAt.UTC().Format(time.RFC3339),
	}
}

// withdrawal is the operator's page of one withdrawal: the account as the
// version it was declared with draws it, the holder to check, the states.
func (m *Module) withdrawal(ctx *fhttp.Context) error {
	who, _ := ctx.User()
	d, err := m.svc.Withdrawal(ctx.Ctx(), who, ctx.Param("id"))
	if err != nil {
		return err
	}
	if ctx.WantsJSON() {
		out := withdrawalFields(d.Record)
		out["holder_name"], out["holder_document"] = d.HolderName, d.HolderDocument
		return ctx.JSON(stdhttp.StatusOK, fieldsResource(out))
	}
	sc, err := m.screen(ctx, who, "screen.admin_withdrawal_title", true)
	if err != nil {
		return err
	}
	methods := map[string]*PayoutMethod{}
	method := ""
	if d.Method != nil {
		methods[d.Method.ID], method = d.Method, d.Method.Name
	}
	rows := queueRows(m.URLs(), sc.Labels, []*WithdrawalRecord{d.Record}, methods, m.cfg.Location)
	data := AdminWithdrawalPageData{
		Screen: sc, Row: rows[0], Details: d.Details,
		HolderName: d.HolderName, HolderDocument: formatDocument(d.HolderDocument),
		InvestorName: d.Investor.DisplayName(), InvestorDocument: formattedDocument(*d.Investor),
		HolderMatches: d.HolderDocument == d.Investor.Document,
		Period:        periodText(d.Invoice.PeriodStart, d.Invoice.PeriodEnd), Method: method,
		Asset: d.Record.Asset, AssetAmount: d.Record.AssetAmount, Quote: d.Record.Quote, Proof: d.Record.ProofID,
		BackURL: m.URLs().Withdrawals(), ProofKey: "any",
	}
	if d.Version != nil {
		data.Schema, data.HolderMustMatch, data.ProofKey = d.Version.Schema, d.Version.Schema.HolderMustMatch, d.Version.Schema.Proof
		data.Crypto = d.Version.Schema.Proof == "crypto_tx"
	}
	for _, step := range d.History {
		data.History = append(data.History, WithdrawalHistoryRow{
			Status: sc.Labels.T("withdrawal." + string(step.Status)), StatusKey: string(step.Status),
			By: step.By, At: step.At.In(m.cfg.Location).Format("02/01/2006 15:04"),
		})
	}
	return ctx.View(ViewAdminWithdrawalOne, data)
}

// startWithdrawal takes an investor's withdrawal to be paid.
func (m *Module) startWithdrawal(ctx *fhttp.Context) error {
	who, _ := ctx.User()
	req, err := m.svc.StartPaying(ctx.Ctx(), who, ctx.Param("id"))
	if err != nil {
		return err
	}
	if !ctx.WantsJSON() {
		return ctx.Redirect(m.URLs().Withdrawal(req.ID))
	}
	return ctx.JSON(stdhttp.StatusOK, fieldsResource{"id": req.ID, "status": string(req.Status)})
}

// payWithdrawal records that an investor's withdrawal was paid, with the
// end-to-end identifier of the PIX and the receipt as the part named
// "receipt" of a multipart form.
func (m *Module) payWithdrawal(ctx *fhttp.Context) error {
	ctx.Request.Body = stdhttp.MaxBytesReader(ctx.Response, ctx.Request.Body, MaxContractBytes+(1<<20))
	if err := ctx.Request.ParseMultipartForm(MaxContractBytes); err != nil {
		return validation.Errors{"receipt": {message("multipart")}}
	}
	in := WithdrawalPayment{
		RequestID: ctx.Param("id"), ProofID: strings.TrimSpace(ctx.Request.FormValue("end_to_end_id")),
		Asset: ctx.Request.FormValue("asset"), AssetAmount: ctx.Request.FormValue("asset_amount"), Quote: ctx.Request.FormValue("quote"),
	}
	file, header, err := ctx.Request.FormFile("receipt")
	if err != nil {
		return validation.Errors{"receipt": {message("required")}}
	}
	defer file.Close()
	in.ReceiptName = header.Filename
	in.ReceiptType = header.Header.Get("Content-Type")
	who, _ := ctx.User()
	req, err := m.svc.PayWithdrawal(ctx.Ctx(), who, in, file)
	if err != nil {
		return err
	}
	if !ctx.WantsJSON() {
		ctx.With("status", m.Labels(m.locale(ctx.Ctx())).T("flash.withdrawal_paid"))
		return ctx.Redirect(m.URLs().Withdrawal(req.ID))
	}
	return ctx.JSON(stdhttp.StatusOK, fieldsResource{"id": req.ID, "status": string(req.Status)})
}

// rejectWithdrawal refuses an investor's withdrawal with a reason.
func (m *Module) rejectWithdrawal(ctx *fhttp.Context) error {
	who, _ := ctx.User()
	req, err := m.svc.RejectInvestorWithdrawal(ctx.Ctx(), who, ctx.Param("id"), ctx.Input("reason"))
	if err != nil {
		return err
	}
	if !ctx.WantsJSON() {
		return ctx.Redirect(m.URLs().Withdrawals())
	}
	return ctx.JSON(stdhttp.StatusOK, fieldsResource{"id": req.ID, "status": string(req.Status)})
}

// asOf is the day a closing runs as of: the input's, or today in the
// application's timezone.
func (m *Module) asOf(ctx *fhttp.Context) (Day, error) {
	if raw := ctx.Input("as_of"); raw != "" {
		d, err := ParseDay(raw)
		if err != nil {
			return "", validation.Errors{"as_of": {message("day", dayLayout)}}
		}
		return d, nil
	}
	return DayOf(m.svc.now(), m.cfg.Location), nil
}

// Migrations declares the schema this module owns.
//
// They are returned in the order their names sort in, which is the order they
// apply in: the name carries the order, and nothing else decides it.
func (m *Module) Migrations() []foundation.Migration {
	return []foundation.Migration{
		createInvestors{}, createContracts{}, createContractProducts{},
		createEntries{}, createCostItems{}, createCostItemProducts{},
		createInvoices{}, createInvoiceEntries{},
		addContractShareBase{}, addEntryPublicRef{},
		createPayoutMethods{}, seedPayoutMethods{locale: m.Labels(m.cfg.Locale).Locale, translator: m.cfg.Translator},
		createWithdrawalRecords{}, addEntryListingIndexes{}, createIntegrations{},
	}
}

// The names of the migrations declared beside the schema they change, in
// schema.go. Each one is fixed once the package is published: the name carries
// the order, and an applied name that changed meaning is a change missing
// everywhere it already ran.
const (
	migrationContractShareBase = "20261024_0009_add_investor_contract_share_base"
	migrationEntryPublicRef    = "20261024_0010_add_investor_entry_public_ref"
	migrationPayoutMethods     = "20261024_0011_create_investor_payout_methods"
	migrationSeedPayoutMethods = "20261024_0012_seed_investor_payout_methods"
	migrationWithdrawalRecords = "20261024_0013_create_investor_withdrawals"
	migrationEntryIndexes      = "20261024_0014_add_investor_entry_listing_indexes"
	migrationIntegrations      = "20261024_0015_create_investor_integrations"
)

// The migration is reversible, and the assertion is here rather than discovered
// at rollback: the migrator tests for Down with a type assertion, so a Down
// with the wrong signature would leave a rollback that silently does nothing.
var _ migrations.ReversibleMigration = createInvestors{}

// createInvestors is the table this module owns, and the index its listing
// reads by.
type createInvestors struct{ migrations.BaseMigration }

// GetName is the migration's identity, and it carries the order. It is fixed
// once the package is published: changing what an applied name means leaves the
// change missing everywhere it already ran, and nothing says so.
func (createInvestors) GetName() string { return "20261012_0001_create_investors" }

// Up creates the table and the index the keyset pagination scans.
//
// The Blueprint spells each column for the engine the migration is running on,
// which is what lets one application develop on a file and deploy on Postgres
// without a second schema. That used to be written out as SQL here, with a
// comment explaining that an identifier column is VARCHAR rather than TEXT
// because it takes part in a key and MySQL refuses TEXT in one without a prefix
// length -- which is the grammar's job, done by hand in every migration that
// remembered to.
//
// The timestamp has no database default: the value comes from Go.
func (createInvestors) Up(ctx context.Context, conn migrations.Connection) error {
	return conn.Schema().Create(ctx, investorsTable, func(table *schema.Blueprint) {
		table.String("id", maxIdentifierLen).Primary()
		table.String("tenant_id", maxIdentifierLen)
		table.String("user_id", maxIdentifierLen)
		table.String("person_kind", maxShortLen)
		table.String("document", maxDocumentLen)
		table.String("name", maxNameLen)
		table.String("legal_name", maxNameLen).Default("")
		table.String("legal_representative", maxNameLen).Default("")
		table.String("email", maxEmailLen)
		table.String("status", maxShortLen)
		table.Timestamp("created_at")
		table.Timestamp("updated_at")

		// One investor per document and one per login user, per tenant. Unique
		// indexes and not checks in Go, because a check in Go is a check two
		// concurrent requests both pass.
		table.Unique([]string{"tenant_id", "document"}, "investors_tenant_document_uq")
		table.Unique([]string{"tenant_id", "user_id"}, "investors_tenant_user_uq")

		// The index matches the ORDER BY of the listing, tenant first. Without
		// it every page is a scan of every customer's rows.
		table.Index([]string{"tenant_id", "created_at", "id"}, "investors_tenant_created_idx")
	})
}

// Down drops the table, which takes its indexes with it.
func (createInvestors) Down(ctx context.Context, conn migrations.Connection) error {
	return conn.Schema().DropIfExists(ctx, investorsTable)
}

var (
	_ migrations.ReversibleMigration = createContracts{}
	_ migrations.ReversibleMigration = createContractProducts{}
)

// createContracts is the table of contract versions.
type createContracts struct{ migrations.BaseMigration }

// GetName is the migration's identity, and it carries the order.
func (createContracts) GetName() string { return "20261012_0002_create_investor_contracts" }

// Up creates the table. A day is text in YYYY-MM-DD, so no engine moves it to
// another day by reading it in its own timezone.
func (createContracts) Up(ctx context.Context, conn migrations.Connection) error {
	return conn.Schema().Create(ctx, contractsTable, func(table *schema.Blueprint) {
		table.String("id", maxIdentifierLen).Primary()
		table.String("tenant_id", maxIdentifierLen)
		table.String("investor_id", maxIdentifierLen)
		table.String("number", maxShortLen)
		table.UnsignedSmallInteger("version").Default(1)
		table.String("root_id", maxIdentifierLen)
		table.String("signed_on", len(DayLayout))
		table.String("starts_on", len(DayLayout))
		table.String("ends_on", len(DayLayout)).Default("")
		table.BigInteger("share_bps")
		table.UnsignedSmallInteger("billing_day")
		table.UnsignedSmallInteger("all_products").Default(0)
		table.String("status", maxShortLen)
		table.String("file_key", maxTextLen)
		table.String("file_name", maxNameLen)
		table.String("file_type", maxShortLen)
		table.BigInteger("file_size")
		table.String("file_sha256", maxIdentifierLen)
		table.String("created_by", maxIdentifierLen)
		table.Timestamp("created_at")
		table.Timestamp("updated_at")

		// One row per version of a contract. Two concurrent amendments of the
		// same version both read version N and both write N+1; the index is what
		// refuses the second.
		table.Unique([]string{"tenant_id", "root_id", "version"}, "investor_contracts_version_uq")
		table.Index([]string{"tenant_id", "investor_id", "created_at"}, "investor_contracts_investor_idx")
		table.Index([]string{"tenant_id", "status"}, "investor_contracts_status_idx")
	})
}

// Down drops the table.
func (createContracts) Down(ctx context.Context, conn migrations.Connection) error {
	return conn.Schema().DropIfExists(ctx, contractsTable)
}

// createContractProducts is the table of products a contract counts revenue of.
type createContractProducts struct{ migrations.BaseMigration }

// GetName is the migration's identity, and it carries the order.
func (createContractProducts) GetName() string {
	return "20261012_0003_create_investor_contract_products"
}

// Up creates the table, with a product named once per contract version.
func (createContractProducts) Up(ctx context.Context, conn migrations.Connection) error {
	return conn.Schema().Create(ctx, contractProductsTable, func(table *schema.Blueprint) {
		table.String("id", maxIdentifierLen).Primary()
		table.String("tenant_id", maxIdentifierLen)
		table.String("contract_id", maxIdentifierLen)
		table.String("product_id", maxIdentifierLen)
		table.Timestamp("created_at")
		table.Timestamp("updated_at")

		table.Unique([]string{"tenant_id", "contract_id", "product_id"}, "investor_contract_products_uq")
	})
}

// Down drops the table.
func (createContractProducts) Down(ctx context.Context, conn migrations.Connection) error {
	return conn.Schema().DropIfExists(ctx, contractProductsTable)
}

var (
	_ migrations.ReversibleMigration = createEntries{}
	_ migrations.ReversibleMigration = createCostItems{}
	_ migrations.ReversibleMigration = createCostItemProducts{}
	_ migrations.ReversibleMigration = createInvoices{}
	_ migrations.ReversibleMigration = createInvoiceEntries{}
)

// createEntries is the table of the application's money movements.
type createEntries struct{ migrations.BaseMigration }

// GetName is the migration's identity, and it carries the order.
func (createEntries) GetName() string { return "20261012_0004_create_investor_entries" }

// Up creates the table. Money is BIGINT centavos, never a decimal or a float.
func (createEntries) Up(ctx context.Context, conn migrations.Connection) error {
	return conn.Schema().Create(ctx, entriesTable, func(table *schema.Blueprint) {
		table.String("id", maxIdentifierLen).Primary()
		table.String("tenant_id", maxIdentifierLen)
		table.String("product_id", maxIdentifierLen)
		table.String("kind", maxShortLen)
		table.Timestamp("occurred_at")
		table.String("occurred_on", len(DayLayout))
		table.BigInteger("gross")
		table.BigInteger("fee")
		table.BigInteger("net")
		table.String("fee_detail", maxShortLen).Default("")
		table.String("description", maxTextLen).Default("")
		table.String("source", maxShortLen)
		table.String("external_ref", maxNameLen)
		table.String("reverses_id", maxIdentifierLen).Default("")
		table.String("created_by", maxIdentifierLen)
		table.Timestamp("created_at")
		table.Timestamp("updated_at")

		// The idempotency of RecordEntry: one entry per event per tenant.
		table.Unique([]string{"tenant_id", "external_ref"}, "investor_entries_ref_uq")
		table.Index([]string{"tenant_id", "occurred_on", "product_id"}, "investor_entries_day_idx")
	})
}

// Down drops the table.
func (createEntries) Down(ctx context.Context, conn migrations.Connection) error {
	return conn.Schema().DropIfExists(ctx, entriesTable)
}

// createCostItems is the table of declared costs.
type createCostItems struct{ migrations.BaseMigration }

// GetName is the migration's identity, and it carries the order.
func (createCostItems) GetName() string { return "20261012_0005_create_investor_cost_items" }

// Up creates the table.
func (createCostItems) Up(ctx context.Context, conn migrations.Connection) error {
	return conn.Schema().Create(ctx, costItemsTable, func(table *schema.Blueprint) {
		table.String("id", maxIdentifierLen).Primary()
		table.String("tenant_id", maxIdentifierLen)
		table.String("name", maxNameLen)
		table.String("category", maxShortLen)
		table.BigInteger("amount")
		table.String("recurrence", maxShortLen)
		table.String("starts_on", len(DayLayout))
		table.String("ends_on", len(DayLayout)).Default("")
		table.UnsignedSmallInteger("all_products").Default(0)
		table.String("created_by", maxIdentifierLen)
		table.Timestamp("created_at")
		table.Timestamp("updated_at")

		table.Index([]string{"tenant_id", "starts_on"}, "investor_cost_items_start_idx")
	})
}

// Down drops the table.
func (createCostItems) Down(ctx context.Context, conn migrations.Connection) error {
	return conn.Schema().DropIfExists(ctx, costItemsTable)
}

// createCostItemProducts is the table of products a scoped cost is borne by.
type createCostItemProducts struct{ migrations.BaseMigration }

// GetName is the migration's identity, and it carries the order.
func (createCostItemProducts) GetName() string {
	return "20261012_0006_create_investor_cost_item_products"
}

// Up creates the table.
func (createCostItemProducts) Up(ctx context.Context, conn migrations.Connection) error {
	return conn.Schema().Create(ctx, costItemProductsTable, func(table *schema.Blueprint) {
		table.String("id", maxIdentifierLen).Primary()
		table.String("tenant_id", maxIdentifierLen)
		table.String("cost_item_id", maxIdentifierLen)
		table.String("product_id", maxIdentifierLen)
		table.Timestamp("created_at")
		table.Timestamp("updated_at")

		table.Unique([]string{"tenant_id", "cost_item_id", "product_id"}, "investor_cost_item_products_uq")
	})
}

// Down drops the table.
func (createCostItemProducts) Down(ctx context.Context, conn migrations.Connection) error {
	return conn.Schema().DropIfExists(ctx, costItemProductsTable)
}

// createInvoices is the table of closings.
type createInvoices struct{ migrations.BaseMigration }

// GetName is the migration's identity, and it carries the order.
func (createInvoices) GetName() string { return "20261012_0007_create_investor_invoices" }

// Up creates the table.
func (createInvoices) Up(ctx context.Context, conn migrations.Connection) error {
	return conn.Schema().Create(ctx, invoicesTable, func(table *schema.Blueprint) {
		table.String("id", maxIdentifierLen).Primary()
		table.String("tenant_id", maxIdentifierLen)
		table.String("investor_id", maxIdentifierLen)
		table.String("contract_id", maxIdentifierLen)
		table.String("root_id", maxIdentifierLen)
		table.String("period_start", len(DayLayout))
		table.String("period_end", len(DayLayout))
		table.BigInteger("gross")
		table.BigInteger("fees")
		table.BigInteger("costs")
		table.BigInteger("net")
		table.BigInteger("cost_ratio_ppm")
		table.BigInteger("share_bps")
		table.BigInteger("amount")
		table.String("status", maxShortLen)
		table.String("wallet_operation_id", maxIdentifierLen).Default("")
		table.String("withdrawal_request_id", maxIdentifierLen).Default("")
		table.UnsignedSmallInteger("withdrawal_attempts").Default(0)
		table.String("closed_by", maxIdentifierLen)
		table.Timestamp("closed_at")
		table.Timestamp("created_at")
		table.Timestamp("updated_at")

		// One invoice per contract and period: closing twice, or two admins
		// closing at once, makes one.
		table.Unique([]string{"tenant_id", "root_id", "period_end"}, "investor_invoices_period_uq")
		table.Index([]string{"tenant_id", "investor_id", "period_end"}, "investor_invoices_investor_idx")
	})
}

// Down drops the table.
func (createInvoices) Down(ctx context.Context, conn migrations.Connection) error {
	return conn.Schema().DropIfExists(ctx, invoicesTable)
}

// createInvoiceEntries is the table of which entries each invoice counted.
type createInvoiceEntries struct{ migrations.BaseMigration }

// GetName is the migration's identity, and it carries the order.
func (createInvoiceEntries) GetName() string { return "20261012_0008_create_investor_invoice_entries" }

// Up creates the table. An entry is counted once per contract, ever: the
// unique index is what keeps a late entry from being counted twice.
func (createInvoiceEntries) Up(ctx context.Context, conn migrations.Connection) error {
	return conn.Schema().Create(ctx, invoiceEntriesTable, func(table *schema.Blueprint) {
		table.String("id", maxIdentifierLen).Primary()
		table.String("tenant_id", maxIdentifierLen)
		table.String("invoice_id", maxIdentifierLen)
		table.String("root_id", maxIdentifierLen)
		table.String("entry_id", maxIdentifierLen)
		table.Timestamp("created_at")
		table.Timestamp("updated_at")

		table.Unique([]string{"tenant_id", "root_id", "entry_id"}, "investor_invoice_entries_uq")
		table.Index([]string{"tenant_id", "invoice_id"}, "investor_invoice_entries_invoice_idx")
	})
}

// Down drops the table.
func (createInvoiceEntries) Down(ctx context.Context, conn migrations.Connection) error {
	return conn.Schema().DropIfExists(ctx, invoiceEntriesTable)
}

// The handlers of the payout accounts, the movements, the documents and the
// payout methods. Thin like the others: read the input and who is asking,
// ask the service, answer.

// detailsOf reads an account's values from the request: the inputs named
// DetailPrefix plus a key of a form, or the "details" object of a JSON body.
func detailsOf(ctx *fhttp.Context) (map[string]string, error) {
	out := map[string]string{}
	if strings.HasPrefix(ctx.Request.Header.Get("Content-Type"), "application/json") {
		var body struct {
			Details map[string]string `json:"details"`
		}
		if err := ctx.Bind(&body); err != nil {
			return nil, validation.Errors{"form": {message("form_unreadable")}}
		}
		for k, v := range body.Details {
			out[k] = v
		}
		return out, nil
	}
	if err := ctx.Request.ParseForm(); err != nil {
		return nil, validation.Errors{"form": {message("form_unreadable")}}
	}
	for name, values := range ctx.Request.PostForm {
		if key, ok := strings.CutPrefix(name, DetailPrefix); ok && len(values) > 0 {
			out[key] = values[len(values)-1]
		}
	}
	return out, nil
}

// accountFields are the fields of an account a response carries: its masked
// label, never the values themselves.
func accountFields(v PayoutAccountView) map[string]any {
	out := map[string]any{
		"id": v.Account.ID, "kind": v.Account.Kind, "label": v.MaskedLabel, "default": v.Default,
		"usable": v.Usable, "open_withdrawal": v.Open, "disabled": bool(v.Account.Disabled),
	}
	if v.Version != nil {
		out["method_version"] = v.Version.Version
	}
	return out
}

// myAccounts is the investor's payout accounts, as cards.
func (m *Module) myAccounts(ctx *fhttp.Context) error {
	who, _ := ctx.User()
	views, err := m.svc.MyPayoutAccounts(ctx.Ctx(), who)
	if err != nil {
		return err
	}
	if ctx.WantsJSON() {
		items := make([]map[string]any, 0, len(views))
		for _, v := range views {
			items = append(items, accountFields(v))
		}
		return ctx.JSON(stdhttp.StatusOK, fieldsResource{"items": items})
	}
	methods, err := m.svc.PayoutMethods(ctx.Ctx(), who)
	if err != nil {
		return err
	}
	me, err := m.svc.Mine(ctx.Ctx(), who)
	if err != nil {
		return err
	}
	sc, err := m.screen(ctx, who, "screen.accounts_title", false)
	if err != nil {
		return err
	}
	return ctx.View(ViewAccounts, AccountsPageData{
		Screen: sc, Accounts: accountCards(m.URLs(), sc.Labels, views), Methods: offeredMethods(m.URLs(), methods),
		Holder: holderName(me), HolderDocument: formattedDocument(*me),
	})
}

// accountForm draws the form of an account with one method: declaring one,
// or replacing the account named.
func (m *Module) accountForm(ctx *fhttp.Context, who security.Subject, methods []PayoutMethodView, me *Investor, slug string, replacing *AccountCard) error {
	offered := offeredMethods(m.URLs(), methods)
	var chosen *PayoutMethodView
	for i := range methods {
		if methods[i].Method.Slug == slug && methods[i].Method.IsOffered() && methods[i].Current != nil {
			chosen = &methods[i]
		}
	}
	if chosen == nil && replacing == nil && len(offered) > 0 && slug == "" {
		for i := range methods {
			if methods[i].Method.Slug == offered[0].Slug {
				chosen = &methods[i]
			}
		}
	}
	if chosen == nil {
		return ErrNotFound
	}
	title := "screen.account_new_title"
	action := m.URLs().Accounts()
	if replacing != nil {
		title, action = "screen.account_replace_title", replacing.ReplaceURL
	}
	sc, err := m.screen(ctx, who, title, false)
	if err != nil {
		return err
	}
	return ctx.View(ViewAccountForm, AccountFormPageData{
		Screen: sc, Method: methodOption(m.URLs(), *chosen), Methods: offered, Schema: chosen.Current.Schema,
		Action: action, Replacing: replacing, Holder: holderName(me), HolderDocument: formattedDocument(*me),
		BackURL: m.URLs().Accounts(),
	})
}

// newAccount is the form that declares an account with ?method=.
func (m *Module) newAccount(ctx *fhttp.Context) error {
	who, _ := ctx.User()
	methods, err := m.svc.PayoutMethods(ctx.Ctx(), who)
	if err != nil {
		return err
	}
	me, err := m.svc.Mine(ctx.Ctx(), who)
	if err != nil {
		return err
	}
	return m.accountForm(ctx, who, methods, me, ctx.Query("method"), nil)
}

// storeAccount declares an account with the method named in "method".
func (m *Module) storeAccount(ctx *fhttp.Context) error {
	details, err := detailsOf(ctx)
	if err != nil {
		return err
	}
	who, _ := ctx.User()
	view, err := m.svc.DeclarePayoutAccount(ctx.Ctx(), who, ctx.Input("method"), details)
	if err != nil {
		return err
	}
	if !ctx.WantsJSON() {
		ctx.With("status", m.Labels(m.locale(ctx.Ctx())).T("flash.account_added"))
		return ctx.Redirect(m.URLs().Accounts())
	}
	return ctx.JSON(stdhttp.StatusCreated, fieldsResource(accountFields(*view)))
}

// defaultAccount makes one of the investor's accounts the default.
func (m *Module) defaultAccount(ctx *fhttp.Context) error {
	who, _ := ctx.User()
	view, err := m.svc.SetDefaultPayoutAccount(ctx.Ctx(), who, ctx.Param("id"))
	if err != nil {
		return err
	}
	if !ctx.WantsJSON() {
		ctx.With("status", m.Labels(m.locale(ctx.Ctx())).T("flash.account_default"))
		return ctx.Redirect(m.URLs().Accounts())
	}
	return ctx.JSON(stdhttp.StatusOK, fieldsResource(accountFields(*view)))
}

// editAccount is the form that replaces one of the investor's accounts with
// a new one of the same method.
func (m *Module) editAccount(ctx *fhttp.Context) error {
	who, _ := ctx.User()
	views, err := m.svc.MyPayoutAccounts(ctx.Ctx(), who)
	if err != nil {
		return err
	}
	methods, err := m.svc.PayoutMethods(ctx.Ctx(), who)
	if err != nil {
		return err
	}
	me, err := m.svc.Mine(ctx.Ctx(), who)
	if err != nil {
		return err
	}
	cards := accountCards(m.URLs(), m.Labels(m.locale(ctx.Ctx())), views)
	for i, c := range cards {
		if c.ID == ctx.Param("id") && c.CanReplace {
			return m.accountForm(ctx, who, methods, me, views[i].Account.Kind, &cards[i])
		}
	}
	return ErrNotFound
}

// replaceAccount replaces one of the investor's accounts.
func (m *Module) replaceAccount(ctx *fhttp.Context) error {
	details, err := detailsOf(ctx)
	if err != nil {
		return err
	}
	who, _ := ctx.User()
	view, err := m.svc.ReplacePayoutAccount(ctx.Ctx(), who, ctx.Param("id"), details)
	if err != nil {
		return err
	}
	if !ctx.WantsJSON() {
		ctx.With("status", m.Labels(m.locale(ctx.Ctx())).T("flash.account_replaced"))
		return ctx.Redirect(m.URLs().Accounts())
	}
	return ctx.JSON(stdhttp.StatusCreated, fieldsResource(accountFields(*view)))
}

// destroyAccount removes one of the investor's accounts.
func (m *Module) destroyAccount(ctx *fhttp.Context) error {
	who, _ := ctx.User()
	if _, err := m.svc.RemovePayoutAccount(ctx.Ctx(), who, ctx.Param("id")); err != nil {
		return err
	}
	if !ctx.WantsJSON() {
		ctx.With("status", m.Labels(m.locale(ctx.Ctx())).T("flash.account_removed"))
		return ctx.Redirect(m.URLs().Accounts())
	}
	return ctx.Status(stdhttp.StatusNoContent)
}

// cancelWithdrawal takes back the request for one of the investor's
// invoices.
func (m *Module) cancelWithdrawal(ctx *fhttp.Context) error {
	who, _ := ctx.User()
	req, err := m.svc.CancelWithdrawal(ctx.Ctx(), who, ctx.Param("id"))
	if err != nil {
		return err
	}
	if !ctx.WantsJSON() {
		ctx.With("status", m.Labels(m.locale(ctx.Ctx())).T("flash.withdrawal_cancelled"))
		return ctx.Redirect(m.URLs().MyInvoices())
	}
	return ctx.JSON(stdhttp.StatusOK, fieldsResource{"id": req.ID, "status": string(req.Status)})
}

// movements is the entries of the investor's contracts, a page at a time:
// ?kind=, ?product=, ?period= (an invoice, or "open"), ?q= and ?page=.
func (m *Module) movements(ctx *fhttp.Context) error {
	who, _ := ctx.User()
	me, err := m.svc.Mine(ctx.Ctx(), who)
	if err != nil {
		return err
	}
	page, _ := strconv.Atoi(ctx.Query("page"))
	q := MovementQuery{Kind: EntryKind(ctx.Query("kind")), ProductID: ctx.Query("product"), Period: ctx.Query("period"),
		Search: ctx.Query("q"), Page: page, PerPage: m.cfg.PageSize}
	rows, total, showCosts, err := m.svc.MovementsPage(ctx.Ctx(), who, me.ID, q)
	if err != nil {
		return err
	}
	if ctx.WantsJSON() {
		items := make([]map[string]any, 0, len(rows))
		for _, r := range rows {
			item := revenueFields(r.Entry)
			if r.Invoice != nil {
				item["invoice_id"] = r.Invoice.ID
			}
			if showCosts {
				item["fee"], item["cost"] = r.Entry.Fee, r.Cost
			}
			items = append(items, item)
		}
		return ctx.JSON(stdhttp.StatusOK, fieldsResource{"items": items, "total": total, "show_costs": showCosts})
	}
	invoices, err := m.svc.Invoices(ctx.Ctx(), who, me.ID)
	if err != nil {
		return err
	}
	contracts, err := m.svc.InvestorContracts(ctx.Ctx(), who, me.ID)
	if err != nil {
		return err
	}
	sc, err := m.screen(ctx, who, "screen.movements_title", false)
	if err != nil {
		return err
	}
	if page < 1 {
		page = 1
	}
	periods := []components.SelectOption{{Value: OpenPeriod, Label: sc.Labels.T("screen.open_period")}}
	for _, inv := range invoices {
		periods = append(periods, components.SelectOption{Value: inv.ID, Label: periodText(inv.PeriodStart, inv.PeriodEnd)})
	}
	products := map[string]bool{}
	var productOptions []components.SelectOption
	for _, c := range contracts {
		for _, p := range c.Products() {
			if !products[p] {
				products[p] = true
				productOptions = append(productOptions, components.SelectOption{Value: p, Label: p})
			}
		}
	}
	kinds := sc.KindOptions()
	if !showCosts {
		kinds = sc.RevenueKindOptions()
	}
	out := make([]MovementRow, 0, len(rows))
	for _, r := range rows {
		row := MovementRow{
			ID: r.Entry.ID, Day: dayText(r.Entry.OccurredOn), Kind: sc.Labels.Kind(r.Entry.Kind), Product: r.Entry.ProductID,
			PublicRef: r.Entry.PublicReference(), Gross: brl(r.Entry.Gross), GrossSort: sortCents(r.Entry.Gross),
			Period: sc.Labels.T("screen.open_period"),
		}
		if r.Invoice != nil {
			row.Period = periodText(r.Invoice.PeriodStart, r.Invoice.PeriodEnd)
		}
		if showCosts {
			row.Fee = brl(r.Entry.Fee)
			row.Cost = "—"
			if r.Invoice != nil {
				row.Cost = brl(r.Cost)
			}
		}
		out = append(out, row)
	}
	return ctx.View(ViewMovements, MovementsPageData{
		Screen: sc, Rows: out, Query: q.Search, Kind: string(q.Kind), Product: q.ProductID, Period: q.Period,
		KindOptions: kinds, ProductOptions: productOptions, PeriodOptions: periods,
		CurrentPage: page, Pages: pageCount(total, m.cfg.PageSize), Total: total, URL: m.URLs().Movements(), ShowCosts: showCosts,
	})
}

// documents is the investor's signed contracts, receipts and reports.
func (m *Module) documents(ctx *fhttp.Context) error {
	who, _ := ctx.User()
	me, err := m.svc.Mine(ctx.Ctx(), who)
	if err != nil {
		return err
	}
	contracts, err := m.svc.InvestorContracts(ctx.Ctx(), who, me.ID)
	if err != nil {
		return err
	}
	invoices, err := m.svc.InvoiceViews(ctx.Ctx(), who, me.ID)
	if err != nil {
		return err
	}
	sc, err := m.screen(ctx, who, "screen.documents_title", false)
	if err != nil {
		return err
	}
	u := m.URLs()
	files := contractDocuments(u, sc.Labels, contracts)
	var receipts []DocumentRow
	for _, v := range invoices {
		if v.Withdrawal != nil && v.Withdrawal.Status == wallet.WithdrawalPaid && v.Withdrawal.ReceiptKey != "" {
			receipts = append(receipts, DocumentRow{
				Name: sc.Labels.line("screen.receipt_document", map[string]any{"period": periodText(v.Invoice.PeriodStart, v.Invoice.PeriodEnd)}),
				Kind: sc.Labels.T("field.receipt"), URL: u.Receipt(v.Invoice.ID),
			})
		}
	}
	months, years := reportLinks(u.MyReports(), contracts, m.svc.now().In(m.cfg.Location))
	return ctx.View(ViewDocuments, DocumentsPageData{Screen: sc, Contracts: files, Receipts: receipts, ReportMonths: months, ReportYears: years})
}

// payoutMethods is the admin's list of payout methods.
func (m *Module) payoutMethods(ctx *fhttp.Context) error {
	who, _ := ctx.User()
	views, err := m.svc.PayoutMethods(ctx.Ctx(), who)
	if err != nil {
		return err
	}
	if ctx.WantsJSON() {
		items := make([]map[string]any, 0, len(views))
		for _, v := range views {
			items = append(items, map[string]any{"id": v.Method.ID, "slug": v.Method.Slug, "name": v.Method.Name,
				"status": string(v.Method.Status), "current_version": v.Method.CurrentVersion, "accounts": v.Accounts})
		}
		return ctx.JSON(stdhttp.StatusOK, fieldsResource{"items": items})
	}
	sc, err := m.screen(ctx, who, "screen.payout_methods_title", true)
	if err != nil {
		return err
	}
	rows := make([]PayoutMethodRow, 0, len(views))
	for _, v := range views {
		rows = append(rows, methodRow(m.URLs(), sc.Labels, v))
	}
	return ctx.View(ViewAdminPayoutMethods, AdminPayoutMethodsPageData{Screen: sc, Rows: rows, StoreURL: m.URLs().PayoutMethods()})
}

// methodRequest reads what the admin writes about a method itself.
func methodRequest(ctx *fhttp.Context) PayoutMethodRequest {
	position, _ := strconv.Atoi(ctx.Input("position"))
	return PayoutMethodRequest{Slug: ctx.Input("slug"), Name: ctx.Input("name"), Description: ctx.Input("description"),
		Icon: ctx.Input("icon"), Position: position}
}

// storePayoutMethod registers a method as a draft.
func (m *Module) storePayoutMethod(ctx *fhttp.Context) error {
	who, _ := ctx.User()
	method, err := m.svc.CreatePayoutMethod(ctx.Ctx(), who, methodRequest(ctx))
	if err != nil {
		return err
	}
	if !ctx.WantsJSON() {
		return ctx.Redirect(m.URLs().PayoutMethod(method.ID))
	}
	return ctx.JSON(stdhttp.StatusCreated, fieldsResource{"id": method.ID, "slug": method.Slug, "status": string(method.Status)})
}

// payoutMethod is the builder of one method: ?field= opens a field's form,
// ?type= the form of a field of that type to add.
func (m *Module) payoutMethod(ctx *fhttp.Context) error {
	who, _ := ctx.User()
	view, err := m.svc.PayoutMethod(ctx.Ctx(), who, ctx.Param("id"))
	if err != nil {
		return err
	}
	preview, err := m.svc.PreviewPublication(ctx.Ctx(), who, view.Method.ID)
	if err != nil {
		return err
	}
	impact, err := m.svc.PayoutMethodImpact(ctx.Ctx(), who, view.Method.ID)
	if err != nil {
		return err
	}
	if ctx.WantsJSON() {
		out := map[string]any{"id": view.Method.ID, "slug": view.Method.Slug, "status": string(view.Method.Status),
			"current_version": view.Method.CurrentVersion, "accounts": view.Accounts}
		if view.Draft != nil {
			out["draft"] = view.Draft.Schema
		}
		return ctx.JSON(stdhttp.StatusOK, fieldsResource(out))
	}
	sc, err := m.screen(ctx, who, "screen.payout_method_title", true)
	if err != nil {
		return err
	}
	u := m.URLs()
	schema := Schema{Fields: []Field{}, Proof: "any"}
	switch {
	case view.Draft != nil:
		schema = view.Draft.Schema
	case view.Current != nil:
		schema = view.Current.Schema
	}
	fields := builderFields(u, sc.Labels, view.Method.ID, schema)
	data := AdminPayoutMethodPageData{
		Screen: sc, Method: methodRow(u, sc.Labels, *view), Fields: fields, Draft: schema,
		NewType: ctx.Query("type"), HolderMustMatch: schema.HolderMustMatch, Proof: schema.Proof,
		LabelPrefix: schema.Label.Prefix, LabelFields: schema.Label.Fields,
		Changes: changeRows(sc.Labels, preview.Changes), Accounts: view.Accounts, Investors: view.Investors,
		OpenWithdrawals: impact.OpenWithdrawals, Versions: versionRows(*view, m.cfg.Location),
		HasDraft: view.Draft != nil, Active: view.Method.Status == MethodActive,
		CanActivate: view.Method.Status != MethodActive && view.Method.CurrentVersion > 0,
		URL:         u.PayoutMethod(view.Method.ID), UpdateURL: u.PayoutMethod(view.Method.ID), FieldsURL: u.MethodFields(view.Method.ID),
		RulesURL: u.MethodRules(view.Method.ID), PublishURL: u.PublishMethod(view.Method.ID), ActivationURL: u.MethodActivation(view.Method.ID),
	}
	for _, r := range preview.Rules {
		data.Rules = append(data.Rules, sc.Labels.T("builder.rule_"+r))
	}
	data.Problems = sc.Labels.Summary(sc.Labels.Errors(preview.Problems))
	data.CanPublish = view.Draft != nil && len(preview.Problems) == 0
	if key := ctx.Query("field"); key != "" {
		for i := range fields {
			if fields[i].Key == key {
				data.Editing = &fields[i]
			}
		}
	}
	if data.NewType != "" {
		if _, ok := FieldTypeOf(data.NewType); !ok {
			data.NewType = ""
		}
	}
	return ctx.View(ViewAdminPayoutMethod, data)
}

// updatePayoutMethod changes what a method says about itself.
func (m *Module) updatePayoutMethod(ctx *fhttp.Context) error {
	who, _ := ctx.User()
	method, err := m.svc.UpdatePayoutMethod(ctx.Ctx(), who, ctx.Param("id"), methodRequest(ctx))
	if err != nil {
		return err
	}
	return m.backToMethod(ctx, method.ID, "flash.method_saved")
}

// backToMethod answers an act of the builder: the builder again, or the
// method's id.
func (m *Module) backToMethod(ctx *fhttp.Context, id, flash string) error {
	if !ctx.WantsJSON() {
		ctx.With("status", m.Labels(m.locale(ctx.Ctx())).T(flash))
		return ctx.Redirect(m.URLs().PayoutMethod(id))
	}
	return ctx.JSON(stdhttp.StatusOK, fieldsResource{"id": id})
}

// fieldOf reads a field of the builder's form. The options are one per
// line, "value = label"; the parameters are the type's.
func fieldOf(ctx *fhttp.Context) Field {
	f := Field{
		Key: ctx.Input("key"), Type: ctx.Input("type"), Label: ctx.Input("label"), Help: ctx.Input("help"),
		Placeholder: ctx.Input("placeholder"), Group: ctx.Input("group"),
		Required: ctx.Input("required") == "1", MaskedInLists: ctx.Input("masked_in_lists") == "1", Copyable: ctx.Input("copyable") == "1",
	}
	for _, line := range strings.Split(strings.ReplaceAll(ctx.Input("options"), "\r\n", "\n"), "\n") {
		if line = strings.TrimSpace(line); line == "" {
			continue
		}
		value, label, ok := strings.Cut(line, "=")
		if !ok {
			label = value
		}
		f.Options = append(f.Options, FieldOption{Value: strings.TrimSpace(value), Label: strings.TrimSpace(label)})
	}
	if field := strings.TrimSpace(ctx.Input("visible_field")); field != "" {
		var in []string
		for _, v := range strings.Split(ctx.Input("visible_in"), ",") {
			if v = strings.TrimSpace(v); v != "" {
				in = append(in, v)
			}
		}
		f.VisibleWhen = &VisibleWhen{Field: field, In: in}
	}
	f.Validator.MinLength, _ = strconv.Atoi(ctx.Input("min_length"))
	f.Validator.MaxLength, _ = strconv.Atoi(ctx.Input("max_length"))
	if v, err := strconv.ParseInt(strings.TrimSpace(ctx.Input("min")), 10, 64); err == nil {
		f.Validator.Min = &v
	}
	if v, err := strconv.ParseInt(strings.TrimSpace(ctx.Input("max")), 10, 64); err == nil {
		f.Validator.Max = &v
	}
	f.Validator.Pattern = ctx.Input("pattern")
	f.Validator.Sibling = ctx.Input("sibling")
	return f
}

// storeField adds a field to a method's draft.
func (m *Module) storeField(ctx *fhttp.Context) error {
	who, _ := ctx.User()
	if _, err := m.svc.AddPayoutField(ctx.Ctx(), who, ctx.Param("id"), fieldOf(ctx)); err != nil {
		return err
	}
	return m.backToMethod(ctx, ctx.Param("id"), "flash.field_added")
}

// updateField changes a field of a method's draft.
func (m *Module) updateField(ctx *fhttp.Context) error {
	who, _ := ctx.User()
	if _, err := m.svc.UpdatePayoutField(ctx.Ctx(), who, ctx.Param("id"), ctx.Param("key"), fieldOf(ctx)); err != nil {
		return err
	}
	return m.backToMethod(ctx, ctx.Param("id"), "flash.field_saved")
}

// destroyField removes a field of a method's draft.
func (m *Module) destroyField(ctx *fhttp.Context) error {
	who, _ := ctx.User()
	if _, err := m.svc.RemovePayoutField(ctx.Ctx(), who, ctx.Param("id"), ctx.Param("key")); err != nil {
		return err
	}
	return m.backToMethod(ctx, ctx.Param("id"), "flash.field_removed")
}

// moveField moves a field of a method's draft up or down.
func (m *Module) moveField(ctx *fhttp.Context) error {
	who, _ := ctx.User()
	if _, err := m.svc.MovePayoutField(ctx.Ctx(), who, ctx.Param("id"), ctx.Param("key"), ctx.Input("direction")); err != nil {
		return err
	}
	return m.backToMethod(ctx, ctx.Param("id"), "flash.field_moved")
}

// updateRules sets the rules of a method's draft.
func (m *Module) updateRules(ctx *fhttp.Context) error {
	if err := ctx.Request.ParseForm(); err != nil && !ctx.WantsJSON() {
		return validation.Errors{"form": {message("form_unreadable")}}
	}
	who, _ := ctx.User()
	in := PayoutRules{HolderMustMatch: ctx.Input("holder_must_match") == "1", Proof: ctx.Input("proof"),
		LabelPrefix: ctx.Input("label_prefix"), LabelFields: splitProducts(ctx.Request.PostForm["label_fields"])}
	if _, err := m.svc.SetPayoutRules(ctx.Ctx(), who, ctx.Param("id"), in); err != nil {
		return err
	}
	return m.backToMethod(ctx, ctx.Param("id"), "flash.rules_saved")
}

// publishMethod publishes a method's draft.
func (m *Module) publishMethod(ctx *fhttp.Context) error {
	who, _ := ctx.User()
	if _, err := m.svc.PublishPayoutMethod(ctx.Ctx(), who, ctx.Param("id")); err != nil {
		return err
	}
	return m.backToMethod(ctx, ctx.Param("id"), "flash.method_published")
}

// activateMethod offers a method to the investors.
func (m *Module) activateMethod(ctx *fhttp.Context) error {
	who, _ := ctx.User()
	if _, err := m.svc.ActivatePayoutMethod(ctx.Ctx(), who, ctx.Param("id")); err != nil {
		return err
	}
	return m.backToMethod(ctx, ctx.Param("id"), "flash.method_activated")
}

// deactivateMethod stops offering a method.
func (m *Module) deactivateMethod(ctx *fhttp.Context) error {
	who, _ := ctx.User()
	if _, err := m.svc.DeactivatePayoutMethod(ctx.Ctx(), who, ctx.Param("id")); err != nil {
		return err
	}
	return m.backToMethod(ctx, ctx.Param("id"), "flash.method_deactivated")
}

// integrationsPage draws the admin's integrations, with the secret just made
// when there is one.
func (m *Module) integrationsPage(ctx *fhttp.Context, who security.Subject, list []*Integration, secret, secretFor string) error {
	calls, err := m.svc.IntegrationCalls(ctx.Ctx(), who, 25)
	if err != nil {
		return err
	}
	if ctx.WantsJSON() {
		items := make([]map[string]any, 0, len(list))
		for _, i := range list {
			items = append(items, map[string]any{"id": i.ID, "name": i.Name, "status": string(i.Status), "endpoint": m.URLs().Ingest() + "/" + i.ID})
		}
		out := fieldsResource{"items": items}
		if secret != "" {
			out["secret"] = secret
		}
		return ctx.JSON(stdhttp.StatusOK, out)
	}
	sc, err := m.screen(ctx, who, "screen.integrations_title", true)
	if err != nil {
		return err
	}
	u := m.URLs()
	rows := make([]IntegrationRow, 0, len(list))
	for _, i := range list {
		rows = append(rows, IntegrationRow{
			ID: i.ID, Name: i.Name, Status: sc.Labels.T("integration_status." + string(i.Status)), StatusKey: string(i.Status),
			Created: i.CreatedAt.In(m.cfg.Location).Format("02/01/2006 15:04"), Endpoint: u.Ingest() + "/" + i.ID,
			Active: i.IsActive(), RotateURL: u.IntegrationSecret(i.ID), DisableURL: u.Integration(i.ID),
		})
	}
	callRows := make([]CallRow, 0, len(calls))
	for _, c := range calls {
		callRows = append(callRows, CallRow{
			ID: c.Call.ID, Integration: c.Integration.Name, Receiver: c.Call.Name,
			Status: sc.Labels.T("call_status." + string(c.Call.Status)), StatusKey: string(c.Call.Status),
			At: c.Call.CreatedAt.In(m.cfg.Location).Format("02/01/2006 15:04:05"), Exception: c.Call.Exception, Attempts: c.Call.Attempts,
			Failed: c.Call.Status == webhook.CallFailed, ReprocessURL: u.ReprocessCall(c.Integration.ID, c.Call.ID),
		})
	}
	return ctx.View(ViewAdminIntegrations, AdminIntegrationsPageData{
		Screen: sc, Rows: rows, Secret: secret, SecretFor: secretFor, Calls: callRows,
		CallsWired: m.svc.calls != nil, KeyWired: m.svc.sealer != nil, StoreURL: u.Integrations(),
	})
}

// integrations is the admin's integrations of the internal API.
func (m *Module) integrations(ctx *fhttp.Context) error {
	who, _ := ctx.User()
	list, err := m.svc.Integrations(ctx.Ctx(), who)
	if err != nil {
		return err
	}
	return m.integrationsPage(ctx, who, list, "", "")
}

// storeIntegration makes an integration and answers its secret, this once,
// on the page itself: a secret never travels in a redirect or a flash.
func (m *Module) storeIntegration(ctx *fhttp.Context) error {
	who, _ := ctx.User()
	record, secret, err := m.svc.CreateIntegration(ctx.Ctx(), who, IntegrationRequest{Name: ctx.Input("name")})
	if err != nil {
		return err
	}
	ctx.Response.Header().Set("Cache-Control", "no-store")
	list, err := m.svc.Integrations(ctx.Ctx(), who)
	if err != nil {
		return err
	}
	return m.integrationsPage(ctx, who, list, secret, record.Name)
}

// rotateIntegration gives an integration a new secret, answered this once.
func (m *Module) rotateIntegration(ctx *fhttp.Context) error {
	who, _ := ctx.User()
	record, secret, err := m.svc.RotateIntegrationSecret(ctx.Ctx(), who, ctx.Param("id"))
	if err != nil {
		return err
	}
	ctx.Response.Header().Set("Cache-Control", "no-store")
	list, err := m.svc.Integrations(ctx.Ctx(), who)
	if err != nil {
		return err
	}
	return m.integrationsPage(ctx, who, list, secret, record.Name)
}

// disableIntegration stops taking an integration's calls.
func (m *Module) disableIntegration(ctx *fhttp.Context) error {
	who, _ := ctx.User()
	if _, err := m.svc.DisableIntegration(ctx.Ctx(), who, ctx.Param("id")); err != nil {
		return err
	}
	if !ctx.WantsJSON() {
		ctx.With("status", m.Labels(m.locale(ctx.Ctx())).T("flash.integration_disabled"))
		return ctx.Redirect(m.URLs().Integrations())
	}
	return ctx.Status(stdhttp.StatusNoContent)
}

// reprocessCall sends a stored call to its processor again.
func (m *Module) reprocessCall(ctx *fhttp.Context) error {
	who, _ := ctx.User()
	if err := m.svc.ReprocessCall(ctx.Ctx(), who, ctx.Param("id"), ctx.Param("call")); err != nil {
		return err
	}
	if !ctx.WantsJSON() {
		ctx.With("status", m.Labels(m.locale(ctx.Ctx())).T("flash.call_reprocessed"))
		return ctx.Redirect(m.URLs().Integrations())
	}
	return ctx.Status(stdhttp.StatusAccepted)
}
