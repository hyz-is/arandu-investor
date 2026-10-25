package feature_test

import (
	"context"
	"io"
	"strings"
	"testing"

	"github.com/arandu-io/framework/security"
	wallet "github.com/hyz-is/arandu-wallet"

	investor "github.com/hyz-is/arandu-investor"
)

// closedInvoice registers an investor with a PIX key and a closed invoice.
func closedInvoice(t *testing.T, w world, userID, cpf string, gross int64) (*investor.Investor, *investor.Invoice, *investor.PayoutAccountView) {
	t.Helper()
	ctx := context.Background()
	inv := registerPerson(t, w, userID, cpf)
	c := contractOver(t, w, inv, 1500)
	record(t, w, "sale-"+userID, investor.KindSale, "loccrm", "2026-10-05", gross, 0)
	invoice, err := w.svc.Close(ctx, admin(), c.ID, "2026-10-20")
	if err != nil {
		t.Fatalf("closing: %v", err)
	}
	acc, err := w.svc.DeclarePayoutAccount(ctx, user(userID), investor.MethodPix, map[string]string{"key_type": "email", "key": userID + "@example.com"})
	if err != nil {
		t.Fatalf("declaring: %v", err)
	}
	return inv, invoice, acc
}

const e2e = "E00000000202610201200ABCDEFGHIJK"

func TestAWithdrawalIsTakenPaidWithItsProofAndItsReceiptIsDownloaded(t *testing.T) {
	t.Parallel()
	w := install(t)
	ctx := context.Background()
	_, invoice, _ := closedInvoice(t, w, "user-ana", cpfAna, 1000000)
	view, err := w.svc.WithdrawInvoice(ctx, user("user-ana"), invoice.ID, "")
	if err != nil {
		t.Fatalf("asking: %v", err)
	}
	id := view.Withdrawal.ID

	if _, err := w.svc.StartPaying(ctx, user("user-ana"), id); err == nil {
		t.Fatal("the investor took their own withdrawal")
	}
	if _, err := w.svc.StartPaying(ctx, admin(), id); err != nil {
		t.Fatalf("taking: %v", err)
	}
	d, err := w.svc.Withdrawal(ctx, admin(), id)
	if err != nil || d.Record.TakenBy != admin().ID || d.Record.Status != wallet.WithdrawalProcessing || len(d.History) != 2 {
		t.Fatalf("the taken withdrawal: %+v, %v", d, err)
	}
	if d.Details["key"] != "user-ana@example.com" || d.HolderDocument != "52998224725" || d.Version == nil || d.Version.Schema.Proof != "pix_e2e" {
		t.Fatalf("the detail: %+v", d)
	}
	// Taken, the investor can no longer cancel it.
	if _, err := w.svc.CancelWithdrawal(ctx, user("user-ana"), invoice.ID); err == nil {
		t.Fatal("a withdrawal being paid was cancelled")
	}
	// No identifier, or one that is not a PIX end-to-end id, pays nothing.
	_, err = w.svc.PayWithdrawal(ctx, admin(), investor.WithdrawalPayment{RequestID: id, ProofID: "E2E-1", ReceiptName: "pix.pdf", ReceiptType: "application/pdf"}, strings.NewReader("%PDF"))
	refusedOn(t, err, "end_to_end_id")
	_, err = w.svc.PayWithdrawal(ctx, admin(), investor.WithdrawalPayment{RequestID: id, ReceiptName: "pix.pdf", ReceiptType: "application/pdf"}, strings.NewReader("%PDF"))
	refusedOn(t, err, "end_to_end_id")
	// No receipt pays nothing either.
	if _, err := w.svc.PayWithdrawal(ctx, admin(), investor.WithdrawalPayment{RequestID: id, ProofID: e2e}, nil); err == nil {
		t.Fatal("a withdrawal was paid without a receipt")
	}
	paid, err := w.svc.PayWithdrawal(ctx, admin(), investor.WithdrawalPayment{RequestID: id, ProofID: strings.ToLower(e2e), ReceiptName: "pix.pdf", ReceiptType: "application/pdf"}, strings.NewReader("%PDF pago"))
	if err != nil || paid.Status != wallet.WithdrawalPaid || paid.EndToEndID != e2e {
		t.Fatalf("paying: %+v, %v", paid, err)
	}
	_, file, err := w.svc.InvoiceReceipt(ctx, user("user-ana"), invoice.ID)
	if err != nil {
		t.Fatalf("downloading: %v", err)
	}
	body, _ := io.ReadAll(file.Body)
	file.Body.Close()
	if string(body) != "%PDF pago" {
		t.Fatalf("the receipt reads %q", body)
	}
	// The queue, searched by the identifier, finds it.
	rows, total, err := w.svc.WithdrawalQueue(ctx, admin(), investor.WithdrawalQuery{Statuses: []wallet.WithdrawalStatus{wallet.WithdrawalPaid}, Search: e2e})
	if err != nil || total != 1 || rows[0].ProofID != e2e {
		t.Fatalf("searching by the identifier: %d, %v", total, err)
	}
	// The invoice reads as withdrawn, in its own row.
	page, _, err := w.svc.InvoicePage(ctx, user("user-ana"), invoice.InvestorID, investor.InvoiceFilter{Status: investor.InvoiceWithdrawn})
	if err != nil || len(page) != 1 {
		t.Fatalf("the withdrawn invoices: %d, %v", len(page), err)
	}
}

