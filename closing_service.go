package investor

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/arandu-io/framework/data"
	"github.com/arandu-io/framework/security"
	"github.com/arandu-io/framework/validation"
	"github.com/arandu-io/hesape/database"
	"github.com/arandu-io/hesape/translation"
	wallet "github.com/hyz-is/arandu-wallet"
)

// WalletSlug is the slug of the investor's wallet in arandu-wallet: one per
// investor, held by their login user, in reais. Every invoice is deposited
// there and every withdrawal of one is paid out of it.
const WalletSlug = "investor"

// PayoutVia is the name this package asks for its investors' withdrawals
// under, and the one their wallets are opened with: arandu-wallet refuses a
// request for those wallets that does not carry it.
const PayoutVia = "investor"

// periodEndFor is the last billing day on or before asOf: the exclusive end of
// the period a closing on asOf closes. The billing day itself belongs to the
// period that starts on it.
func periodEndFor(asOf Day, billingDay int) Day {
	t := asOf.Time()
	end := Day(time.Date(t.Year(), t.Month(), billingDay, 0, 0, 0, 0, time.UTC).Format(DayLayout))
	if asOf.Before(end) {
		end = Day(end.Time().AddDate(0, -1, 0).Format(DayLayout))
	}
	return end
}

// Close closes the period of one contract that ended on the last billing day
// on or before asOf, and answers the invoice it produced.
//
// The period starts where the last invoice of the contract ended, or on the
// day the contract started. The first closing of a contract is the first billing
// day strictly after both its start and the day it was registered: a billing
// day that is not after the registration closes nothing, and what is dated
// before it is counted in the first closing.
//
// The entries counted are those of the contract's products not counted before
// -- which is how an entry dated in a closed period is counted in the next
// closing instead of reopening the old one. The costs are those of the
// period's window, shared out over the revenue.
//
// Closing the same period twice answers the invoice the first closing made.
func (s *InvestorService) Close(ctx context.Context, actor security.Subject, contractID string, asOf Day) (*Invoice, error) {
	if asOf.IsZero() {
		return nil, validation.Errors{"as_of": {message("day", dayLayout)}}
	}
	g, err := security.Authorize(ctx, s.policy, actor, EntriesManage, Investor{})
	if err != nil {
		return nil, err
	}
	named, err := Contracts(s.db).WhereKey(contractID).First(ctx, g)
	if err != nil {
		return nil, err
	}
	if named == nil {
		return nil, ErrNotFound
	}
	owner, err := Investors(s.db).WhereKey(named.InvestorID).First(ctx, g)
	if err != nil {
		return nil, err
	}
	if owner == nil {
		return nil, ErrNotFound
	}
	if _, err := security.Authorize(ctx, s.policy, actor, EntriesManage, *owner); err != nil {
		return nil, err
	}
	invoice, err := s.closeContract(ctx, actor, g, owner, named.RootID, asOf)
	if err != nil {
		return nil, err
	}
	if err := s.recordClosing(ctx, g, actor, invoice); err != nil {
		return nil, err
	}
	return invoice, nil
}

// recordClosing writes the entry of a period closed into an invoice.
func (s *InvestorService) recordClosing(ctx context.Context, g security.Grant, actor security.Subject, invoice *Invoice) error {
	return s.record(ctx, g, actor, EventPeriodClosed, "investor_invoice", invoice.ID, map[string]any{
		"investor_id": invoice.InvestorID, "period_start": string(invoice.PeriodStart), "period_end": string(invoice.PeriodEnd),
		"net": invoice.Net, "amount": invoice.Amount, "status": string(invoice.Status),
		"part_gross": invoice.GrossPart(), "withheld_inss": invoice.INSSAmount, "withheld_irrf": invoice.IRRFAmount,
		"carried_in": invoice.CarriedIn, "carried_out": invoice.CarriedOut,
	})
}

