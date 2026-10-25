package feature_test

import (
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/arandu-io/framework/security"
	"github.com/arandu-io/framework/validation"
	wallet "github.com/hyz-is/arandu-wallet"

	investor "github.com/hyz-is/arandu-investor"
)

// methodBySlug finds a method in the admin's list.
func methodBySlug(t *testing.T, w world, slug string) investor.PayoutMethodView {
	t.Helper()
	views, err := w.svc.PayoutMethods(context.Background(), admin())
	if err != nil {
		t.Fatalf("listing the methods: %v", err)
	}
	for _, v := range views {
		if v.Method.Slug == slug {
			return v
		}
	}
	t.Fatalf("no method %s among %d", slug, len(views))
	return investor.PayoutMethodView{}
}

func refusedOn(t *testing.T, err error, field string) {
	t.Helper()
	var errs validation.Errors
	if !errors.As(err, &errs) || len(errs.Get(field)) == 0 {
		t.Fatalf("want a refusal on %s, got %v", field, err)
	}
}

func TestEveryTenantStartsWithPixAndTedActiveAndCryptoAsADraft(t *testing.T) {
	t.Parallel()
	w := install(t)
	ctx := context.Background()
	registerPerson(t, w, "user-ana", cpfAna)

	pix, ted, crypto := methodBySlug(t, w, investor.MethodPix), methodBySlug(t, w, investor.MethodTED), methodBySlug(t, w, investor.MethodCrypto)
	if !pix.Method.IsOffered() || !ted.Method.IsOffered() || crypto.Method.Status != investor.MethodDraft || crypto.Current != nil {
		t.Fatalf("pix %s, ted %s, crypto %s", pix.Method.Status, ted.Method.Status, crypto.Method.Status)
	}
	views, _ := w.svc.PayoutMethods(ctx, admin())
	for _, v := range views {
		if strings.EqualFold(v.Method.Slug, "doc") {
			t.Fatal("DOC was seeded")
		}
	}
	// The investor is offered the active ones only.
	mine, err := w.svc.PayoutMethods(ctx, user("user-ana"))
	if err != nil {
		t.Fatal(err)
	}
	for _, v := range mine {
		if v.Method.Slug == investor.MethodCrypto {
			t.Fatal("the investor was offered a draft")
		}
	}
	if len(mine) != 2 {
		t.Fatalf("the investor sees %d methods", len(mine))
	}
	// Somebody who is no investor sees none.
	if _, err := w.svc.PayoutMethods(ctx, user("user-bruno")); !errors.Is(err, investor.ErrNotFound) {
		t.Fatalf("somebody who is no investor read the methods: %v", err)
	}
}

