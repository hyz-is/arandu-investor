package investor

import (
	"context"
	"errors"
	"slices"
	"strings"

	"github.com/arandu-io/framework/security"
	"github.com/arandu-io/framework/validation"
	"github.com/arandu-io/hesape/filesystem"
	"github.com/arandu-io/hesape/translation"
	wallet "github.com/hyz-is/arandu-wallet"
)

// What the screens need beyond the use cases: the wallet behind the panel, the
// admin's books a page at a time, and the operator's side of an investor's
// withdrawal. Every method asks the policy before it reads, like every other.

// PayoutAccounts are the accounts the investor can be paid into, from
// arandu-wallet, the usable ones first.
func (s *InvestorService) PayoutAccounts(ctx context.Context, actor security.Subject, investorID string) ([]*wallet.PayoutAccount, error) {
	g, err := security.Authorize(ctx, s.policy, actor, ReportsView, Investor{})
	if err != nil {
		return nil, err
	}
	owner, err := Investors(s.db).WhereKey(investorID).First(ctx, g)
	if err != nil {
		return nil, err
	}
	if owner == nil {
		return nil, ErrNotFound
	}
	if _, err := security.Authorize(ctx, s.policy, actor, ReportsView, *owner); err != nil {
		return nil, err
	}
	return s.wallets.PayoutAccountsOf(ctx, actor, owner.UserID)
}

// PixKeyTypes are the kinds of PIX key an investor can be paid into.
var PixKeyTypes = []string{"cpf", "cnpj", "email", "phone", "random"}

// The kinds of payout account an investor declares, as arandu-wallet keeps
// them.
const (
	PayoutPix  = "pix"
	PayoutBank = "bank"
)

// BankAccountTypes are the kinds of bank account an investor can be paid
// into: checking and savings.
var BankAccountTypes = []string{"checking", "savings"}

// BankAccountRequest is a bank account an investor declares to be paid into.
// The holder is not here: an investor is paid into an account in the name and
// the document of their registration, whatever a form says.
type BankAccountRequest struct {
	// Bank is the bank's code or name: "341", "Itaú".
	Bank string
	// Branch is the agency, with its digit when it has one.
	Branch string
	// Number is the account number, with its digit.
	Number string
	// Type is one of BankAccountTypes.
	Type string
}

// Validate reports the errors per field.
func (r BankAccountRequest) Validate() validation.Errors {
	e := validation.Errors{}
	validation.Required(e, "bank", strings.TrimSpace(r.Bank))
	validation.MaxLen(e, "bank", r.Bank, maxNameLen)
	validation.Required(e, "branch", strings.TrimSpace(r.Branch))
	validation.MaxLen(e, "branch", r.Branch, 12)
	validation.Required(e, "account_number", strings.TrimSpace(r.Number))
	validation.MaxLen(e, "account_number", r.Number, 24)
	if !slices.Contains(BankAccountTypes, r.Type) {
		e.Add("account_type", message("one_of", translation.Replace{"options": strings.Join(BankAccountTypes, ", ")}))
	}
	return e
}

var _ validation.Validatable = BankAccountRequest{}

// holderName is the name an investor's accounts are held in: the company's
// registered name, or the person's.
func holderName(me *Investor) string {
	if me.Kind == Company && me.LegalName != "" {
		return me.LegalName
	}
	return me.Name
}

// AddPixAccount declares a PIX key the investor who is asking is paid into,
// in the name and the document of their registration: an investor is paid
// into an account of their own, never a third party's.
//
// Deprecated: it is DeclarePayoutAccount with the method MethodPix and the
// values {"key_type", "key"}, kept so code written for earlier releases
// keeps working. A refusal is keyed by the inputs earlier releases named,
// pix_key_type and pix_key.
func (s *InvestorService) AddPixAccount(ctx context.Context, actor security.Subject, keyType, key string) (*wallet.PayoutAccount, error) {
	g, err := security.Authorize(ctx, s.policy, actor, PayoutAccountsManage, Investor{})
	if err != nil {
		return nil, err
	}
	if _, err := s.ownerByUser(ctx, g, actor, PayoutAccountsManage, Investors(s.db).Where("user_id", "=", actor.ID)); err != nil {
		return nil, err
	}
	view, err := s.DeclarePayoutAccount(ctx, actor, MethodPix, map[string]string{"key_type": keyType, "key": key})
	if err != nil {
		return nil, renameRefusals(err, map[string]string{"key_type": "pix_key_type", "key": "pix_key"})
	}
	return view.Account, nil
}

// AddBankAccount declares a bank account the investor who is asking is paid
// into, in the name and the document of their registration, as AddPixAccount
// does for a PIX key.
//
// Deprecated: it is DeclarePayoutAccount with the method MethodTED and the
// values {"bank", "branch", "account_number", "account_type"}.
func (s *InvestorService) AddBankAccount(ctx context.Context, actor security.Subject, in BankAccountRequest) (*wallet.PayoutAccount, error) {
	g, err := security.Authorize(ctx, s.policy, actor, PayoutAccountsManage, Investor{})
	if err != nil {
		return nil, err
	}
	if _, err := s.ownerByUser(ctx, g, actor, PayoutAccountsManage, Investors(s.db).Where("user_id", "=", actor.ID)); err != nil {
		return nil, err
	}
	view, err := s.DeclarePayoutAccount(ctx, actor, MethodTED, map[string]string{
		"bank": in.Bank, "branch": in.Branch, "account_number": in.Number, "account_type": in.Type,
	})
	if err != nil {
		return nil, renameRefusals(err, nil)
	}
	return view.Account, nil
}

