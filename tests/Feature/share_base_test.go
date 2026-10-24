package feature_test

import (
	"bytes"
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/arandu-io/framework/security"
	"github.com/arandu-io/framework/validation"

	investor "github.com/hyz-is/arandu-investor"
)

// The owner's example, on both bases: R$ 30.000 of sales with R$ 300 of
// gateway fees, a R$ 50 tax and R$ 6.000 a month of costs.
func sharedPeriod(t *testing.T, w world, base investor.ShareBase, showCosts bool) (*investor.Investor, *investor.Contract) {
	t.Helper()
	ana := registerPerson(t, w, "user-ana", cpfAna)
	c := contractOn(t, w, ana, 1500, base, showCosts)
	record(t, w, "sale-1", investor.KindSale, "loccrm", "2026-10-05", 3000000, 30000)
	record(t, w, "tax-1", investor.KindTax, "loccrm", "2026-10-06", 0, 5000)
	monthlyCost(t, w, "servidores", 600000)
	return ana, c
}

func TestAContractNamesTheBaseOfItsShare(t *testing.T) {
	t.Parallel()
	w := install(t)
	ctx := context.Background()
	ana := registerPerson(t, w, "user-ana", cpfAna)
	terms := contractTerms()
	terms.ShareBase = ""
	var refused validation.Errors
	if _, err := w.svc.CreateContract(ctx, admin(), ana.ID, terms, strings.NewReader("%PDF")); !errors.As(err, &refused) || len(refused.Get("share_base")) == 0 {
		t.Fatalf("a contract with no base was taken: %v", err)
	}
	terms.ShareBase = investor.ShareOfGross
	c, err := w.svc.CreateContract(ctx, admin(), ana.ID, terms, strings.NewReader("%PDF"))
	if err != nil {
		t.Fatalf("registering on the gross: %v", err)
	}
	if c.ShareBase != investor.ShareOfGross || !bool(c.ShowCosts) {
		t.Fatalf("the contract is on %s, costs shown %v", c.ShareBase, c.ShowCosts)
	}

	// A change of base is an amendment: a new version, the old one kept.
	terms.ShareBase, terms.ShowCosts = investor.ShareOfNet, false
	amended, err := w.svc.AmendContract(ctx, admin(), c.ID, terms, strings.NewReader("%PDF v2"))
	if err != nil {
		t.Fatalf("amending: %v", err)
	}
	if amended.Version != 2 || amended.ShareBase != investor.ShareOfNet || bool(amended.ShowCosts) || amended.RootID != c.ID {
		t.Fatalf("the amendment is %+v", amended)
	}
	list, err := w.svc.InvestorContracts(ctx, admin(), ana.ID)
	if err != nil {
		t.Fatal(err)
	}
	for _, r := range list {
		if r.Contract().ID == c.ID && (r.Contract().Status != investor.ContractSuperseded || r.Contract().ShareBase != investor.ShareOfGross) {
			t.Fatalf("the first version became %+v", r.Contract())
		}
	}
}

func TestAPeriodClosesOnTheGrossOrOnTheNet(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		base   investor.ShareBase
		amount int64
	}{
		// 15% of R$ 30.000.
		{investor.ShareOfGross, 450000},
		// 15% of R$ 30.000 - R$ 350 - R$ 6.000.
		{investor.ShareOfNet, 354750},
	} {
		w := install(t)
		_, c := sharedPeriod(t, w, tc.base, true)
		invoice, err := w.svc.Close(context.Background(), admin(), c.ID, "2026-10-20")
		if err != nil {
			t.Fatalf("%s: closing: %v", tc.base, err)
		}
		if invoice.Amount != tc.amount || invoice.ShareBase != tc.base {
			t.Errorf("%s: the invoice is %d on %s, want %d", tc.base, invoice.Amount, invoice.ShareBase, tc.amount)
		}
		if invoice.Gross != 3000000 || invoice.Fees != 35000 || invoice.Costs != 600000 || invoice.Net != 2365000 {
			t.Errorf("%s: the figures are gross %d fees %d costs %d net %d", tc.base, invoice.Gross, invoice.Fees, invoice.Costs, invoice.Net)
		}
		if got := balance(t, w, "user-ana"); got != tc.amount {
			t.Errorf("%s: the wallet holds %d, want %d", tc.base, got, tc.amount)
		}
	}
}

func TestTheProjectionEstimatesOnTheContractsBase(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		base   investor.ShareBase
		amount int64
	}{
		{investor.ShareOfGross, 450000},
		{investor.ShareOfNet, 354750},
	} {
		w := installAt(t, day("2026-10-10"))
		_, c := sharedPeriod(t, w, tc.base, true)
		p, err := w.svc.ProjectionOf(context.Background(), admin(), c.ID)
		if err != nil {
			t.Fatalf("%s: projecting: %v", tc.base, err)
		}
		if p.EstimatedAmount != tc.amount {
			t.Errorf("%s: the estimate is %d, want %d", tc.base, p.EstimatedAmount, tc.amount)
		}
	}
}