func TestTheAdminBuildsAMethodPublishesItAndOffersIt(t *testing.T) {
	t.Parallel()
	w := install(t)
	ctx := context.Background()
	registerPerson(t, w, "user-ana", cpfAna)

	if _, err := w.svc.CreatePayoutMethod(ctx, user("user-ana"), investor.PayoutMethodRequest{Slug: "wise", Name: "Wise", Icon: "wallet"}); !errors.Is(err, security.ErrForbidden) {
		t.Fatalf("an investor created a method: %v", err)
	}
	if _, err := w.svc.CreatePayoutMethod(ctx, admin(), investor.PayoutMethodRequest{Slug: "pix", Name: "Pix 2", Icon: "pix"}); err == nil {
		t.Fatal("a second method took the slug pix")
	}
	m, err := w.svc.CreatePayoutMethod(ctx, admin(), investor.PayoutMethodRequest{Slug: "wise", Name: "Wise", Icon: "wallet"})
	if err != nil {
		t.Fatalf("creating: %v", err)
	}
	// Publishing an empty draft is refused.
	if _, err := w.svc.PublishPayoutMethod(ctx, admin(), m.ID); err == nil {
		t.Fatal("an empty draft was published")
	}
	// A field the catalogue does not have, or a key in the wrong case, is refused.
	_, err = w.svc.AddPayoutField(ctx, admin(), m.ID, investor.Field{Key: "Email", Type: "email", Label: "E-mail"})
	refusedOn(t, err, "key")
	_, err = w.svc.AddPayoutField(ctx, admin(), m.ID, investor.Field{Key: "address", Type: "crypto_address", Label: "Endereço"})
	refusedOn(t, err, "type")
	for _, f := range []investor.Field{
		{Key: "currency", Type: "select", Label: "Moeda", Required: true, Options: []investor.FieldOption{{Value: "usd", Label: "Dólar"}, {Value: "eur", Label: "Euro"}}},
		{Key: "email", Type: "email", Label: "E-mail da conta", Required: true, MaskedInLists: true, Copyable: true},
		{Key: "iban", Type: "pattern", Label: "IBAN", Required: true, Validator: investor.Validator{Pattern: `[A-Z]{2}[0-9]{2}[A-Z0-9]{10,30}`},
			VisibleWhen: &investor.VisibleWhen{Field: "currency", In: []string{"eur"}}},
	} {
		if _, err := w.svc.AddPayoutField(ctx, admin(), m.ID, f); err != nil {
			t.Fatalf("adding %s: %v", f.Key, err)
		}
	}
	if _, err := w.svc.MovePayoutField(ctx, admin(), m.ID, "email", "up"); err != nil {
		t.Fatalf("moving: %v", err)
	}
	if _, err := w.svc.SetPayoutRules(ctx, admin(), m.ID, investor.PayoutRules{Proof: "any", LabelPrefix: "Wise ", LabelFields: []string{"email"}, HolderMustMatch: true}); err != nil {
		t.Fatalf("the rules: %v", err)
	}
	preview, err := w.svc.PreviewPublication(ctx, admin(), m.ID)
	if err != nil || len(preview.Problems) != 0 || len(preview.Changes) != 3 {
		t.Fatalf("the preview: %+v, %v", preview, err)
	}
	if _, err := w.svc.ActivatePayoutMethod(ctx, admin(), m.ID); err == nil {
		t.Fatal("a method with no published version was offered")
	}
	v1, err := w.svc.PublishPayoutMethod(ctx, admin(), m.ID)
	if err != nil || v1.Version != 1 || v1.Schema.Fields[0].Key != "email" {
		t.Fatalf("publishing: %+v, %v", v1, err)
	}
	if _, err := w.svc.ActivatePayoutMethod(ctx, admin(), m.ID); err != nil {
		t.Fatalf("offering: %v", err)
	}

	// The investor declares an account against v1.
	acc, err := w.svc.DeclarePayoutAccount(ctx, user("user-ana"), "wise", map[string]string{"currency": "usd", "email": "Ana@Example.com"})
	if err != nil {
		t.Fatalf("declaring: %v", err)
	}
	if acc.Account.Kind != "wise" || acc.Account.Details["email"] != "ana@example.com" || acc.Account.Label != "Wise ana@example.com" || !acc.Default {
		t.Fatalf("the account is %+v", acc.Account)
	}
	if _, ok := acc.Account.Details["iban"]; ok {
		t.Fatal("a field not visible was stored")
	}

	// A new draft changes a label; v1 stays as it was, and so does the account.
	if _, err := w.svc.UpdatePayoutField(ctx, admin(), m.ID, "email", investor.Field{Type: "email", Label: "E-mail Wise", Required: true}); err != nil {
		t.Fatalf("changing the field: %v", err)
	}
	preview, err = w.svc.PreviewPublication(ctx, admin(), m.ID)
	if err != nil || preview.Accounts != 1 || preview.Investors != 1 || len(preview.Changes) != 1 || preview.Changes[0].Kind != "changed" {
		t.Fatalf("the second preview: %+v, %v", preview, err)
	}
	v2, err := w.svc.PublishPayoutMethod(ctx, admin(), m.ID)
	if err != nil || v2.Version != 2 {
		t.Fatalf("publishing v2: %v, %v", v2, err)
	}
	view, err := w.svc.PayoutMethod(ctx, admin(), m.ID)
	if err != nil || len(view.Versions) != 2 || view.Versions[1].Schema.Fields[0].Label != "E-mail da conta" {
		t.Fatalf("the versions: %+v, %v", view, err)
	}
	accounts, err := w.svc.MyPayoutAccounts(ctx, user("user-ana"))
	if err != nil || len(accounts) != 1 || accounts[0].Version.Version != 1 {
		t.Fatalf("the account's version: %+v, %v", accounts, err)
	}
}