func TestARejectionReleasesTheHoldAndACancellationToo(t *testing.T) {
	t.Parallel()
	w := install(t)
	ctx := context.Background()
	_, invoice, _ := closedInvoice(t, w, "user-ana", cpfAna, 1000000)
	before := balance(t, w, "user-ana")

	view, err := w.svc.WithdrawInvoice(ctx, user("user-ana"), invoice.ID, "")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := w.svc.RejectInvestorWithdrawal(ctx, admin(), view.Withdrawal.ID, "dados divergentes"); err != nil {
		t.Fatalf("rejecting: %v", err)
	}
	views, err := w.svc.InvoiceViews(ctx, user("user-ana"), invoice.InvestorID)
	if err != nil || !views[0].Withdrawable() {
		t.Fatalf("the rejected invoice cannot be asked for again: %+v, %v", views, err)
	}
	again, err := w.svc.WithdrawInvoice(ctx, user("user-ana"), invoice.ID, "")
	if err != nil {
		t.Fatalf("asking again: %v", err)
	}
	if _, err := w.svc.CancelWithdrawal(ctx, user("user-bruno"), invoice.ID); err == nil {
		t.Fatal("somebody else cancelled Ana's withdrawal")
	}
	cancelled, err := w.svc.CancelWithdrawal(ctx, user("user-ana"), invoice.ID)
	if err != nil || cancelled.Status != wallet.WithdrawalCancelled || cancelled.ID != again.Withdrawal.ID {
		t.Fatalf("cancelling: %+v, %v", cancelled, err)
	}
	wl, err := w.wallets.FindBySlug(ctx, admin(), "user-ana", investor.WalletSlug)
	if err != nil || int64(wl.Held) != 0 || balance(t, w, "user-ana") != before {
		t.Fatalf("the wallet holds %d, balance %d (was %d): %v", wl.Held, balance(t, w, "user-ana"), before, err)
	}
	rows, total, err := w.svc.WithdrawalQueue(ctx, admin(), investor.WithdrawalQuery{Statuses: []wallet.WithdrawalStatus{wallet.WithdrawalRejected, wallet.WithdrawalCancelled}})
	if err != nil || total != 2 || len(rows) != 2 {
		t.Fatalf("the closed requests: %d, %v", total, err)
	}
}

