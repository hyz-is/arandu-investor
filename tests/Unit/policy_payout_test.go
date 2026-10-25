package unit_test

import (
	"context"
	"errors"
	"testing"

	"github.com/arandu-io/framework/security"
	wallet "github.com/hyz-is/arandu-wallet"

	investor "github.com/hyz-is/arandu-investor"
)

// newActions are the actions the payout methods, the withdrawals and the
// internal API brought.
var newActions = []security.Action{
	investor.PayoutMethodsManage, investor.PayoutMethodsView, investor.PayoutAccountsManage,
	investor.WithdrawalsOperate, investor.EntriesIngest, investor.IntegrationsManage,
}

func can(s security.Subject, a security.Action, record investor.Investor) error {
	_, err := security.Authorize(context.Background(), investor.InvestorPolicy{}, s, a, record)
	return err
}

func TestTheNewActionsAreDeniedByDefault(t *testing.T) {
	t.Parallel()
	for _, a := range newActions {
		if err := can(security.Guest("acme"), a, investor.Investor{}); !errors.Is(err, security.ErrForbidden) {
			t.Errorf("a guest was allowed %s: %v", a, err)
		}
		if err := can(signedIn(), a, row("inv-2", "acme", "somebody-else")); !errors.Is(err, security.ErrForbidden) {
			t.Errorf("a signed-in subject was allowed %s on somebody else's investor: %v", a, err)
		}
		if err := can(finance(), a, row("inv-1", "globex", "user-1")); !errors.Is(err, security.ErrForbidden) {
			t.Errorf("the admin was allowed %s on another tenant's investor: %v", a, err)
		}
	}
	for _, a := range []security.Action{investor.PayoutMethodsManage, investor.WithdrawalsOperate, investor.IntegrationsManage, investor.EntriesIngest} {
		if err := can(signedIn(), a, investor.Investor{}); !errors.Is(err, security.ErrForbidden) {
			t.Errorf("a subject who is no admin was allowed %s: %v", a, err)
		}
	}
}

func TestOnlyTheInvestorChangesTheirAccounts(t *testing.T) {
	t.Parallel()
	mine := row("inv-1", "acme", "user-1")
	if err := can(signedIn(), investor.PayoutAccountsManage, mine); err != nil {
		t.Fatalf("the investor was refused their own accounts: %v", err)
	}
	if err := can(finance(), investor.PayoutAccountsManage, mine); !errors.Is(err, security.ErrForbidden) {
		t.Fatalf("the admin changed an investor's accounts: %v", err)
	}
	if err := can(finance(), investor.ReportsView, mine); err != nil {
		t.Fatalf("the admin was refused reading them: %v", err)
	}
	if err := can(signedIn(), investor.PayoutMethodsView, mine); err != nil {
		t.Fatalf("the investor was refused the methods: %v", err)
	}
}

func TestOnlyTheAdminWhoIsTheWalletsOperatorPays(t *testing.T) {
	t.Parallel()
	if err := can(finance(), investor.WithdrawalsOperate, investor.Investor{}); !errors.Is(err, security.ErrForbidden) {
		t.Fatalf("an admin who is not the wallet's operator was allowed to pay: %v", err)
	}
	operator := finance()
	operator.Roles = append(operator.Roles, wallet.OperatorRole)
	if err := can(operator, investor.WithdrawalsOperate, row("inv-1", "acme", "user-1")); err != nil {
		t.Fatalf("the admin and operator was refused: %v", err)
	}
	walletOnly := security.Subject{ID: "op", Tenant: "acme", Roles: []string{wallet.OperatorRole}, Verified: true}
	if err := can(walletOnly, investor.WithdrawalsOperate, investor.Investor{}); !errors.Is(err, security.ErrForbidden) {
		t.Fatalf("the wallet's operator who is no admin was allowed: %v", err)
	}
}

