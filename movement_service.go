package investor

import (
	"context"
	"strings"

	"github.com/arandu-io/framework/security"
	"github.com/arandu-io/framework/validation"
)

// The investor's movements: the entries of the products of their contracts,
// dated in each contract's period, a page at a time, filtered, searched and
// counted in the database. What the investor reads of each is the public
// reference, never the buyer or the caller's identifier, and under a
// contract that hides the costs only the entries that moved the revenue,
// without their fee.

// MovementQuery narrows the investor's movements. Every field is optional;
// Page counts from one.
type MovementQuery struct {
	Kind      EntryKind
	ProductID string
	// Period is the id of the invoice whose period counted the entries, or
	// OpenPeriod for the entries no closing counted yet.
	Period string
	// Search finds the public reference.
	Search        string
	Page, PerPage int
}

// OpenPeriod is the Period of a MovementQuery for the entries of the period
// still open.
const OpenPeriod = "open"

// Movement is one entry as the investor reads it.
type Movement struct {
	Entry Entry
	// Invoice is the closing that counted it, nil while its period is open.
	Invoice *Invoice
	// Cost is its share of the costs of the closing that counted it; zero
	// while open, or when the costs are hidden.
	Cost int64
}

// MovementsPage is a page of the movements of one investor's contracts and
// how many there are, and whether their fees and costs are shown to whoever
// asked: the investor reads their own, the admin anybody's.
func (s *InvestorService) MovementsPage(ctx context.Context, actor security.Subject, investorID string, q MovementQuery) ([]Movement, int, bool, error) {
	g, err := security.Authorize(ctx, s.policy, actor, DashboardView, Investor{})
	if err != nil {
		return nil, 0, false, err
	}
	owner, err := Investors(s.db).WhereKey(investorID).First(ctx, g)
	if err != nil {
		return nil, 0, false, err
	}
	if owner == nil {
		return nil, 0, false, ErrNotFound
	}
	if _, err := security.Authorize(ctx, s.policy, actor, DashboardView, *owner); err != nil {
		return nil, 0, false, err
	}
	if q.PerPage <= 0 || q.PerPage > maxLimit {
		q.PerPage = defaultLimit
	}
	if q.Page < 1 {
		q.Page = 1
	}
	contracts, err := Contracts(s.db).Where("investor_id", "=", owner.ID).OrderBy("version").Get(ctx, g)
	if err != nil {
		return nil, 0, false, err
	}
	// The contract every version shares, read by the version in force: its
	// products and its end; the start is the original's.
	type span struct {
		start, end Day
		scope      Scope
	}
	starts := map[string]Day{}
	current := map[string]*Contract{}
	for _, c := range contracts {
		if c.Version == 1 || starts[c.RootID].IsZero() {
			starts[c.RootID] = c.StartsOn
		}
		if c.Status == ContractActive || current[c.RootID] == nil {
			current[c.RootID] = c
		}
	}
	shown, err := s.costsShown(ctx, g, actor, owner.ID)
	if err != nil {
		return nil, 0, false, err
	}
	showCosts := len(current) > 0
	var spans []span
	roots := make([]any, 0, len(current))
	for root, c := range current {
		scope, err := s.scopeOfContract(ctx, g, c)
		if err != nil {
			return nil, 0, false, err
		}
		spans = append(spans, span{start: starts[root], end: c.EndsOn, scope: scope})
		roots = append(roots, root)
		showCosts = showCosts && shown[root]
	}
	if len(spans) == 0 {
		return nil, 0, showCosts, nil
	}
	if !showCosts && q.Kind != "" && !revenueKind(q.Kind) {
		return nil, 0, showCosts, validation.Errors{"kind": {message("entry_kind")}}
	}

	// The entries counted by each of the investor's closings, for the
	// period filter and for the column that names it.
	invoices, err := Invoices(s.db).Where("investor_id", "=", owner.ID).Get(ctx, g)
	if err != nil {
		return nil, 0, false, err
	}
	invoiceByID := map[string]*Invoice{}
	for _, inv := range invoices {
		invoiceByID[inv.ID] = inv
	}
	links, err := InvoiceEntries(s.db).WhereIn("root_id", roots).Get(ctx, g)
	if err != nil {
		return nil, 0, false, err
	}
	countedIn := map[string]string{}
	var counted, inPeriod []any
	for _, l := range links {
		countedIn[l.EntryID] = l.InvoiceID
		counted = append(counted, l.EntryID)
		if l.InvoiceID == q.Period {
			inPeriod = append(inPeriod, l.EntryID)
		}
	}
	if q.Period != "" && q.Period != OpenPeriod && invoiceByID[q.Period] == nil {
		return nil, 0, showCosts, validation.Errors{"period": {message("one_of", map[string]any{"options": OpenPeriod})}}
	}

	filtered := func() *EntryQuery {
		b := Entries(s.db).Where(func(w *EntryQuery) {
			for i, sp := range spans {
				clause := func(c *EntryQuery) {
					c.Where("occurred_on", ">=", string(sp.start))
					if !sp.end.IsZero() {
						c.Where("occurred_on", "<=", string(sp.end))
					}
					if !sp.scope.All {
						products := make([]any, 0, len(sp.scope.Products))
						for p := range sp.scope.Products {
							products = append(products, p)
						}
						c.WhereIn("product_id", products)
					}
				}
				if i == 0 {
					w.Where(clause)
				} else {
					w.OrWhere(clause)
				}
			}
		})
		if !showCosts {
			b = b.Where("gross", "!=", 0)
		}
		if q.Kind != "" {
			b = b.Where("kind", "=", string(q.Kind))
		}
		if q.ProductID != "" {
			b = b.Where("product_id", "=", q.ProductID)
		}
		switch {
		case q.Period == OpenPeriod && len(counted) > 0:
			b = b.WhereNotIn("id", counted)
		case q.Period != "" && q.Period != OpenPeriod:
			if len(inPeriod) == 0 {
				inPeriod = []any{""}
			}
			b = b.WhereIn("id", inPeriod)
		}
		if term := strings.ToUpper(strings.TrimSpace(q.Search)); term != "" {
			b = b.Where("public_ref", "like", term+"%")
		}
		return b
	}
	total, err := filtered().Count(ctx, g)
	if err != nil {
		return nil, 0, false, err
	}
	rows, err := filtered().OrderByDesc("occurred_at").OrderByDesc("id").
		Offset((q.Page-1)*q.PerPage).Limit(q.PerPage).Get(ctx, g)
	if err != nil {
		return nil, 0, false, err
	}
	out := make([]Movement, 0, len(rows))
	for _, e := range rows {
		m := Movement{Entry: *e, Invoice: invoiceByID[countedIn[e.ID]]}
		if !showCosts {
			m.Entry.Fee, m.Entry.Net, m.Entry.FeeDetail = 0, 0, ""
		} else if m.Invoice != nil && e.Gross > 0 {
			m.Cost = roundDiv(e.Gross*m.Invoice.CostRatioPPM, 1_000_000)
		}
		// What can name a buyer never leaves for the investor.
		m.Entry.Description, m.Entry.ExternalRef, m.Entry.CreatedBy = "", "", ""
		out = append(out, m)
	}
	return out, int(total), showCosts, nil
}

// revenueKind reports whether entries of the kind move the revenue.
func revenueKind(k EntryKind) bool {
	for _, r := range investorRevenueKinds {
		if r == k {
			return true
		}
	}
	return false
}
