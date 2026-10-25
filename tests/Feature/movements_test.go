package feature_test

import (
	"context"
	"testing"

	"github.com/arandu-io/framework/security"

	investor "github.com/hyz-is/arandu-investor"
)

func TestTheInvestorsMovementsCarryNoBuyerAndNoCostWhenTheContractHidesThem(t *testing.T) {
	t.Parallel()
	w := installAt(t, day("2026-10-25"))
	ctx := context.Background()
	ana := registerPerson(t, w, "user-ana", cpfAna)
	c := contractOn(t, w, ana, 1500, investor.ShareOfGross, false, "loccrm")
	record(t, w, "mp:111 Fulano de Tal", investor.KindSale, "loccrm", "2026-10-05", 10000, 400)
	record(t, w, "tax-1", investor.KindTax, "loccrm", "2026-10-06", 0, 500)
	record(t, w, "other-product", investor.KindSale, "placaflow", "2026-10-07", 9999, 0)
	if _, err := w.svc.Close(ctx, admin(), c.ID, "2026-10-20"); err != nil {
		t.Fatal(err)
	}
	late := record(t, w, "mp:222", investor.KindRenewal, "loccrm", "2026-10-22", 20000, 800)

	rows, total, showCosts, err := w.svc.MovementsPage(ctx, user("user-ana"), ana.ID, investor.MovementQuery{})
	if err != nil {
		t.Fatal(err)
	}
	if showCosts || total != 2 || len(rows) != 2 {
		t.Fatalf("movements: %d of %d, costs %v; want the two revenue lines of loccrm", len(rows), total, showCosts)
	}
	for _, r := range rows {
		if r.Entry.ExternalRef != "" || r.Entry.Description != "" || r.Entry.Fee != 0 || r.Cost != 0 || r.Entry.PublicReference() == "" {
			t.Fatalf("a movement shows %+v", r.Entry)
		}
	}
	open, total, _, err := w.svc.MovementsPage(ctx, user("user-ana"), ana.ID, investor.MovementQuery{Period: investor.OpenPeriod})
	if err != nil || total != 1 || open[0].Entry.ID != late.ID || open[0].Invoice != nil {
		t.Fatalf("the open period: %d, %v", total, err)
	}
	found, total, _, err := w.svc.MovementsPage(ctx, user("user-ana"), ana.ID, investor.MovementQuery{Search: late.PublicReference()[:9]})
	if err != nil || total != 1 || found[0].Entry.ID != late.ID {
		t.Fatalf("searching the public reference: %d, %v", total, err)
	}
	if _, _, _, err := w.svc.MovementsPage(ctx, user("user-ana"), ana.ID, investor.MovementQuery{Kind: investor.KindTax}); err == nil {
		t.Fatal("the investor filtered by a kind the contract hides")
	}
	page, total, _, err := w.svc.MovementsPage(ctx, user("user-ana"), ana.ID, investor.MovementQuery{PerPage: 1, Page: 2})
	if err != nil || total != 2 || len(page) != 1 {
		t.Fatalf("paging: %d of %d, %v", len(page), total, err)
	}
	if _, _, _, err := w.svc.MovementsPage(ctx, user("user-bruno"), ana.ID, investor.MovementQuery{}); err == nil {
		t.Fatal("somebody else read Ana's movements")
	}
}

func TestTheInvestorsMovementsCarryTheCostsWhenTheContractShowsThem(t *testing.T) {
	t.Parallel()
	w := install(t)
	ctx := context.Background()
	ana := registerPerson(t, w, "user-ana", cpfAna)
	c := contractOver(t, w, ana, 1500)
	record(t, w, "sale-1", investor.KindSale, "loccrm", "2026-10-05", 3000000, 30000)
	record(t, w, "tax-1", investor.KindTax, "loccrm", "2026-10-06", 0, 500)
	monthlyCost(t, w, "servidores", 600000)
	if _, err := w.svc.Close(ctx, admin(), c.ID, "2026-10-20"); err != nil {
		t.Fatal(err)
	}
	rows, total, showCosts, err := w.svc.MovementsPage(ctx, user("user-ana"), ana.ID, investor.MovementQuery{})
	if err != nil || !showCosts || total != 2 {
		t.Fatalf("movements: %d, costs %v, %v", total, showCosts, err)
	}
	var sale investor.Movement
	for _, r := range rows {
		if r.Entry.Kind == investor.KindSale {
			sale = r
		}
	}
	if sale.Entry.Fee != 30000 || sale.Cost != 600000 || sale.Entry.ExternalRef != "" {
		t.Fatalf("the sale: fee %d cost %d ref %q", sale.Entry.Fee, sale.Cost, sale.Entry.ExternalRef)
	}
	taxes, total, _, err := w.svc.MovementsPage(ctx, user("user-ana"), ana.ID, investor.MovementQuery{Kind: investor.KindTax})
	if err != nil || total != 1 || taxes[0].Entry.Fee != 500 {
		t.Fatalf("the taxes: %d, %v", total, err)
	}
}

func TestTheBooksAreFilteredBySourceProductAndDayInTheDatabase(t *testing.T) {
	t.Parallel()
	w := install(t)
	ctx := context.Background()
	record(t, w, "sale-1", investor.KindSale, "loccrm", "2026-10-05", 1000, 0)
	record(t, w, "sale-2", investor.KindSale, "placaflow", "2026-10-15", 2000, 0)
	if _, err := w.svc.RecordManualEntry(ctx, admin(), investor.EntryRequest{ExternalRef: "m-1", Kind: investor.KindSale, ProductID: "loccrm",
		OccurredAt: day("2026-10-20"), Gross: 3000}); err != nil {
		t.Fatal(err)
	}
	for name, c := range map[string]struct {
		q    investor.EntriesQuery
		want int
	}{
		"manual":   {investor.EntriesQuery{Source: investor.SourceManual}, 1},
		"api":      {investor.EntriesQuery{Source: investor.SourceAPI}, 2},
		"product":  {investor.EntriesQuery{ProductID: "loccrm"}, 2},
		"from":     {investor.EntriesQuery{From: "2026-10-10"}, 2},
		"to":       {investor.EntriesQuery{To: "2026-10-10"}, 1},
		"one page": {investor.EntriesQuery{PerPage: 1, Page: 3}, 1},
	} {
		rows, total, err := w.svc.EntriesPage(ctx, admin(), c.q)
		if err != nil || len(rows) != c.want {
			t.Errorf("%s: %d rows (%d in all), %v; want %d", name, len(rows), total, err, c.want)
		}
	}
	if _, _, err := w.svc.EntriesPage(ctx, security.Subject{ID: "x", Tenant: tenant, Verified: true}, investor.EntriesQuery{}); err == nil {
		t.Fatal("somebody who is no admin read the books")
	}
}
