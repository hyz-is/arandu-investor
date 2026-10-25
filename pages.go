package investor

import (
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/arandu-io/kyse/components"
	br "github.com/hyz-is/arandu-br"
	wallet "github.com/hyz-is/arandu-wallet"
)

// The page data of the screens added with the payout methods, the queue of
// withdrawals, the movements and the documents, and the builders that turn
// what the services answer into it. Nothing here reads the database or asks
// the policy.

// The screens, by the name their path gives them.
const (
	ViewAccounts           = "modules.investor.accounts"
	ViewAccountForm        = "modules.investor.account-form"
	ViewInvoices           = "modules.investor.invoices"
	ViewMovements          = "modules.investor.movements"
	ViewContracts          = "modules.investor.contracts"
	ViewDocuments          = "modules.investor.documents"
	ViewAdminPayoutMethods = "modules.investor.admin.payout-methods"
	ViewAdminPayoutMethod  = "modules.investor.admin.payout-method"
	ViewAdminWithdrawalOne = "modules.investor.admin.withdrawal"
	ViewAdminIntegrations  = "modules.investor.admin.integrations"
)

// MethodOption is a payout method an investor can declare an account with.
type MethodOption struct {
	Slug, Name, Description, Icon, URL string
	HolderMustMatch                    bool
}

// AccountCard is one payout account as a card draws it.
type AccountCard struct {
	ID, Method, MethodSlug, Icon string
	// Label is masked as the version masks the fields in lists.
	Label   string
	Version int
	// Default, Usable and the three Can say what the card offers.
	Default, Usable, Active                 bool
	CanDefault, CanReplace, CanRemove, Open bool
	// RemoveBlocked is why the account cannot be removed now.
	RemoveBlocked                     string
	DefaultURL, ReplaceURL, RemoveURL string
	// Status is "Padrão", "Ativa", "Substituída", "Removida" or "Método
	// desativado".
	Status, StatusKey string
}

// AccountsPageData is the investor's payout accounts.
type AccountsPageData struct {
	Screen
	Accounts []AccountCard
	// Methods are the ones an account can be declared with now.
	Methods []MethodOption
	// Holder and HolderDocument are the registration every account is in
	// the name of.
	Holder, HolderDocument string
}

// AccountFormPageData is the form that declares an account, or that
// replaces one, with the method's current version.
type AccountFormPageData struct {
	Screen
	Method  MethodOption
	Methods []MethodOption
	Schema  Schema
	Action  string
	// Replacing is the account being replaced, empty when declaring.
	Replacing              *AccountCard
	Holder, HolderDocument string
	BackURL                string
}

// InvoicesPageData is the investor's invoices and withdrawals, a page at a
// time, filtered on the server.
type InvoicesPageData struct {
	Screen
	Rows                       []InvoiceRow
	Accounts                   []AccountOption
	Status, Year               string
	StatusOptions, YearOptions []components.SelectOption
	CurrentPage, Pages, Total  int
	URL                        string
	ShowCosts                  bool
}

// MovementRow is one entry as the investor's movements show it.
type MovementRow struct {
	ID, Day, Kind, Product, PublicRef, Gross, Fee, Cost, Period string
	GrossSort                                                   string
}

// MovementsPageData is the entries of the investor's contracts, a page at a
// time, filtered and searched on the server.
type MovementsPageData struct {
	Screen
	Rows                                       []MovementRow
	Query, Kind, Product, Period               string
	KindOptions, ProductOptions, PeriodOptions []components.SelectOption
	CurrentPage, Pages, Total                  int
	URL                                        string
	ShowCosts                                  bool
}

// ContractsPageData is the investor's contracts.
type ContractsPageData struct {
	Screen
	Contracts []ContractRow
}

// DocumentRow is one file the investor can download.
type DocumentRow struct{ Name, Kind, Date, URL string }

// DocumentsPageData is the investor's documents: the signed contracts, the
// receipts of the paid withdrawals and the reports.
type DocumentsPageData struct {
	Screen
	Contracts, Receipts       []DocumentRow
	ReportMonths, ReportYears []ReportLink
}