// CloseDue closes every contract whose billing day is asOf's day: the admin's
// "close the contracts that are due today". A contract with nothing to close
// yet -- one registered or started on that day or after it -- is not due, and is
// left out of both answers. A contract that fails is reported beside the
// others, and does not stop them.
func (s *InvestorService) CloseDue(ctx context.Context, actor security.Subject, asOf Day) ([]*Invoice, map[string]error, error) {
	if asOf.IsZero() {
		return nil, nil, validation.Errors{"as_of": {message("day", dayLayout)}}
	}
	g, err := security.Authorize(ctx, s.policy, actor, EntriesManage, Investor{})
	if err != nil {
		return nil, nil, err
	}
	due, err := Contracts(s.db).Where("status", "=", string(ContractActive)).
		Where("billing_day", "=", asOf.Time().Day()).OrderBy("created_at").Get(ctx, g)
	if err != nil {
		return nil, nil, err
	}
	var closed []*Invoice
	failed := map[string]error{}
	for _, c := range due {
		owner, err := Investors(s.db).WhereKey(c.InvestorID).First(ctx, g)
		if err != nil || owner == nil {
			failed[c.ID] = fmt.Errorf("investor of contract %s: %w", c.Number, errors.Join(err, ErrNotFound))
			continue
		}
		if _, err := security.Authorize(ctx, s.policy, actor, EntriesManage, *owner); err != nil {
			failed[c.ID] = err
			continue
		}
		invoice, err := s.closeContract(ctx, actor, g, owner, c.RootID, asOf)
		if isNothingToClose(err) {
			continue
		}
		if err != nil {
			failed[c.ID] = err
			continue
		}
		if err := s.recordClosing(ctx, g, actor, invoice); err != nil {
			failed[c.ID] = err
			continue
		}
		closed = append(closed, invoice)
	}
	return closed, failed, nil
}

// isNothingToClose reports whether a closing was refused because no period of
// the contract has ended, the one refusal closeContract files under "period".
func isNothingToClose(err error) bool {
	var refused validation.Errors
	return errors.As(err, &refused) && refused.Has("period")
}