func TestAnInvestorsAccountsAreDeclaredReplacedAndRemovedWithTheirLocks(t *testing.T) {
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

	// A key outside the schema, or a required one missing, is refused.
	_, err = w.svc.DeclarePayoutAccount(ctx, user("user-ana"), investor.MethodPix, map[string]string{"key_type": "email", "key": "ana@example.com", "holder": "Outro"})
	refusedOn(t, err, "detail_holder")
	_, err = w.svc.DeclarePayoutAccount(ctx, user("user-ana"), investor.MethodPix, map[string]string{"key_type": "email"})
	refusedOn(t, err, "detail_key")
	_, err = w.svc.DeclarePayoutAccount(ctx, user("user-ana"), investor.MethodCrypto, map[string]string{"network": "bitcoin"})
	refusedOn(t, err, "method")
	// The admin does not declare an account for the investor.
	if _, err := w.svc.DeclarePayoutAccount(ctx, admin(), investor.MethodPix, map[string]string{"key_type": "email", "key": "x@example.com"}); err == nil {
		t.Fatal("the admin declared an account")
	}

	pix, err := w.svc.DeclarePayoutAccount(ctx, user("user-ana"), investor.MethodPix, map[string]string{"key_type": "email", "key": "ana@example.com"})
	if err != nil || !pix.Default || pix.Account.HolderDocument != ana.Document {
		t.Fatalf("the first account: %+v, %v", pix, err)
	}
	ted, err := w.svc.DeclarePayoutAccount(ctx, user("user-ana"), investor.MethodTED, map[string]string{
		"bank": "341", "branch": "0001", "account_number": "12345-6", "account_type": "checking"})
	if err != nil || ted.Default {
		t.Fatalf("the second account: %+v, %v", ted, err)
	}
	// The default cannot be removed while another account could take its place.
	_, err = w.svc.RemovePayoutAccount(ctx, user("user-ana"), pix.Account.ID)
	refusedOn(t, err, "account")
	if _, err := w.svc.SetDefaultPayoutAccount(ctx, user("user-ana"), ted.Account.ID); err != nil {
		t.Fatalf("choosing the default: %v", err)
	}

	// A withdrawal with no account named goes to the default.
	view, err := w.svc.WithdrawInvoice(ctx, user("user-ana"), invoice.ID, "")
	if err != nil || view.Withdrawal.AccountID != ted.Account.ID {
		t.Fatalf("the withdrawal: %+v, %v", view, err)
	}
	// An account a withdrawal waits on is neither replaced nor removed, and
	// its method is not deactivated.
	_, err = w.svc.ReplacePayoutAccount(ctx, user("user-ana"), ted.Account.ID, map[string]string{
		"bank": "001", "branch": "0002", "account_number": "1-0", "account_type": "savings"})
	refusedOn(t, err, "account")
	_, err = w.svc.RemovePayoutAccount(ctx, user("user-ana"), ted.Account.ID)
	refusedOn(t, err, "account")
	tedMethod := methodBySlug(t, w, investor.MethodTED)
	impact, err := w.svc.PayoutMethodImpact(ctx, admin(), tedMethod.Method.ID)
	if err != nil || impact.OpenWithdrawals != 1 || impact.Accounts != 1 {
		t.Fatalf("the impact: %+v, %v", impact, err)
	}
	_, err = w.svc.DeactivatePayoutMethod(ctx, admin(), tedMethod.Method.ID)
	refusedOn(t, err, "status")

	// Cancelled, the withdrawal frees the account.
	if _, err := w.svc.CancelWithdrawal(ctx, user("user-ana"), invoice.ID); err != nil {
		t.Fatalf("cancelling: %v", err)
	}
	replaced, err := w.svc.ReplacePayoutAccount(ctx, user("user-ana"), ted.Account.ID, map[string]string{
		"bank": "001", "branch": "0002", "account_number": "1-0", "account_type": "savings"})
	if err != nil || !replaced.Default {
		t.Fatalf("replacing: %+v, %v", replaced, err)
	}
	accounts, err := w.svc.MyPayoutAccounts(ctx, user("user-ana"))
	if err != nil {
		t.Fatal(err)
	}
	active := 0
	for _, a := range accounts {
		if a.Active() {
			active++
		}
		if a.Account.ID == ted.Account.ID && (a.Active() || a.Link.Status != investor.LinkReplaced || !bool(a.Account.Disabled)) {
			t.Fatalf("the replaced account is %+v", a.Link)
		}
	}
	if active != 2 {
		t.Fatalf("%d accounts are active, want 2", active)
	}
	if _, err := w.svc.RemovePayoutAccount(ctx, user("user-ana"), pix.Account.ID); err != nil {
		t.Fatalf("removing the PIX key: %v", err)
	}

	// A deactivated method's account takes no new withdrawal.
	if _, err := w.svc.DeactivatePayoutMethod(ctx, admin(), tedMethod.Method.ID); err != nil {
		t.Fatalf("deactivating: %v", err)
	}
	_, err = w.svc.WithdrawInvoice(ctx, user("user-ana"), invoice.ID, replaced.Account.ID)
	refusedOn(t, err, "account_id")

	// Somebody else reads none of it; the admin reads it.
	if _, err := w.svc.PayoutAccountViews(ctx, user("user-bruno"), ana.ID); !errors.Is(err, security.ErrForbidden) {
		t.Fatalf("somebody else read Ana's accounts: %v", err)
	}
	if list, err := w.svc.PayoutAccountViews(ctx, admin(), ana.ID); err != nil || len(list) != 3 {
		t.Fatalf("the admin read %d accounts, %v", len(list), err)
	}
}