func TestOnlyAnIntegrationsMachineSubjectIngests(t *testing.T) {
	t.Parallel()
	machine := investor.IngestSubject("int-1", "acme")
	if err := can(machine, investor.EntriesIngest, investor.Investor{}); err != nil {
		t.Fatalf("the machine subject was refused: %v", err)
	}
	for name, s := range map[string]security.Subject{
		"the admin":               finance(),
		"a person with the role":  {ID: "user-1", Tenant: "acme", Roles: []string{"investor.ingest"}, Verified: true},
		"a person named like one": {ID: "investor-integration:int-1", Tenant: "acme", Verified: true},
	} {
		if err := can(s, investor.EntriesIngest, investor.Investor{}); !errors.Is(err, security.ErrForbidden) {
			t.Errorf("%s ingested: %v", name, err)
		}
	}
	// The machine subject reads nothing.
	for _, a := range []security.Action{investor.DashboardView, investor.ReportsView, investor.PayoutAccountsManage, investor.EntriesManage} {
		if err := can(machine, a, investor.Investor{}); !errors.Is(err, security.ErrForbidden) {
			t.Errorf("the machine subject was allowed %s: %v", a, err)
		}
	}
	if !investor.IsIngestSubject(machine) || investor.IsIngestSubject(finance()) {
		t.Fatal("IsIngestSubject does not tell the machine from a person")
	}
}

func TestTheNewUseCasesRefuseBeforeReachingTheModel(t *testing.T) {
	t.Parallel()
	// The handle is nil: a use case that reached a query before the policy
	// refused would panic here instead of answering ErrForbidden.
	service := investor.NewInvestorService(nil)
	ctx := context.Background()
	guest := security.Guest("acme")
	nobody := signedIn()
	calls := map[string]func() error{
		"CreatePayoutMethod": func() error {
			_, err := service.CreatePayoutMethod(ctx, nobody, investor.PayoutMethodRequest{Slug: "pix-2", Name: "Pix", Icon: "pix"})
			return err
		},
		"PayoutMethod":   func() error { _, err := service.PayoutMethod(ctx, nobody, "m1"); return err },
		"AddPayoutField": func() error { _, err := service.AddPayoutField(ctx, nobody, "m1", field("a", "text")); return err },
		"PublishPayoutMethod": func() error {
			_, err := service.PublishPayoutMethod(ctx, nobody, "m1")
			return err
		},
		"DeactivatePayoutMethod": func() error { _, err := service.DeactivatePayoutMethod(ctx, nobody, "m1"); return err },
		"PayoutMethods":          func() error { _, err := service.PayoutMethods(ctx, guest); return err },
		"DeclarePayoutAccount": func() error {
			_, err := service.DeclarePayoutAccount(ctx, guest, "pix", map[string]string{"key": "a"})
			return err
		},
		"RemovePayoutAccount": func() error { _, err := service.RemovePayoutAccount(ctx, guest, "a1"); return err },
		"WithdrawalQueue": func() error {
			_, _, err := service.WithdrawalQueue(ctx, nobody, investor.WithdrawalQuery{})
			return err
		},
		"Withdrawal":  func() error { _, err := service.Withdrawal(ctx, nobody, "w1"); return err },
		"StartPaying": func() error { _, err := service.StartPaying(ctx, nobody, "w1"); return err },
		"PayWithdrawal": func() error {
			_, err := service.PayWithdrawal(ctx, nobody, investor.WithdrawalPayment{RequestID: "w1", ProofID: "x"}, nil)
			return err
		},
		"CancelWithdrawal": func() error { _, err := service.CancelWithdrawal(ctx, guest, "i1"); return err },
		"MovementsPage": func() error {
			_, _, _, err := service.MovementsPage(ctx, guest, "i1", investor.MovementQuery{})
			return err
		},
	}
	for name, call := range calls {
		if err := call(); !errors.Is(err, security.ErrForbidden) {
			t.Errorf("%s answered %v, want ErrForbidden before the Model", name, err)
		}
	}
}