// closeContract does the closing after the caller authorized and loaded the
// investor.
func (s *InvestorService) closeContract(ctx context.Context, actor security.Subject, g security.Grant, owner *Investor, rootID string, asOf Day) (*Invoice, error) {
	if !owner.IsActive() {
		return nil, validation.Errors{"investor": {message("investor_suspended")}}
	}
	if s.wallets == nil {
		return nil, fmt.Errorf("investor: no wallet service was configured (Config.Wallet)")
	}
	current, err := Contracts(s.db).Where("root_id", "=", rootID).
		Where("status", "=", string(ContractActive)).First(ctx, g)
	if err != nil {
		return nil, err
	}
	if current == nil {
		return nil, validation.Errors{"contract": {message("no_version")}}
	}
	// The contract runs from the earliest start of its versions: an amendment
	// that moves the start earlier (an aporte dated back) counts from that day,
	// as the investor's screens already read it (reportLinks).
	versions, err := Contracts(s.db).Where("root_id", "=", rootID).Get(ctx, g)
	if err != nil {
		return nil, err
	}
	// It was registered when its first version was.
	var since, registered Day
	for _, v := range versions {
		if day := DayOf(v.CreatedAt, s.location()); registered.IsZero() || day.Before(registered) {
			registered = day
		}
		if !v.StartsOn.IsZero() && (since.IsZero() || v.StartsOn.Before(since)) {
			since = v.StartsOn
		}
	}
	if since.IsZero() {
		original, err := Contracts(s.db).WhereKey(rootID).First(ctx, g)
		if err != nil {
			return nil, err
		}
		if original == nil {
			return nil, ErrNotFound
		}
		since = original.StartsOn
	}

	closing := periodEndFor(asOf, current.BillingDay)
	end := closing
	if !current.EndsOn.IsZero() && current.EndsOn.AddDays(1).Before(end) {
		end = current.EndsOn.AddDays(1)
	}
	// The closing due next is the first billing day strictly after this day.
	start, after := since, since
	if after.Before(registered) {
		after = registered
	}
	last, err := Invoices(s.db).Where("root_id", "=", rootID).OrderByDesc("period_end").First(ctx, g)
	if err != nil {
		return nil, err
	}
	if last != nil {
		if last.PeriodEnd == end {
			return last, nil
		}
		start, after = last.PeriodEnd, last.PeriodEnd
	}
	if !after.Before(closing) || !start.Before(end) {
		return nil, validation.Errors{"period": {message("nothing_to_close", translation.Replace{"number": current.Number, "day": string(NextPayDay(current.BillingDay, after.AddDays(1)))})}}
	}

	contract, err := s.scopeOfContract(ctx, g, current)
	if err != nil {
		return nil, err
	}

	// Every entry dated before the end, of the contract's products, from the
	// contract's start on, not counted in an earlier invoice of this contract.
	counted := map[string]bool{}
	links, err := InvoiceEntries(s.db).Where("root_id", "=", rootID).Get(ctx, g)
	if err != nil {
		return nil, err
	}
	for _, l := range links {
		counted[l.EntryID] = true
	}
	candidates, err := Entries(s.db).Where("occurred_on", "<", string(end)).
		Where("occurred_on", ">=", string(since)).OrderBy("occurred_at").OrderBy("id").Get(ctx, g)
	if err != nil {
		return nil, err
	}
	var entries []Entry
	var gross, fees int64
	for _, e := range candidates {
		if counted[e.ID] || !contract.covers(e.ProductID) {
			continue
		}
		entries = append(entries, *e)
		gross += e.Gross
		fees += e.Fee
	}

	// The revenue the costs are shared over: the whole application's, in the
	// window of this period.
	window, err := Entries(s.db).Where("occurred_on", ">=", string(start)).
		Where("occurred_on", "<", string(end)).Get(ctx, g)
	if err != nil {
		return nil, err
	}
	revenue := map[string]int64{}
	for _, e := range window {
		if revenueKinds[e.Kind] || e.Kind == KindReversal {
			revenue[e.ProductID] += e.Gross
		}
	}
	views, err := s.loadCosts(ctx, g)
	if err != nil {
		return nil, err
	}
	scoped := make([]ScopedCost, 0, len(views))
	for _, v := range views {
		scoped = append(scoped, ScopedCost{
			Amount: CostInWindow(v.Item, start, end, current.BillingDay),
			Scope:  v.scopeOf(),
		})
	}
	// A contract that carries its losses takes off the net what the periods
	// before it left, and one that does not starts every period clean.
	var carriedIn int64
	if current.CarryLoss && last != nil {
		carriedIn = last.CarriedOut
	}
	figures := ComputeFiguresCarrying(gross, fees, AllocateCosts(scoped, revenue, contract), current.ShareBps, carriedIn)
	if !current.CarryLoss {
		figures.CarriedOut = 0
	}

	invoice, err := Invoices(s.db).New()
	if err != nil {
		return nil, err
	}
	if invoice.ID, err = data.NewID(); err != nil {
		return nil, err
	}
	now := s.now()
	invoice.TenantID = data.Tenant(g)
	invoice.InvestorID = owner.ID
	invoice.ContractID = current.ID
	invoice.RootID = rootID
	invoice.PeriodStart, invoice.PeriodEnd = start, end
	invoice.Gross, invoice.Fees, invoice.Costs, invoice.Net = figures.Gross, figures.Fees, figures.Costs, figures.Net
	invoice.CostRatioPPM = figures.CostRatioPPM
	invoice.ShareBps = figures.ShareBps
	invoice.Amount = figures.Amount
	invoice.CarriedIn, invoice.CarriedOut = figures.CarriedIn, figures.CarriedOut
	invoice.Status = InvoiceNothingDue
	if invoice.Amount > 0 {
		invoice.Status = InvoiceAvailable
	}
	invoice.ClosedBy = actor.ID
	invoice.ClosedAt, invoice.CreatedAt, invoice.UpdatedAt = now, now, now

	err = database.Transaction(ctx, s.db, func(ctx context.Context) error {
		// The investor's row is locked and read again: a transfer that passed
		// the registration to another person while this closing was being
		// computed has changed whose wallet the money belongs in, and a
		// suspension the closing did not see still stops it.
		locked, err := s.lockInvestor(ctx, g, owner.ID)
		if err != nil {
			return err
		}
		owner = locked
		if !owner.IsActive() {
			return validation.Errors{"investor": {message("investor_suspended")}}
		}
		// The retention at source of a partner who is a person, held from the
		// investor's part and never from the base. It is computed here, with
		// the investor's row locked, because the month's tax is over every
		// payment of the month and another closing of the same investor may be
		// waiting for the lock. An investment is paid the whole part.
		if current.withholdsFor(owner) && figures.Amount > 0 {
			day := DayOf(now, s.location())
			held, err := s.withhold(ctx, g, owner, day, figures.Amount)
			if err != nil {
				return err
			}
			invoice.Amount = figures.Amount - held.Total()
			invoice.WithholdingMonth, invoice.WithholdingTable, invoice.Dependents = monthOf(day), held.Table, owner.Dependents
			invoice.INSSBase, invoice.INSSRateBps, invoice.INSSAmount = held.INSS.Base, held.INSS.RateBps, held.INSS.Amount
			invoice.IRRFBase, invoice.IRRFRateBps, invoice.IRRFReduction, invoice.IRRFAmount = held.IRRF.Base, held.IRRF.RateBps, held.IRRF.Reduction, held.IRRF.Amount
			if invoice.Amount <= 0 {
				invoice.Status = InvoiceNothingDue
			}
		}
		// An invoice still waiting when the next period closes is overdue: still
		// the investor's to withdraw, and still its own period's.
		waiting, err := Invoices(s.db).Where("root_id", "=", rootID).
			Where("status", "=", string(InvoiceAvailable)).Get(ctx, g)
		if err != nil {
			return err
		}
		for _, w := range waiting {
			w.Status = InvoiceOverdue
			w.UpdatedAt = now
			if _, err := w.Save(ctx, g); err != nil {
				return err
			}
		}
		if invoice.Amount > 0 {
			receipt, err := s.deposit(ctx, actor, owner, invoice)
			if err != nil {
				return err
			}
			invoice.WalletOperationID = receipt.Operation.ID
		}
		if _, err := invoice.Save(ctx, g); err != nil {
			return err
		}
		for _, e := range entries {
			link, err := InvoiceEntries(s.db).New()
			if err != nil {
				return err
			}
			if link.ID, err = data.NewID(); err != nil {
				return err
			}
			link.TenantID = data.Tenant(g)
			link.InvoiceID = invoice.ID
			link.RootID = rootID
			link.EntryID = e.ID
			link.CreatedAt, link.UpdatedAt = now, now
			if _, err := link.Save(ctx, g); err != nil {
				return err
			}
		}
		return nil
	})
	if err != nil {
		if errors.Is(err, database.ErrUniqueViolation) {
			// A concurrent closing of the same period won: answer its invoice. A
			// collision anywhere else -- an entry already counted -- is a fault,
			// and is reported as one.
			won, lookup := Invoices(s.db).Where("root_id", "=", rootID).Where("period_end", "=", string(end)).First(ctx, g)
			if lookup == nil && won != nil {
				return won, nil
			}
		}
		return nil, err
	}
	// The RPA of a retention is written now, while the beneficiary on it is
	// the one the money was paid to. A failure to keep the file does not undo
	// a closing that is already committed: the first request for the RPA writes
	// it again.
	if invoice.WithholdingMonth != "" {
		_, _ = s.rpaFile(ctx, g, owner, invoice, s.labelsFor(ctx))
	}
	return invoice, nil
}