func TestTheLegacyRoutesStillDeclareThroughTheMethods(t *testing.T) {
	t.Parallel()
	w := install(t)
	ctx := context.Background()
	registerPerson(t, w, "user-ana", cpfAna)
	if _, err := w.svc.AddPixAccount(ctx, user("user-ana"), "bitcoin", "x"); err == nil {
		t.Fatal("a PIX key of an unknown kind was taken")
	} else {
		refusedOn(t, err, "pix_key_type")
	}
	account, err := w.svc.AddPixAccount(ctx, user("user-ana"), "email", "ana@example.com")
	if err != nil || account.Label != "PIX ana@example.com" || account.Kind != investor.PayoutPix {
		t.Fatalf("the PIX key: %+v, %v", account, err)
	}
	bank, err := w.svc.AddBankAccount(ctx, user("user-ana"), investor.BankAccountRequest{Bank: "341", Branch: "0001", Number: "12345-6", Type: "checking"})
	if err != nil || bank.Label != "341 · 0001 · 12345-6" || bank.Kind != investor.PayoutBank {
		t.Fatalf("the bank account: %+v, %v", bank, err)
	}
	accounts, err := w.svc.MyPayoutAccounts(ctx, user("user-ana"))
	if err != nil || len(accounts) != 2 || accounts[0].Account.ID != account.ID || !accounts[0].Default {
		t.Fatalf("the accounts: %+v, %v", accounts, err)
	}
	if accounts[0].MaskedLabel == accounts[0].Label {
		t.Fatalf("the card does not mask the key: %q", accounts[0].MaskedLabel)
	}
}

func TestTheAccountsDeclaredBeforeTheMethodsAreLinkedByTheMigration(t *testing.T) {
	t.Parallel()
	u := upgradeFrom(t, "20261024_0010_add_investor_entry_public_ref")
	ctx := context.Background()
	u.exec(t, `INSERT INTO investors (id, tenant_id, user_id, person_kind, document, name, email, status, created_at, updated_at)
		VALUES ('inv-1', ?, 'user-ana', 'person', '52998224725', 'Ana', 'ana@example.com', 'active', '2026-10-01', '2026-10-01')`, tenant)
	for _, a := range []struct{ id, kind, at string }{{"acc-1", "pix", "2026-10-01 10:00:00"}, {"acc-2", "bank", "2026-10-02 10:00:00"}, {"acc-3", "other", "2026-10-03 10:00:00"}} {
		u.exec(t, `INSERT INTO wallet_payout_accounts (id, tenant_id, holder_id, kind, label, details, holder_name, holder_document, disabled, created_at, updated_at)
			VALUES (?, ?, 'user-ana', ?, 'L', '{"key":"x"}', 'Ana', '52998224725', 0, ?, ?)`, a.id, tenant, a.kind, a.at, a.at)
	}
	u.finish(t)
	// Again: nothing changes.
	for _, m := range u.pending {
		if m.GetName() == "20261024_0012_seed_investor_payout_methods" {
			if err := m.Up(ctx, u.conn); err != nil {
				t.Fatal(err)
			}
		}
	}
	var methods, links, defaults int
	_ = u.sql.QueryRow(`SELECT COUNT(*) FROM investor_payout_methods WHERE tenant_id = ?`, tenant).Scan(&methods)
	_ = u.sql.QueryRow(`SELECT COUNT(*) FROM investor_payout_account_links WHERE tenant_id = ?`, tenant).Scan(&links)
	_ = u.sql.QueryRow(`SELECT COUNT(*) FROM investor_payout_account_links WHERE tenant_id = ? AND is_default = 1 AND account_id = 'acc-2'`, tenant).Scan(&defaults)
	if methods != 3 || links != 2 || defaults != 1 {
		t.Fatalf("methods %d, links %d, default on the latest %d; want 3, 2 (pix and bank) and 1", methods, links, defaults)
	}
	var kind, version string
	if err := u.sql.QueryRow(`SELECT m.slug, v.version FROM investor_payout_account_links l JOIN investor_payout_methods m ON m.id = l.method_id
		JOIN investor_payout_method_versions v ON v.id = l.version_id WHERE l.account_id = 'acc-2'`).Scan(&kind, &version); err != nil {
		t.Fatal(err)
	}
	if kind != investor.MethodTED || version != "1" {
		t.Fatalf("the bank account is linked to %s v%s", kind, version)
	}
	var walletRows int
	_ = u.sql.QueryRow(`SELECT COUNT(*) FROM wallet_payout_accounts WHERE disabled = 0`).Scan(&walletRows)
	if walletRows != 3 {
		t.Fatalf("the migration changed the wallet's rows: %d enabled", walletRows)
	}
}

// keep the imports used by the helpers above.
var _ = wallet.WithdrawalPaid