// PayoutMethodRow is one method in the admin's list.
type PayoutMethodRow struct {
	ID, Slug, Name, Description, Icon, Status, StatusKey string
	Version, Accounts, Investors, Position               int
	HasDraft                                             bool
	URL                                                  string
}

// AdminPayoutMethodsPageData is the admin's list of payout methods.
type AdminPayoutMethodsPageData struct {
	Screen
	Rows     []PayoutMethodRow
	StoreURL string
}

// BuilderField is one field of a draft as the builder lists it.
type BuilderField struct {
	Field
	TypeLabel, Summary            string
	First, Last                   bool
	EditURL, UpdateURL, RemoveURL string
	MoveURL                       string
}

// ChangeRow is one difference publishing would make.
type ChangeRow struct{ Key, Label, Kind, KindKey, Properties string }

// VersionRow is one published version.
type VersionRow struct {
	Version     int
	PublishedAt string
	Fields      int
	Current     bool
}

// AdminPayoutMethodPageData is the builder of one payout method.
type AdminPayoutMethodPageData struct {
	Screen
	Method PayoutMethodRow
	// Fields are the draft's, or the current version's when there is no
	// draft yet; Editing is the field whose form is open, nil when none.
	Fields  []BuilderField
	Editing *BuilderField
	// NewType is the type of the field being added, chosen first.
	NewType string
	Draft   Schema
	// Rules of the draft.
	HolderMustMatch      bool
	Proof, LabelPrefix   string
	LabelFields          []string
	Changes              []ChangeRow
	Rules                []string
	Problems             []string
	Accounts, Investors  int
	OpenWithdrawals      int
	Versions             []VersionRow
	HasDraft, CanPublish bool
	CanActivate          bool
	Active               bool
	URL, UpdateURL       string
	FieldsURL, RulesURL  string
	PublishURL           string
	ActivationURL        string
}

// WithdrawalHistoryRow is one state a withdrawal went through.
type WithdrawalHistoryRow struct{ Status, StatusKey, By, At string }

// AdminWithdrawalPageData is the operator's page of one withdrawal.
type AdminWithdrawalPageData struct {
	Screen
	Row                              WithdrawalRow
	Schema                           Schema
	Details                          map[string]string
	HolderName, HolderDocument       string
	InvestorName, InvestorDocument   string
	HolderMustMatch, HolderMatches   bool
	Period, Method                   string
	ProofKey                         string
	Crypto                           bool
	Asset, AssetAmount, Quote, Proof string
	History                          []WithdrawalHistoryRow
	BackURL                          string
}

// methodOption is a method as an investor picks it.
func methodOption(u URLs, v PayoutMethodView) MethodOption {
	o := MethodOption{Slug: v.Method.Slug, Name: v.Method.Name, Description: v.Method.Description, Icon: v.Method.Icon,
		URL: u.NewAccountWith(v.Method.Slug)}
	if v.Current != nil {
		o.HolderMustMatch = v.Current.Schema.HolderMustMatch
	}
	return o
}

// offeredMethods are the methods an account can be declared with now.
func offeredMethods(u URLs, views []PayoutMethodView) []MethodOption {
	out := make([]MethodOption, 0, len(views))
	for _, v := range views {
		if v.Method.IsOffered() && v.Current != nil {
			out = append(out, methodOption(u, v))
		}
	}
	return out
}

// accountCards are the investor's accounts as cards.
func accountCards(u URLs, l Labels, views []PayoutAccountView) []AccountCard {
	out := make([]AccountCard, 0, len(views))
	for _, v := range views {
		c := AccountCard{
			ID: v.Account.ID, Label: v.MaskedLabel, Default: v.Default, Usable: v.Usable, Active: v.Active(), Open: v.Open,
			CanDefault: v.CanBeDefault(), CanReplace: v.CanReplace(), CanRemove: v.CanRemove(),
			RemoveBlocked: l.Message(v.RemoveBlocked),
			DefaultURL:    u.DefaultAccount(v.Account.ID), ReplaceURL: u.ReplaceAccount(v.Account.ID), RemoveURL: u.RemoveAccount(v.Account.ID),
			MethodSlug: v.Account.Kind, Method: l.T("payout." + v.Account.Kind), Icon: "other",
		}
		if v.Method != nil {
			c.Method, c.Icon = v.Method.Name, v.Method.Icon
		}
		if v.Version != nil {
			c.Version = v.Version.Version
		}
		switch {
		case v.Link != nil && v.Link.Status == LinkReplaced:
			c.StatusKey = "replaced"
		case v.Link != nil && v.Link.Status == LinkRemoved, bool(v.Account.Disabled):
			c.StatusKey = "removed"
		case !v.Usable:
			c.StatusKey = "method_inactive"
		case v.Default:
			c.StatusKey = "default"
		default:
			c.StatusKey = "active"
		}
		c.Status = l.T("account_status." + c.StatusKey)
		out = append(out, c)
	}
	return out
}