// scopeOfContract is the set of products a contract version counts.
func (s *InvestorService) scopeOfContract(ctx context.Context, g security.Grant, c *Contract) (Scope, error) {
	if c.AllProducts {
		separate, err := s.separateSet(ctx, g)
		if err != nil {
			return Scope{}, err
		}
		return Scope{All: true, Separate: separate}, nil
	}
	links, err := ContractProducts(s.db).Where("contract_id", "=", c.ID).Get(ctx, g)
	if err != nil {
		return Scope{}, err
	}
	set := map[string]bool{}
	for _, l := range links {
		set[l.ProductID] = true
	}
	return Scope{Products: set}, nil
}

// deposit puts an invoice's amount in the investor's wallet, opening the
// wallet the first time. The idempotency key is the invoice: a retried closing
// deposits once.
//
// The subject is the one closing the period, so the application gives its
// finance people arandu-wallet's operator role beside this package's admin
// role. A deposit is moving money, and this package does not mint a subject
// that may.
func (s *InvestorService) deposit(ctx context.Context, actor security.Subject, owner *Investor, invoice *Invoice) (wallet.Receipt, error) {
	w, err := s.wallets.FindBySlug(ctx, actor, owner.UserID, WalletSlug)
	if errors.Is(err, wallet.ErrNotFound) {
		w, err = s.wallets.Open(ctx, actor, wallet.OpenRequest{
			HolderID:      owner.UserID,
			Slug:          WalletSlug,
			Name:          "Investidor Anjo",
			Description:   "Faturas do Investidor Anjo",
			Currency:      "BRL",
			DecimalPlaces: 2,
			// The money leaves only through a withdrawal request an operator
			// pays, and only one this package asked for: the wallet's own
			// route cannot take a part of an invoice past these rules.
			PayoutVia: PayoutVia,
		})
	}
	if err != nil {
		return wallet.Receipt{}, err
	}
	return s.wallets.Deposit(ctx, actor, wallet.DepositRequest{
		IdempotencyKey: "investor:invoice:" + invoice.ID,
		WalletID:       w.ID,
		Amount:         cents(invoice.Amount),
	})
}

// Invoices lists one investor's invoices, newest period first. The admin may
// ask about anybody; an investor about themselves.
func (s *InvestorService) Invoices(ctx context.Context, actor security.Subject, investorID string) ([]*Invoice, error) {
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
	return Invoices(s.db).Where("investor_id", "=", owner.ID).
		OrderByDesc("period_end").OrderBy("root_id").Get(ctx, g)
}
