package investor

import (
	"context"

	"github.com/arandu-io/framework/security"
)

// What the investor is shown of the money behind their share. A contract
// that hides the costs shows the investor the revenue and their part of it,
// and nothing of the fees, the costs, the taxes, the expenses or the net:
// every screen, report and response of the investor's side reads the answer
// from here, and the admin is always shown everything.

// costsShown answers, for each contract of the investor by its root, whether
// the subject reads its fees, costs and net. The version in force speaks for
// the contract; a contract with none left in force is read by its latest
// version. The caller has authorized the subject on the investor.
func (s *InvestorService) costsShown(ctx context.Context, g security.Grant, actor security.Subject, investorID string) (map[string]bool, error) {
	versions, err := Contracts(s.db).Where("investor_id", "=", investorID).
		OrderBy("root_id").OrderBy("version").Get(ctx, g)
	if err != nil {
		return nil, err
	}
	shown := map[string]bool{}
	settled := map[string]bool{}
	for _, c := range versions {
		if settled[c.RootID] {
			continue
		}
		shown[c.RootID] = c.CostsVisibleTo(actor)
		if c.Status == ContractActive {
			settled[c.RootID] = true
		}
	}
	return shown, nil
}

// revenueLine reports whether an entry is one the investor is shown when the
// costs are hidden: one that moved the revenue. A fee, an expense or a tax --
// and the reversal of one -- moved only what was taken from it.
func revenueLine(e Entry) bool { return e.Gross != 0 }

// hideCosts takes out of a statement everything a contract that hides the
// costs keeps from the investor: the lines that moved no revenue, and the
// fee, the share of the costs and the net of every other line and of the
// totals. The values are removed, not only left undrawn, so no screen or
// response built from the statement can show them.
func (st *Statement) hideCosts() {
	lines := st.Lines[:0]
	st.Gross, st.Fees, st.Costs, st.Net = 0, 0, 0, 0
	for _, line := range st.Lines {
		if !revenueLine(line.Entry) {
			continue
		}
		line.Entry.Fee, line.Entry.Net, line.Entry.FeeDetail = 0, 0, ""
		line.Cost, line.Net = 0, 0
		st.Gross += line.Entry.Gross
		lines = append(lines, line)
	}
	st.Lines = lines
	st.ShowCosts = false
}

// hideCosts takes the costs out of a projection: what is left is the revenue
// so far and the share it would come to.
func (p *Projection) hideCosts() {
	p.Costs = nil
	p.Fees, p.ProjectedCosts, p.EstimatedNet, p.EstimatedCostRatioPPM = 0, 0, 0, 0
	p.ShowCosts = false
}

// hideCosts takes the fees, the costs and the net out of an invoice.
func (v *InvoiceView) hideCosts() {
	v.Invoice.Fees, v.Invoice.Costs, v.Invoice.Net, v.Invoice.CostRatioPPM = 0, 0, 0, 0
	v.ShowCosts = false
}