func TestTheQueueIsFilteredSearchedAndPagedInTheDatabase(t *testing.T) {
	t.Parallel()
	w := install(t)
	ctx := context.Background()
	_, first, _ := closedInvoice(t, w, "user-ana", cpfAna, 1000000)
	bruno, second, _ := closedInvoice(t, w, "user-bruno", cpfBruno, 2000000)
	if _, err := w.svc.WithdrawInvoice(ctx, user("user-ana"), first.ID, ""); err != nil {
		t.Fatal(err)
	}
	if _, err := w.svc.WithdrawInvoice(ctx, user("user-bruno"), second.ID, ""); err != nil {
		t.Fatal(err)
	}
	if _, _, err := w.svc.WithdrawalQueue(ctx, user("user-ana"), investor.WithdrawalQuery{}); err == nil {
		t.Fatal("an investor read the queue")
	}
	// An admin who is not the wallet's operator does not either.
	if _, _, err := w.svc.WithdrawalQueue(ctx, security.Subject{ID: "finance-3", Tenant: tenant, Roles: []string{investor.AdminRole}, Verified: true}, investor.WithdrawalQuery{}); err == nil {
		t.Fatal("an admin who is not the operator read the queue")
	}
	page1, total, err := w.svc.WithdrawalQueue(ctx, admin(), investor.WithdrawalQuery{PerPage: 1, Page: 1})
	if err != nil || total != 2 || len(page1) != 1 {
		t.Fatalf("page 1: %d of %d, %v", len(page1), total, err)
	}
	page2, _, err := w.svc.WithdrawalQueue(ctx, admin(), investor.WithdrawalQuery{PerPage: 1, Page: 2})
	if err != nil || len(page2) != 1 || page2[0].InvestorID == page1[0].InvestorID {
		t.Fatalf("page 2: %+v, %v", page2, err)
	}
	if page1[0].RequestedAt.After(page2[0].RequestedAt) {
		t.Fatal("the queue is not the oldest first")
	}
	_ = bruno
	for name, q := range map[string]investor.WithdrawalQuery{
		"by name":     {Search: "Ana user-ana"},
		"by document": {Search: "529.982"},
		"by investor": {InvestorID: first.InvestorID},
	} {
		rows, total, err := w.svc.WithdrawalQueue(ctx, admin(), q)
		if err != nil || total != 1 || rows[0].InvestorID != first.InvestorID {
			t.Errorf("%s: %d, %v", name, total, err)
		}
	}
	pix := methodBySlug(t, w, investor.MethodPix)
	if _, total, _ := w.svc.WithdrawalQueue(ctx, admin(), investor.WithdrawalQuery{MethodID: pix.Method.ID}); total != 2 {
		t.Errorf("by method: %d", total)
	}
	if _, total, _ := w.svc.WithdrawalQueue(ctx, admin(), investor.WithdrawalQuery{From: "2030-01-01"}); total != 0 {
		t.Errorf("by date: %d", total)
	}
}

func TestACryptoPaymentKeepsItsQuoteAndTheAmountSent(t *testing.T) {
	t.Parallel()
	w := install(t)
	ctx := context.Background()
	ana := registerPerson(t, w, "user-ana", cpfAna)
	c := contractOver(t, w, ana, 1500)
	record(t, w, "sale-1", investor.KindSale, "loccrm", "2026-10-05", 1000000, 0)
	invoice, err := w.svc.Close(ctx, admin(), c.ID, "2026-10-20")
	if err != nil {
		t.Fatal(err)
	}
	crypto := methodBySlug(t, w, investor.MethodCrypto)
	if _, err := w.svc.PublishPayoutMethod(ctx, admin(), crypto.Method.ID); err != nil {
		t.Fatalf("publishing crypto: %v", err)
	}
	if _, err := w.svc.ActivatePayoutMethod(ctx, admin(), crypto.Method.ID); err != nil {
		t.Fatal(err)
	}
	acc, err := w.svc.DeclarePayoutAccount(ctx, user("user-ana"), investor.MethodCrypto, map[string]string{
		"network": "bitcoin", "asset": "btc", "address": "bc1qar0srrr7xfkvy5l643lydnw9re59gtzzwf5mdq"})
	if err != nil {
		t.Fatalf("declaring: %v", err)
	}
	view, err := w.svc.WithdrawInvoice(ctx, user("user-ana"), invoice.ID, acc.Account.ID)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := w.svc.StartPaying(ctx, admin(), view.Withdrawal.ID); err != nil {
		t.Fatal(err)
	}
	hash := strings.Repeat("ab", 32)
	_, err = w.svc.PayWithdrawal(ctx, admin(), investor.WithdrawalPayment{RequestID: view.Withdrawal.ID, ProofID: hash,
		ReceiptName: "tx.png", ReceiptType: "image/png"}, strings.NewReader("png"))
	refusedOn(t, err, "quote")
	if _, err := w.svc.PayWithdrawal(ctx, admin(), investor.WithdrawalPayment{RequestID: view.Withdrawal.ID, ProofID: hash,
		ReceiptName: "tx.png", ReceiptType: "image/png", Asset: "BTC", AssetAmount: "0,00042", Quote: "352318.22"}, strings.NewReader("png")); err != nil {
		t.Fatalf("paying: %v", err)
	}
	d, err := w.svc.Withdrawal(ctx, admin(), view.Withdrawal.ID)
	if err != nil || d.Record.AssetAmount != "0.00042" || d.Record.Quote != "352318.22" || d.Record.Asset != "BTC" || d.Record.ProofID != hash {
		t.Fatalf("the payment's metadata: %+v, %v", d.Record, err)
	}
}
