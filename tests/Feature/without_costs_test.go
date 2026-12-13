package feature_test

import (
	"bytes"
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/arandu-io/hesape/translation"

	investor "github.com/hyz-is/arandu-investor"
)

// An application whose contracts share the net of the fees alone turns the
// costs off. These tests hold what that promises: no route, no figure, no
// column and no field of the costs, and a closing that counts none -- while
// the default keeps them, as every earlier release did.

// jsonOf asks the router for an address as a JSON client does.
func (m mounted) jsonOf(t *testing.T, method, target string, cookies ...*http.Cookie) *httptest.ResponseRecorder {
	t.Helper()
	req := httptest.NewRequest(method, target, nil)
	req.Header.Set("Accept", "application/json")
	for _, cookie := range cookies {
		req.AddCookie(cookie)
	}
	rec := httptest.NewRecorder()
	m.router.ServeHTTP(rec, req)
	return rec
}

func TestWithoutCostsTheirRoutesAreNotRegistered(t *testing.T) {
	t.Parallel()
	w := install(t)
	ana := registerPerson(t, w, "user-ana", cpfAna)
	contractOver(t, w, ana, 1500)

	costs := []struct{ method, target string }{
		{http.MethodGet, investor.DefaultPrefix + "/costs"},
		{http.MethodGet, investor.DefaultPrefix + "/admin/costs"},
		{http.MethodPost, investor.DefaultPrefix + "/admin/costs"},
		{http.MethodPost, investor.DefaultPrefix + "/admin/costs/record-1/end"},
	}

	// The default answers them: the investor reads the declared costs.
	_, on := areaOf(t, w, investor.Config{})
	if rec := on.jsonOf(t, http.MethodGet, investor.DefaultPrefix+"/costs", on.signIn(t, user("user-ana"))...); rec.Code != http.StatusOK {
		t.Fatalf("with the costs on, the investor's costs answered %d, want 200", rec.Code)
	}

	_, off := areaOf(t, w, investor.Config{WithoutCosts: true})
	for _, who := range []struct {
		name    string
		cookies []*http.Cookie
	}{{"the investor", off.signIn(t, user("user-ana"))}, {"the admin", off.signIn(t, admin())}} {
		for _, r := range costs {
			if rec := off.jsonOf(t, r.method, r.target, who.cookies...); rec.Code != http.StatusNotFound {
				t.Errorf("without costs, %s %s answered %s with %d, want 404", r.method, r.target, who.name, rec.Code)
			}
		}
	}
	// The rest of the module is still there.
	if rec := off.jsonOf(t, http.MethodGet, investor.DefaultPrefix+"/me/invoices", off.signIn(t, user("user-ana"))...); rec.Code != http.StatusOK {
		t.Fatalf("without costs, the investor's invoices answered %d, want 200", rec.Code)
	}
}

func TestWithoutCostsTheServiceDeclaresAndListsNone(t *testing.T) {
	t.Parallel()
	w := install(t)
	ctx := context.Background()
	registerPerson(t, w, "user-ana", cpfAna)
	module, _ := areaOf(t, w, investor.Config{WithoutCosts: true})
	svc := module.Service()

	if _, err := svc.CreateCost(ctx, admin(), investor.CostRequest{
		Name: "Servidor", Category: "infra", Amount: 60000, Recurrence: investor.Monthly, StartsOn: "2026-01-01", AllProducts: true,
	}); !errors.Is(err, investor.ErrCostsOff) || !errors.Is(err, investor.ErrNotFound) {
		t.Fatalf("declaring a cost with the costs off: %v, want ErrCostsOff, a not found", err)
	}
	if _, err := svc.EndCost(ctx, admin(), "record-1", "2026-12-31"); !errors.Is(err, investor.ErrCostsOff) {
		t.Fatalf("ending a cost with the costs off: %v, want ErrCostsOff", err)
	}
	if _, err := svc.AdminCosts(ctx, admin()); !errors.Is(err, investor.ErrCostsOff) {
		t.Fatalf("the admin's costs with the costs off: %v, want ErrCostsOff", err)
	}
	if _, err := svc.Costs(ctx, user("user-ana")); !errors.Is(err, investor.ErrCostsOff) {
		t.Fatalf("the investor's costs with the costs off: %v, want ErrCostsOff", err)
	}
	// The policy still speaks first: somebody with no role is refused, not
	// told whether the costs exist.
	if _, err := svc.AdminCosts(ctx, user("user-ana")); errors.Is(err, investor.ErrCostsOff) {
		t.Fatal("the costs being off was told to somebody the policy refuses")
	}
}