// usableAccountOptions are the accounts a withdrawal can go to, the default
// first.
func usableAccountOptions(views []PayoutAccountView) []AccountOption {
	out := make([]AccountOption, 0, len(views))
	for _, v := range views {
		if v.Usable {
			out = append(out, AccountOption{ID: v.Account.ID, Label: v.MaskedLabel, Kind: v.Account.Kind, Default: v.Default})
		}
	}
	return out
}

// methodStatus is a method's status as the admin reads it.
func methodRow(u URLs, l Labels, v PayoutMethodView) PayoutMethodRow {
	return PayoutMethodRow{
		ID: v.Method.ID, Slug: v.Method.Slug, Name: v.Method.Name, Description: v.Method.Description, Icon: v.Method.Icon,
		Status: l.T("method_status." + string(v.Method.Status)), StatusKey: string(v.Method.Status),
		Version: v.Method.CurrentVersion, Accounts: v.Accounts, Investors: v.Investors, HasDraft: v.Draft != nil,
		Position: v.Method.Position,
		URL:      u.PayoutMethod(v.Method.ID),
	}
}

// builderFields are a schema's fields as the builder lists them.
func builderFields(u URLs, l Labels, methodID string, schema Schema) []BuilderField {
	out := make([]BuilderField, 0, len(schema.Fields))
	for i, f := range schema.Fields {
		var notes []string
		if f.Required {
			notes = append(notes, l.T("builder.required"))
		}
		if f.MaskedInLists {
			notes = append(notes, l.T("builder.masked"))
		}
		if f.Copyable {
			notes = append(notes, l.T("builder.copyable"))
		}
		if f.VisibleWhen != nil {
			notes = append(notes, l.line("builder.visible_when", map[string]any{"field": f.VisibleWhen.Field}))
		}
		if len(f.Options) > 0 {
			notes = append(notes, l.line("builder.options", map[string]any{"count": len(f.Options)}))
		}
		out = append(out, BuilderField{
			Field: f, TypeLabel: l.T("field_type." + f.Type), Summary: strings.Join(notes, " · "),
			First: i == 0, Last: i == len(schema.Fields)-1,
			EditURL:   u.PayoutMethod(methodID) + "?field=" + f.Key + "#field-form",
			UpdateURL: u.MethodField(methodID, f.Key), RemoveURL: u.MethodField(methodID, f.Key), MoveURL: u.MoveField(methodID, f.Key),
		})
	}
	return out
}

// changeRows are the differences publishing would make.
func changeRows(l Labels, changes []FieldChange) []ChangeRow {
	out := make([]ChangeRow, 0, len(changes))
	for _, c := range changes {
		props := make([]string, 0, len(c.Properties))
		for _, p := range c.Properties {
			props = append(props, l.T("builder.property_"+p))
		}
		out = append(out, ChangeRow{Key: c.Key, Label: c.Label, Kind: l.T("builder.change_" + c.Kind), KindKey: c.Kind, Properties: strings.Join(props, ", ")})
	}
	return out
}

// versionRows are a method's published versions.
func versionRows(v PayoutMethodView, loc *time.Location) []VersionRow {
	out := make([]VersionRow, 0, len(v.Versions))
	for _, ver := range v.Versions {
		at := ""
		if ver.PublishedAt != nil {
			at = ver.PublishedAt.In(loc).Format("02/01/2006 15:04")
		}
		out = append(out, VersionRow{Version: ver.Version, PublishedAt: at, Fields: len(ver.Schema.Fields), Current: ver.Version == v.Method.CurrentVersion})
	}
	return out
}

