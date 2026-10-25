package investor

import (
	"context"
	"errors"
	"fmt"
	"strconv"

	"github.com/arandu-io/framework/data"
	"github.com/arandu-io/framework/security"
	"github.com/arandu-io/framework/validation"
	"github.com/arandu-io/hesape/database"
	wallet "github.com/hyz-is/arandu-wallet"
)

// The investor's side of a withdrawal. The flow itself -- the hold, the
// operator, the receipt -- is arandu-wallet's; what is decided here is this
// package's rule about what may be withdrawn: one invoice, whole, of a period
// already closed, with no minimum.

// InvoiceView is an invoice with the state of its withdrawal, as arandu-wallet
// knows it.
type InvoiceView struct {
	Invoice    Invoice
	Withdrawal *wallet.WithdrawalRequest
	// ShowCosts says whether the invoice's fees, costs and net are shown to
	// whoever asked; false leaves them at zero.
	ShowCosts bool
}

// Withdrawn reports whether the invoice was paid out.
func (v InvoiceView) Withdrawn() bool {
	return v.Withdrawal != nil && v.Withdrawal.Status == wallet.WithdrawalPaid
}

// Pending reports whether a request for it is waiting for an operator.
func (v InvoiceView) Pending() bool { return v.Withdrawal != nil && v.Withdrawal.Open() }

// Withdrawable reports whether the investor may ask for it now.
func (v InvoiceView) Withdrawable() bool {
	return v.Invoice.Amount > 0 &&
		(v.Invoice.Status == InvoiceAvailable || v.Invoice.Status == InvoiceOverdue) &&
		!v.Withdrawn() && !v.Pending()
}

// ErrNotWithdrawable is an invoice that cannot be asked for: nothing due,
// already paid out, or a request for it still waiting.
var ErrNotWithdrawable = errors.New("investor: this invoice cannot be withdrawn now")