// renameRefusals keys the refusals of an account's values by the inputs a
// form of earlier releases named: "detail_<key>" becomes the name given, or
// the key itself.
func renameRefusals(err error, names map[string]string) error {
	var errs validation.Errors
	if !errors.As(err, &errs) {
		return err
	}
	out := validation.Errors{}
	for field, messages := range errs {
		if key, ok := strings.CutPrefix(field, DetailPrefix); ok {
			field = key
			if name, ok := names[key]; ok {
				field = name
			}
		}
		out[field] = messages
	}
	return out
}

// EntriesQuery narrows the admin's books. Page counts from one.
type EntriesQuery struct {
	Search    string
	Kind      EntryKind
	ProductID string
	// Source is where the entries came from: SourceManual, SourceAPI (the
	// application's code) or SourceIngest (the internal API).
	Source EntrySource
	// From and To bound the day the entries happened, both included.
	From, To Day
	Sort     string
	Dir      string
	Page     int
	PerPage  int
}

// sortableEntry is the ordering allowlist of the books.
var sortableEntry = map[string]string{
	"": "occurred_at", "occurred_on": "occurred_at", "gross": "gross", "product": "product_id", "kind": "kind",
}

// EntriesPage is a page of the admin's books and how many rows the whole
// listing has.
func (s *InvestorService) EntriesPage(ctx context.Context, actor security.Subject, q EntriesQuery) ([]*Entry, int, error) {
	g, err := security.Authorize(ctx, s.policy, actor, EntriesManage, Investor{})
	if err != nil {
		return nil, 0, err
	}
	column, ok := sortableEntry[q.Sort]
	if !ok {
		return nil, 0, validation.Errors{"sort": {message("books_sort")}}
	}
	if !q.From.IsZero() && !q.To.IsZero() && q.To.Before(q.From) {
		return nil, 0, validation.Errors{"to": {message("not_before_from")}}
	}
	if q.PerPage <= 0 || q.PerPage > maxLimit {
		q.PerPage = defaultLimit
	}
	if q.Page < 1 {
		q.Page = 1
	}
	filtered := func() *EntryQuery {
		b := Entries(s.db)
		if q.Kind != "" {
			b = b.Where("kind", "=", string(q.Kind))
		}
		if q.ProductID != "" {
			b = b.Where("product_id", "=", q.ProductID)
		}
		if q.Source != "" {
			b = b.Where("source", "=", string(q.Source))
		}
		if !q.From.IsZero() {
			b = b.Where("occurred_on", ">=", string(q.From))
		}
		if !q.To.IsZero() {
			b = b.Where("occurred_on", "<=", string(q.To))
		}
		if term := strings.TrimSpace(q.Search); term != "" {
			like := "%" + term + "%"
			b = b.Where(func(w *EntryQuery) {
				w.Where("description", "like", like).OrWhere("external_ref", "like", like).OrWhere("product_id", "like", like).
					OrWhere("public_ref", "=", strings.ToUpper(term))
			})
		}
		return b
	}
	total, err := filtered().Count(ctx, g)
	if err != nil {
		return nil, 0, err
	}
	page := filtered()
	if q.Dir == "asc" {
		page = page.OrderBy(column)
	} else {
		page = page.OrderByDesc(column)
	}
	rows, err := page.OrderByDesc("id").Offset((q.Page-1)*q.PerPage).Limit(q.PerPage).Get(ctx, g)
	if err != nil {
		return nil, 0, err
	}
	return rows, int(total), nil
}

// InvoiceReceipt opens the receipt of an invoice's paid withdrawal, for the
// investor and the admin. The caller closes the body.
func (s *InvestorService) InvoiceReceipt(ctx context.Context, actor security.Subject, invoiceID string) (*wallet.WithdrawalRequest, filesystem.File, error) {
	g, err := security.Authorize(ctx, s.policy, actor, ReportsView, Investor{})
	if err != nil {
		return nil, filesystem.File{}, err
	}
	inv, err := Invoices(s.db).WhereKey(invoiceID).First(ctx, g)
	if err != nil {
		return nil, filesystem.File{}, err
	}
	if inv == nil || inv.WithdrawalRequestID == "" {
		return nil, filesystem.File{}, ErrNotFound
	}
	if _, _, err := s.invoiceOfRequest(ctx, actor, g, inv.WithdrawalRequestID, ReportsView); err != nil {
		return nil, filesystem.File{}, err
	}
	return s.wallets.WithdrawalReceipt(ctx, actor, inv.WithdrawalRequestID)
}

// AdminCosts lists the declared costs for the admin who declares them.
func (s *InvestorService) AdminCosts(ctx context.Context, actor security.Subject) ([]CostView, error) {
	g, err := security.Authorize(ctx, s.policy, actor, CostsManage, Investor{})
	if err != nil {
		return nil, err
	}
	if _, err := CostItems(s.db).Count(ctx, g); err != nil {
		return nil, err
	}
	return s.loadCosts(ctx, g)
}