// queueRows are a page of the operator's queue.
func queueRows(u URLs, l Labels, records []*WithdrawalRecord, methods map[string]*PayoutMethod, loc *time.Location) []WithdrawalRow {
	rows := make([]WithdrawalRow, 0, len(records))
	for _, r := range records {
		method := ""
		if m := methods[r.MethodID]; m != nil {
			method = m.Name
		}
		row := WithdrawalRow{
			ID: r.RequestID, Investor: r.InvestorName, Document: formatDocument(r.InvestorDocument), Amount: brl(r.Amount),
			Method: method, ProofID: r.ProofID,
			Status: l.T("withdrawal." + string(r.Status)), StatusKey: string(r.Status),
			RequestedAt: r.RequestedAt.In(loc).Format("02/01/2006 15:04"), Reason: r.Reason,
			Open: r.Status == wallet.WithdrawalRequested, Processing: r.Status == wallet.WithdrawalProcessing,
			Paid:       r.Status == wallet.WithdrawalPaid,
			ProcessURL: u.Process(r.RequestID), PayURL: u.Pay(r.RequestID), RejectURL: u.Reject(r.RequestID),
			URL: u.Withdrawal(r.RequestID),
		}
		if row.Paid {
			row.ReceiptURL = u.Receipt(r.InvoiceID)
		}
		rows = append(rows, row)
	}
	return rows
}

// formatDocument writes a CPF or a CNPJ the way it is read.
func formatDocument(doc string) string {
	if len(doc) == 11 {
		return br.CPF(doc)
	}
	if len(doc) == 14 {
		return br.CNPJ(doc)
	}
	return doc
}

// contractDocuments are an investor's signed contracts.
func contractDocuments(u URLs, l Labels, list []ContractResource) []DocumentRow {
	out := make([]DocumentRow, 0, len(list))
	for _, r := range list {
		c := r.Contract()
		if c.FileKey == "" {
			continue
		}
		out = append(out, DocumentRow{
			Name: l.line("screen.contract_document", map[string]any{"number": c.Number, "version": c.Version}),
			Kind: l.T("noun.contract"), Date: dayText(c.SignedOn), URL: u.ContractFile(c.ID),
		})
	}
	return out
}

// pageCount is how many pages a listing of total rows has.
func pageCount(total, per int) int {
	if per <= 0 {
		return 1
	}
	return (total + per - 1) / per
}

// statusOptions are the states of an invoice as a filter offers them.
func invoiceStatusOptions(l Labels) []components.SelectOption {
	out := make([]components.SelectOption, 0, 4)
	for _, st := range []InvoiceStatus{InvoiceAvailable, InvoiceOverdue, InvoiceWithdrawn, InvoiceNothingDue} {
		out = append(out, components.SelectOption{Value: string(st), Label: l.Status(st)})
	}
	return out
}

// yearOptions are the years from the first given to now, newest first.
func yearOptions(first, now int) []components.SelectOption {
	if first <= 0 || first > now {
		first = now
	}
	out := make([]components.SelectOption, 0, now-first+1)
	for y := now; y >= first; y-- {
		out = append(out, components.SelectOption{Value: strconv.Itoa(y), Label: strconv.Itoa(y)})
	}
	return out
}

// sortedKeys are a map's keys in order.
func sortedKeys(m map[string]string) []string {
	out := make([]string, 0, len(m))
	for k := range m {
		out = append(out, k)
	}
	sort.Strings(out)
	return out
}

// periodOptions are the preset periods a queue is filtered by.
func (s Screen) periodOptions() []components.SelectOption {
	out := make([]components.SelectOption, 0, 4)
	for _, p := range []string{"7d", "30d", "90d", "year"} {
		out = append(out, components.SelectOption{Value: p, Label: s.Labels.T("period." + p)})
	}
	return out
}