// WithdrawInvoice asks arandu-wallet to pay one invoice, whole, to one of the
// investor's payout accounts -- the default one when none is named. The
// account has to take new withdrawals: its method active, the account
// neither replaced nor removed. The investor asks for their own; the admin
// may ask on an investor's behalf.
func (s *InvestorService) WithdrawInvoice(ctx context.Context, actor security.Subject, invoiceID, accountID string) (*InvoiceView, error) {
	g, err := security.Authorize(ctx, s.policy, actor, ReportsView, Investor{})
	if err != nil {
		return nil, err
	}
	invoice, err := Invoices(s.db).WhereKey(invoiceID).First(ctx, g)
	if err != nil {
		return nil, err
	}
	if invoice == nil {
		return nil, ErrNotFound
	}
	owner, err := Investors(s.db).WhereKey(invoice.InvestorID).First(ctx, g)
	if err != nil {
		return nil, err
	}
	if owner == nil {
		return nil, ErrNotFound
	}
	if _, err := security.Authorize(ctx, s.policy, actor, ReportsView, *owner); err != nil {
		return nil, err
	}
	view, err := s.viewOf(ctx, actor, invoice)
	if err != nil {
		return nil, err
	}
	if !view.Withdrawable() {
		return nil, fmt.Errorf("%w: status %s, amount %d", ErrNotWithdrawable, invoice.Status, invoice.Amount)
	}
	accounts, err := s.accountViews(ctx, g, actor, owner)
	if err != nil {
		return nil, err
	}
	var chosen *PayoutAccountView
	for i := range accounts {
		if (accountID == "" && accounts[i].Default) || (accountID != "" && accounts[i].Account.ID == accountID) {
			chosen = &accounts[i]
		}
	}
	switch {
	case chosen == nil:
		return nil, validation.Errors{"account_id": {message("account_required")}}
	case !chosen.Usable || chosen.Link == nil:
		return nil, validation.Errors{"account_id": {message("account_inactive")}}
	}
	accountID = chosen.Account.ID
	w, err := s.wallets.FindBySlug(ctx, actor, owner.UserID, WalletSlug)
	if err != nil {
		return nil, err
	}
	attempt := invoice.WithdrawalAttempts + 1
	req, err := s.wallets.RequestWithdrawal(ctx, actor, wallet.WithdrawalRequestInput{
		IdempotencyKey: "investor:invoice:" + invoice.ID + ":withdrawal:" + strconv.Itoa(attempt),
		WalletID:       w.ID,
		Amount:         cents(invoice.Amount),
		AccountID:      accountID,
		Reference:      "investor:invoice:" + invoice.ID,
		Via:            PayoutVia,
	})
	if err != nil {
		return nil, err
	}
	invoice.WithdrawalRequestID = req.ID
	invoice.WithdrawalAttempts = attempt
	invoice.UpdatedAt = s.now()
	rec, err := WithdrawalRecords(s.db).Where("request_id", "=", req.ID).First(ctx, g)
	if err != nil {
		return nil, err
	}
	if rec == nil {
		if rec, err = WithdrawalRecords(s.db).New(); err != nil {
			return nil, err
		}
		if rec.ID, err = data.NewID(); err != nil {
			return nil, err
		}
		rec.TenantID = data.Tenant(g)
		rec.RequestID, rec.InvoiceID, rec.InvestorID = req.ID, invoice.ID, owner.ID
		rec.InvestorName, rec.InvestorDocument = owner.DisplayName(), owner.Document
		rec.AccountID, rec.MethodID, rec.VersionID = accountID, chosen.Link.MethodID, chosen.Link.VersionID
		rec.Amount = invoice.Amount
		rec.RequestedBy, rec.RequestedAt = req.RequestedBy, req.RequestedAt
		rec.CreatedAt = s.now()
	}
	rec.Follow(req, s.now())
	err = database.Transaction(ctx, s.db, func(ctx context.Context) error {
		if _, err := invoice.Save(ctx, g); err != nil {
			return err
		}
		_, err := rec.Save(ctx, g)
		return err
	})
	if err != nil {
		return nil, err
	}
	if err := s.record(ctx, g, actor, EventWithdrawalRequested, "investor_invoice", invoice.ID, map[string]any{
		"investor_id": owner.ID, "request_id": req.ID, "amount": invoice.Amount, "account_id": accountID,
	}); err != nil {
		return nil, err
	}
	answer := &InvoiceView{Invoice: *invoice, Withdrawal: req, ShowCosts: true}
	shown, err := s.costsShown(ctx, g, actor, owner.ID)
	if err != nil {
		return nil, err
	}
	if !shown[invoice.RootID] {
		answer.hideCosts()
	}
	return answer, nil
}

// InvoiceViews lists one investor's invoices with the state of each one's
// withdrawal. An invoice whose request was paid reads as withdrawn.
func (s *InvestorService) InvoiceViews(ctx context.Context, actor security.Subject, investorID string) ([]InvoiceView, error) {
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
	invoices, err := Invoices(s.db).Where("investor_id", "=", owner.ID).
		OrderByDesc("period_end").OrderBy("root_id").Get(ctx, g)
	if err != nil {
		return nil, err
	}
	shown, err := s.costsShown(ctx, g, actor, owner.ID)
	if err != nil {
		return nil, err
	}
	out := make([]InvoiceView, 0, len(invoices))
	for _, inv := range invoices {
		v, err := s.viewOf(ctx, actor, inv)
		if err != nil {
			return nil, err
		}
		if !shown[inv.RootID] {
			v.hideCosts()
		}
		out = append(out, *v)
	}
	return out, nil
}

// viewOf reads the invoice's latest withdrawal request from arandu-wallet,
// asked as the same subject, so the wallet's own policy decides what it shows.
func (s *InvestorService) viewOf(ctx context.Context, actor security.Subject, inv *Invoice) (*InvoiceView, error) {
	v := &InvoiceView{Invoice: *inv, ShowCosts: true}
	if inv.WithdrawalRequestID == "" {
		return v, nil
	}
	requests, err := s.wallets.WithdrawalRequestsOf(ctx, actor, wallet.WithdrawalFilter{Limit: 200})
	if err != nil {
		return nil, err
	}
	for _, r := range requests {
		if r.ID == inv.WithdrawalRequestID {
			v.Withdrawal = r
			if r.Status == wallet.WithdrawalPaid {
				v.Invoice.Status = InvoiceWithdrawn
			}
			break
		}
	}
	return v, nil
}