func TestWithoutCostsAClosingCountsNoDeclaredCost(t *testing.T) {
	t.Parallel()
	w := install(t)
	ctx := context.Background()
	ana := registerPerson(t, w, "user-ana", cpfAna)
	c := contractOver(t, w, ana, 1500)
	// A cost declared while the costs were on, which the application then
	// turned off: it counts in no period after that.
	monthlyCost(t, w, "servidores", 600000)
	record(t, w, "sale-1", investor.KindSale, "loccrm", "2026-10-05", 3000000, 30000)

	module, m := areaOf(t, w, investor.Config{WithoutCosts: true})
	svc := module.Service()

	p, err := svc.ProjectionOf(ctx, user("user-ana"), c.ID)
	if err != nil {
		t.Fatalf("the projection: %v", err)
	}
	if len(p.Costs) != 0 || p.ProjectedCosts != 0 || p.EstimatedCostRatioPPM != 0 {
		t.Fatalf("the projection without costs: %d costs, %d projected, ratio %d; want none", len(p.Costs), p.ProjectedCosts, p.EstimatedCostRatioPPM)
	}

	inv, err := svc.Close(ctx, admin(), c.ID, "2026-10-20")
	if err != nil {
		t.Fatalf("closing: %v", err)
	}
	// 15% of R$ 30.000,00 less R$ 300,00 of fees, with nothing else taken off.
	if inv.Costs != 0 || inv.CostRatioPPM != 0 || inv.Net != 2970000 || inv.Amount != 445500 {
		t.Fatalf("the invoice without costs: costs %d ratio %d net %d amount %d; want 0, 0, 2970000, 445500",
			inv.Costs, inv.CostRatioPPM, inv.Net, inv.Amount)
	}

	// No JSON answer carries a field of the costs: the statement, the
	// projection and the invoices, the investor's and the admin's.
	ana1 := m.signIn(t, user("user-ana"))
	finance := m.signIn(t, admin())
	for _, r := range []struct {
		target  string
		cookies []*http.Cookie
	}{
		{investor.DefaultPrefix + "/contracts/" + c.ID + "/statement", ana1},
		{investor.DefaultPrefix + "/contracts/" + c.ID + "/projection", ana1},
		{investor.DefaultPrefix + "/me/invoices", ana1},
		{investor.DefaultPrefix + "/admin/investors/" + ana.ID + "/invoices", finance},
	} {
		rec := m.jsonOf(t, http.MethodGet, r.target, r.cookies...)
		if rec.Code != http.StatusOK {
			t.Fatalf("GET %s answered %d, want 200", r.target, rec.Code)
		}
		if body := rec.Body.String(); strings.Contains(body, `"cost`) || strings.Contains(body, `_cost`) {
			t.Errorf("GET %s carries a field of the costs: %s", r.target, body)
		}
	}

	// The monthly report has no column of the costs, in either language.
	for _, locale := range []string{"en", "pt-BR"} {
		var book bytes.Buffer
		if err := svc.MonthlyReport(translation.WithLocale(ctx, locale), user("user-ana"), ana.ID, 2026, 10, &book); err != nil {
			t.Fatalf("the monthly report in %s: %v", locale, err)
		}
		sheets := readWorkbook(t, book.Bytes())
		for _, refused := range []string{"Custos", "Custo rateado", "Costs", "Share of costs", "Cost"} {
			if strings.Contains(sheets, ">"+refused+"<") {
				t.Errorf("the monthly report in %s has the column %q", locale, refused)
			}
		}
		if !strings.Contains(sheets, "4455.00") {
			t.Errorf("the monthly report in %s does not carry the invoice's R$ 4.455,00", locale)
		}
	}
}

func TestByDefaultTheCostsAreThere(t *testing.T) {
	t.Parallel()
	w := install(t)
	ctx := context.Background()
	ana := registerPerson(t, w, "user-ana", cpfAna)
	c := contractOver(t, w, ana, 1500)
	monthlyCost(t, w, "servidores", 600000)
	record(t, w, "sale-1", investor.KindSale, "loccrm", "2026-10-05", 3000000, 30000)

	_, m := areaOf(t, w, investor.Config{})
	inv, err := w.svc.Close(ctx, admin(), c.ID, "2026-10-20")
	if err != nil {
		t.Fatalf("closing: %v", err)
	}
	if inv.Costs != 600000 {
		t.Fatalf("the invoice with the costs on bears %d of costs, want 600000", inv.Costs)
	}
	rec := m.jsonOf(t, http.MethodGet, investor.DefaultPrefix+"/me/invoices", m.signIn(t, user("user-ana"))...)
	if !strings.Contains(rec.Body.String(), `"costs":600000`) {
		t.Fatalf("the invoices with the costs on do not carry them: %s", rec.Body.String())
	}
	var book bytes.Buffer
	if err := w.svc.MonthlyReport(translation.WithLocale(ctx, "pt-BR"), user("user-ana"), ana.ID, 2026, 10, &book); err != nil {
		t.Fatalf("the monthly report: %v", err)
	}
	if sheets := readWorkbook(t, book.Bytes()); !strings.Contains(sheets, "Custo rateado") || !strings.Contains(sheets, "Custos") {
		t.Fatal("the monthly report with the costs on has no column of the costs")
	}
}