func TestAnInvestorWhoseContractHidesTheCostsReadsTheRevenueOnly(t *testing.T) {
	t.Parallel()
	w := installAt(t, day("2026-10-10"))
	ctx := context.Background()
	ana, c := sharedPeriod(t, w, investor.ShareOfGross, false)

	// The open period's projection.
	p, err := w.svc.ProjectionOf(ctx, user("user-ana"), c.ID)
	if err != nil {
		t.Fatalf("the projection: %v", err)
	}
	if p.ShowCosts || len(p.Costs) != 0 || p.Fees != 0 || p.ProjectedCosts != 0 || p.EstimatedNet != 0 || p.EstimatedCostRatioPPM != 0 {
		t.Fatalf("the projection shows costs: %+v", p)
	}
	if p.Gross != 3000000 || p.EstimatedAmount != 450000 {
		t.Fatalf("the projection says gross %d, share %d", p.Gross, p.EstimatedAmount)
	}

	invoice, err := w.svc.Close(ctx, admin(), c.ID, "2026-10-20")
	if err != nil {
		t.Fatalf("closing: %v", err)
	}

	// The statement: the sale, without its fee, its cost or its net; the tax
	// is not a line at all.
	st, err := w.svc.StatementOf(ctx, user("user-ana"), c.ID, investor.StatementFilter{})
	if err != nil {
		t.Fatalf("the statement: %v", err)
	}
	if st.ShowCosts || len(st.Lines) != 1 || st.Fees != 0 || st.Costs != 0 || st.Net != 0 || st.Gross != 3000000 {
		t.Fatalf("the statement is %+v", st)
	}
	if l := st.Lines[0]; l.Entry.Fee != 0 || l.Cost != 0 || l.Net != 0 || l.Entry.Kind != investor.KindSale || l.Entry.ExternalRef == "" {
		t.Fatalf("the line is %+v", l)
	}

	// The invoices.
	views, err := w.svc.InvoiceViews(ctx, user("user-ana"), ana.ID)
	if err != nil {
		t.Fatalf("the invoices: %v", err)
	}
	if len(views) != 1 || views[0].ShowCosts || views[0].Invoice.Fees != 0 || views[0].Invoice.Costs != 0 || views[0].Invoice.Net != 0 {
		t.Fatalf("the invoice shows costs: %+v", views)
	}
	if views[0].Invoice.Amount != invoice.Amount || views[0].Invoice.Gross != 3000000 {
		t.Fatalf("the invoice reads %+v", views[0].Invoice)
	}

	// The declared costs.
	if _, err := w.svc.Costs(ctx, user("user-ana")); !errors.Is(err, security.ErrForbidden) {
		t.Fatalf("the investor read the costs: %v", err)
	}

	// The monthly report.
	var monthly bytes.Buffer
	if err := w.svc.MonthlyReport(ctx, user("user-ana"), ana.ID, 2026, 10, &monthly); err != nil {
		t.Fatalf("the monthly report: %v", err)
	}
	sheets := readWorkbook(t, monthly.Bytes())
	for _, absent := range []string{"Fees", "Costs", "Net", "Fee", "Cost share", "tax-1", "sale-1", "300.00", "6000.00", "50.00"} {
		if strings.Contains(sheets, ">"+absent+"<") || strings.Contains(sheets, absent+"</") {
			t.Errorf("the investor's report says %q", absent)
		}
	}
	if !strings.Contains(sheets, "30000.00") || !strings.Contains(sheets, "4500.00") {
		t.Error("the investor's report does not carry the revenue and the share")
	}

	// The admin reads everything, on the same contract.
	adminSt, err := w.svc.StatementOf(ctx, admin(), c.ID, investor.StatementFilter{})
	if err != nil {
		t.Fatal(err)
	}
	if !adminSt.ShowCosts || len(adminSt.Lines) != 2 || adminSt.Fees != 35000 {
		t.Fatalf("the admin's statement is %+v", adminSt)
	}
	var adminReport bytes.Buffer
	if err := w.svc.MonthlyReport(ctx, admin(), ana.ID, 2026, 10, &adminReport); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(readWorkbook(t, adminReport.Bytes()), "6000.00") {
		t.Error("the admin's report does not carry the costs")
	}
	adminViews, err := w.svc.InvoiceViews(ctx, admin(), ana.ID)
	if err != nil || !adminViews[0].ShowCosts || adminViews[0].Invoice.Costs != 600000 {
		t.Fatalf("the admin's invoices: %+v, %v", adminViews, err)
	}
}

func TestAnInvestorWhoseContractShowsTheCostsReadsThem(t *testing.T) {
	t.Parallel()
	w := install(t)
	ctx := context.Background()
	ana, c := sharedPeriod(t, w, investor.ShareOfNet, true)
	if _, err := w.svc.Close(ctx, admin(), c.ID, "2026-10-20"); err != nil {
		t.Fatalf("closing: %v", err)
	}
	st, err := w.svc.StatementOf(ctx, user("user-ana"), c.ID, investor.StatementFilter{})
	if err != nil {
		t.Fatal(err)
	}
	if !st.ShowCosts || len(st.Lines) != 2 || st.Fees != 35000 || st.Costs == 0 {
		t.Fatalf("the statement is %+v", st)
	}
	costs, err := w.svc.Costs(ctx, user("user-ana"))
	if err != nil || len(costs) != 1 {
		t.Fatalf("the costs: %v, %v", costs, err)
	}
	var monthly bytes.Buffer
	if err := w.svc.MonthlyReport(ctx, user("user-ana"), ana.ID, 2026, 10, &monthly); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(readWorkbook(t, monthly.Bytes()), "6000.00") {
		t.Error("the report of a contract that shows the costs does not carry them")
	}
}