// sourceOptions are where an entry can come from, as a filter offers them.
func (s Screen) sourceOptions() []components.SelectOption {
	out := make([]components.SelectOption, 0, len(EntrySources))
	for _, src := range EntrySources {
		out = append(out, components.SelectOption{Value: string(src), Label: s.Labels.T("source." + string(src))})
	}
	return out
}

// FieldTypeOptions are the field types the builder offers, by their labels.
func (s Screen) FieldTypeOptions() []components.SelectOption {
	out := make([]components.SelectOption, 0, len(fieldCatalog))
	for _, t := range fieldCatalog {
		out = append(out, components.SelectOption{Value: t.Name(), Label: s.Labels.T("field_type." + t.Name())})
	}
	return out
}

// ProofOptions are the payment identifiers a method can name.
func (s Screen) ProofOptions() []components.SelectOption {
	out := make([]components.SelectOption, 0, len(proofPatterns))
	for _, p := range proofPatterns {
		out = append(out, components.SelectOption{Value: p.Key, Label: s.Labels.T("proof." + p.Key)})
	}
	return out
}

// IconOptions are the icons a method can draw.
func (s Screen) IconOptions() []components.SelectOption {
	out := make([]components.SelectOption, 0, len(PayoutIcons))
	for _, i := range PayoutIcons {
		out = append(out, components.SelectOption{Value: i, Label: s.Labels.T("icon." + i)})
	}
	return out
}

// ChoiceFieldOptions are the selects and radios of a schema that come before
// the field with the key -- every one of them when the key is empty -- which
// is what a field can be shown by, and what a PIX key reads its kind from.
func (s Screen) ChoiceFieldOptions(schema Schema, key string) []components.SelectOption {
	var out []components.SelectOption
	for _, f := range schema.Fields {
		if f.Key == key {
			break
		}
		if f.Type == "select" || f.Type == "radio" {
			out = append(out, components.SelectOption{Value: f.Key, Label: f.Label})
		}
	}
	return out
}

// TypeTakes says which properties a field type's form asks for: "options",
// "lengths", "bounds", "pattern" or "sibling".
func TypeTakes(typ, property string) bool {
	switch property {
	case "options":
		t, ok := FieldTypeOf(typ)
		return ok && t.TakesOptions()
	case "lengths":
		return typ == "text" || typ == "textarea" || typ == "pattern"
	case "bounds":
		return typ == "number"
	case "pattern":
		return typ == "pattern"
	case "sibling":
		return typ == "pix_key"
	}
	return false
}

// OptionsText writes a field's options the way the builder's form takes
// them: one per line, "value = label".
func OptionsText(f Field) string {
	lines := make([]string, 0, len(f.Options))
	for _, o := range f.Options {
		lines = append(lines, o.Value+" = "+o.Label)
	}
	return strings.Join(lines, "\n")
}

// IntText is a bound as a form writes it, empty for none.
func IntText(v *int64) string {
	if v == nil {
		return ""
	}
	return strconv.FormatInt(*v, 10)
}

// LengthText is a length as a form writes it, empty for none.
func LengthText(n int) string {
	if n == 0 {
		return ""
	}
	return strconv.Itoa(n)
}

// IntegrationRow is one integration as the admin's list shows it.
type IntegrationRow struct {
	ID, Name, Status, StatusKey, Created, LastSecret, Endpoint string
	Active                                                     bool
	RotateURL, DisableURL                                      string
}

// CallRow is one call an integration made.
type CallRow struct {
	ID, Integration, Receiver, Status, StatusKey, At, Exception string
	Attempts                                                    int
	Failed                                                      bool
	ReprocessURL                                                string
}

// AdminIntegrationsPageData is the admin's integrations of the internal
// API, the calls they made, and -- right after one is created or rotated --
// its secret, shown this once.
type AdminIntegrationsPageData struct {
	Screen
	Rows []IntegrationRow
	// Secret and SecretFor are the secret just made and the integration it
	// belongs to; empty on every other answer.
	Secret, SecretFor string
	// Calls are the latest calls, and CallsWired says the application handed
	// the module the webhook CallService (Module.UseCalls).
	Calls      []CallRow
	CallsWired bool
	// KeyWired says Config.Key is set, without which no integration is made.
	KeyWired bool
	StoreURL string
}
