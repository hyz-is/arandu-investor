package investor

import (
	"context"
	"errors"
	"sort"
	"strings"

	"github.com/arandu-io/framework/data"
	"github.com/arandu-io/framework/security"
	"github.com/arandu-io/framework/validation"
	"github.com/arandu-io/hesape/database"
	wallet "github.com/hyz-is/arandu-wallet"
)

// The investor's payout accounts. Each one is an arandu-wallet PayoutAccount
// declared through a payout method, always in the name and the document of
// the investor's registration, and tied here to the method and the version
// it was declared with. An account is never edited: it is replaced by
// another, or removed, and one of the investor's accounts is the default.
// Only the investor declares, replaces and removes their accounts; the admin
// reads them.

// PayoutAccountView is one account as the screens read it.
type PayoutAccountView struct {
	Account *wallet.PayoutAccount
	Link    *PayoutAccountLink
	Method  *PayoutMethod
	Version *PayoutMethodVersion
	// Label is the account's label, and MaskedLabel the same with every
	// field the version masks in lists masked: what a card draws.
	Label, MaskedLabel string
	// Default says the account is the one a withdrawal is offered first.
	Default bool
	// Open says a withdrawal is waiting to be paid into it, which keeps it
	// from being replaced or removed.
	Open bool
	// Usable says it takes new withdrawals: its link is active, its method
	// is active, and the wallet has not disabled it.
	Usable bool
	// RemoveBlocked is why it cannot be removed now, as a validation
	// message, and empty when it can.
	RemoveBlocked string
}

// Active reports whether the account is one of the investor's current
// accounts: neither replaced nor removed.
func (v PayoutAccountView) Active() bool {
	return v.Link != nil && v.Link.IsActive() && !bool(v.Account.Disabled)
}

// CanReplace reports whether the investor may replace the account now.
func (v PayoutAccountView) CanReplace() bool {
	return v.Active() && !v.Open && v.Method != nil && v.Method.IsOffered()
}

// CanRemove reports whether the investor may remove the account now.
func (v PayoutAccountView) CanRemove() bool { return v.Active() && v.RemoveBlocked == "" }

// CanBeDefault reports whether the account can become the default.
func (v PayoutAccountView) CanBeDefault() bool { return v.Usable && !v.Default }

// ownerByUser finds the investor the query names -- the one whose login user
// is the subject -- after the caller authorized the probe, and asks the
// policy about their row. The query is the caller's, written where the
// caller authorized, so the order is visible in every use case.
func (s *InvestorService) ownerByUser(ctx context.Context, g security.Grant, actor security.Subject, action security.Action, q *InvestorQuery) (*Investor, error) {
	me, err := q.First(ctx, g)
	if err != nil {
		return nil, err
	}
	if me == nil {
		return nil, ErrNotFound
	}
	if _, err := security.Authorize(ctx, s.policy, actor, action, *me); err != nil {
		return nil, err
	}
	return me, nil
}

// PayoutAccountViews lists one investor's accounts, the current ones first
// and the default at the top: the investor reads their own, the admin
// anybody's. The accounts declared before the methods existed are tied to
// the method of their kind on the way.
func (s *InvestorService) PayoutAccountViews(ctx context.Context, actor security.Subject, investorID string) ([]PayoutAccountView, error) {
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
	return s.accountViews(ctx, g, actor, owner)
}

// MyPayoutAccounts lists the accounts of the investor who is asking.
func (s *InvestorService) MyPayoutAccounts(ctx context.Context, actor security.Subject) ([]PayoutAccountView, error) {
	g, err := security.Authorize(ctx, s.policy, actor, ReportsView, Investor{})
	if err != nil {
		return nil, err
	}
	me, err := s.ownerByUser(ctx, g, actor, ReportsView, Investors(s.db).Where("user_id", "=", actor.ID))
	if err != nil {
		return nil, err
	}
	return s.accountViews(ctx, g, actor, me)
}

// accountViews reads an investor's accounts after the caller authorized.
func (s *InvestorService) accountViews(ctx context.Context, g security.Grant, actor security.Subject, owner *Investor) ([]PayoutAccountView, error) {
	if err := s.ensureMethods(ctx, g, actor); err != nil {
		return nil, err
	}
	accounts, err := s.wallets.PayoutAccountsOf(ctx, actor, owner.UserID)
	if err != nil {
		return nil, err
	}
	links, err := s.linkLegacy(ctx, g, actor, owner, accounts)
	if err != nil {
		return nil, err
	}
	methods, err := PayoutMethods(s.db).Get(ctx, g)
	if err != nil {
		return nil, err
	}
	methodByID := map[string]*PayoutMethod{}
	for _, m := range methods {
		methodByID[m.ID] = m
	}
	versions, err := PayoutMethodVersions(s.db).Where("status", "=", string(VersionPublished)).Get(ctx, g)
	if err != nil {
		return nil, err
	}
	versionByID := map[string]*PayoutMethodVersion{}
	for _, v := range versions {
		versionByID[v.ID] = v
	}
	open, err := s.openAccounts(ctx, g, actor, owner)
	if err != nil {
		return nil, err
	}
	out := make([]PayoutAccountView, 0, len(accounts))
	usable := 0
	for _, a := range accounts {
		v := PayoutAccountView{Account: a, Label: a.Label, MaskedLabel: a.Label, Open: open[a.ID]}
		if l := links[a.ID]; l != nil {
			v.Link, v.Method, v.Version = l, methodByID[l.MethodID], versionByID[l.VersionID]
			v.Default = bool(l.Default) && l.IsActive()
		}
		if v.Version != nil {
			values := map[string]string(a.Details)
			v.MaskedLabel = v.Version.Schema.MaskedLabelOf(values)
		}
		v.Usable = v.Active() && v.Method != nil && v.Method.Status == MethodActive
		if v.Usable {
			usable++
		}
		out = append(out, v)
	}
	for i := range out {
		switch {
		case !out[i].Active():
		case out[i].Open:
			out[i].RemoveBlocked = message("open_withdrawal")
		case out[i].Default && usable > 1:
			out[i].RemoveBlocked = message("default_remove")
		}
	}
	sort.SliceStable(out, func(i, j int) bool {
		if out[i].Active() != out[j].Active() {
			return out[i].Active()
		}
		return out[i].Default && !out[j].Default
	})
	return out, nil
}

// linkLegacy ties every account of the investor that has no link to the
// method whose slug is its kind, at the method's first published version --
// what the migration did for the accounts that existed when it ran -- and
// answers every link by account. The most recent account still enabled
// becomes the default of an investor who has none.
func (s *InvestorService) linkLegacy(ctx context.Context, g security.Grant, actor security.Subject, owner *Investor, accounts []*wallet.PayoutAccount) (map[string]*PayoutAccountLink, error) {
	links, err := PayoutAccountLinks(s.db).Where("investor_id", "=", owner.ID).Get(ctx, g)
	if err != nil {
		return nil, err
	}
	byAccount := map[string]*PayoutAccountLink{}
	hasDefault := false
	for _, l := range links {
		byAccount[l.AccountID] = l
		hasDefault = hasDefault || (bool(l.Default) && l.IsActive())
	}
	var missing []*wallet.PayoutAccount
	for _, a := range accounts {
		if byAccount[a.ID] == nil {
			missing = append(missing, a)
		}
	}
	if len(missing) == 0 {
		return byAccount, nil
	}
	chosen := ""
	if !hasDefault {
		var newest *wallet.PayoutAccount
		for _, a := range missing {
			if !bool(a.Disabled) && (newest == nil || a.CreatedAt.After(newest.CreatedAt)) {
				newest = a
			}
		}
		if newest != nil {
			chosen = newest.ID
		}
	}
	now := s.now()
	for _, a := range missing {
		method, err := PayoutMethods(s.db).Where("slug", "=", a.Kind).First(ctx, g)
		if err != nil {
			return nil, err
		}
		if method == nil {
			continue
		}
		version, err := PayoutMethodVersions(s.db).Where("method_id", "=", method.ID).
			Where("status", "=", string(VersionPublished)).OrderBy("version").First(ctx, g)
		if err != nil {
			return nil, err
		}
		if version == nil {
			continue
		}
		link, err := PayoutAccountLinks(s.db).New()
		if err != nil {
			return nil, err
		}
		if link.ID, err = data.NewID(); err != nil {
			return nil, err
		}
		link.TenantID = data.Tenant(g)
		link.InvestorID, link.AccountID, link.MethodID, link.VersionID = owner.ID, a.ID, method.ID, version.ID
		link.Status = LinkActive
		if bool(a.Disabled) {
			link.Status = LinkRemoved
		}
		link.Default = Flag(a.ID == chosen)
		link.CreatedBy = actor.ID
		link.CreatedAt, link.UpdatedAt = now, now
		if _, err := link.Save(ctx, g); err != nil {
			if errors.Is(err, database.ErrUniqueViolation) {
				// A concurrent reading linked it first.
				continue
			}
			return nil, err
		}
		byAccount[a.ID] = link
	}
	return byAccount, nil
}

// openAccounts are the investor's accounts a withdrawal is waiting to be paid
// into: the ones this package recorded, and the ones of requests arandu-wallet
// holds open for the investor, which covers a request asked for before the
// records existed.
func (s *InvestorService) openAccounts(ctx context.Context, g security.Grant, actor security.Subject, owner *Investor) (map[string]bool, error) {
	records, err := WithdrawalRecords(s.db).Where("investor_id", "=", owner.ID).
		WhereIn("status", openWithdrawalStatuses()).Get(ctx, g)
	if err != nil {
		return nil, err
	}
	open := map[string]bool{}
	for _, r := range records {
		open[r.AccountID] = true
	}
	for _, status := range []wallet.WithdrawalStatus{wallet.WithdrawalRequested, wallet.WithdrawalProcessing} {
		requests, err := s.wallets.WithdrawalRequestsOf(ctx, actor, wallet.WithdrawalFilter{HolderID: owner.UserID, Status: status, Limit: 200})
		if err != nil {
			return nil, err
		}
		for _, r := range requests {
			if r.HolderID == owner.UserID {
				open[r.AccountID] = true
			}
		}
	}
	return open, nil
}

// methodToDeclare is the method a new account is declared with: one that is
// offered, at its current version.
func (s *InvestorService) methodToDeclare(ctx context.Context, g security.Grant, slug string) (*PayoutMethod, *PayoutMethodVersion, error) {
	method, err := PayoutMethods(s.db).Where("slug", "=", strings.TrimSpace(slug)).First(ctx, g)
	if err != nil {
		return nil, nil, err
	}
	if method == nil || !method.IsOffered() {
		return nil, nil, validation.Errors{"method": {message("method_not_offered")}}
	}
	version, err := PayoutMethodVersions(s.db).Where("method_id", "=", method.ID).
		Where("version", "=", method.CurrentVersion).Where("status", "=", string(VersionPublished)).First(ctx, g)
	if err != nil {
		return nil, nil, err
	}
	if version == nil {
		return nil, nil, validation.Errors{"method": {message("method_not_offered")}}
	}
	return method, version, nil
}

// declare writes an account and its link after the caller authorized the
// investor and found the method: the values are the version's to accept, the
// holder is the investor's registration.
func (s *InvestorService) declare(ctx context.Context, g security.Grant, actor security.Subject, me *Investor, method *PayoutMethod, version *PayoutMethodVersion, details map[string]string, isDefault bool) (*wallet.PayoutAccount, *PayoutAccountLink, error) {
	values, errs := version.Schema.Validate(details)
	if errs.Any() {
		return nil, nil, errs
	}
	account, err := s.wallets.AddPayoutAccount(ctx, actor, wallet.PayoutAccountRequest{
		HolderID:       me.UserID,
		Kind:           method.Slug,
		Label:          version.Schema.LabelOf(values),
		Details:        wallet.Meta(values),
		HolderName:     holderName(me),
		HolderDocument: me.Document,
	})
	if err != nil {
		return nil, nil, err
	}
	link, err := PayoutAccountLinks(s.db).New()
	if err != nil {
		return nil, nil, err
	}
	if link.ID, err = data.NewID(); err != nil {
		return nil, nil, err
	}
	now := s.now()
	link.TenantID = data.Tenant(g)
	link.InvestorID, link.AccountID, link.MethodID, link.VersionID = me.ID, account.ID, method.ID, version.ID
	link.Status, link.Default = LinkActive, Flag(isDefault)
	link.CreatedBy = actor.ID
	link.CreatedAt, link.UpdatedAt = now, now
	if _, err := link.Save(ctx, g); err != nil {
		return nil, nil, err
	}
	return account, link, nil
}

// hasDefault reports whether the investor has a default account.
func (s *InvestorService) hasDefault(ctx context.Context, g security.Grant, investorID string) (bool, error) {
	n, err := PayoutAccountLinks(s.db).Where("investor_id", "=", investorID).
		Where("status", "=", string(LinkActive)).Where("is_default", "=", 1).Count(ctx, g)
	return n > 0, err
}

// DeclarePayoutAccount declares an account the investor who is asking is
// paid into, with the method named by its slug, at the method's current
// version. The values are read by that version's schema, keyed by field;
// the holder is the investor's registration, whatever a form says. The first
// account becomes the default.
func (s *InvestorService) DeclarePayoutAccount(ctx context.Context, actor security.Subject, methodSlug string, details map[string]string) (*PayoutAccountView, error) {
	g, err := security.Authorize(ctx, s.policy, actor, PayoutAccountsManage, Investor{})
	if err != nil {
		return nil, err
	}
	me, err := s.ownerByUser(ctx, g, actor, PayoutAccountsManage, Investors(s.db).Where("user_id", "=", actor.ID))
	if err != nil {
		return nil, err
	}
	if err := s.ensureMethods(ctx, g, actor); err != nil {
		return nil, err
	}
	method, version, err := s.methodToDeclare(ctx, g, methodSlug)
	if err != nil {
		return nil, err
	}
	var (
		account *wallet.PayoutAccount
		link    *PayoutAccountLink
	)
	err = database.Transaction(ctx, s.db, func(ctx context.Context) error {
		has, err := s.hasDefault(ctx, g, me.ID)
		if err != nil {
			return err
		}
		account, link, err = s.declare(ctx, g, actor, me, method, version, details, !has)
		return err
	})
	if err != nil {
		return nil, err
	}
	if err := s.record(ctx, g, actor, EventPayoutAccountAdded, "investor", me.ID, map[string]any{
		"account_id": account.ID, "kind": account.Kind, "method_version": version.Version, "label": version.Schema.MaskedLabelOf(map[string]string(account.Details)),
	}); err != nil {
		return nil, err
	}
	return &PayoutAccountView{Account: account, Link: link, Method: method, Version: version, Label: account.Label,
		MaskedLabel: version.Schema.MaskedLabelOf(map[string]string(account.Details)), Default: bool(link.Default), Usable: true}, nil
}

// accountToChange loads one of the asking investor's accounts and its link,
// after the caller authorized the investor.
func (s *InvestorService) accountToChange(ctx context.Context, g security.Grant, actor security.Subject, me *Investor, accountID string) (*PayoutAccountView, error) {
	views, err := s.accountViews(ctx, g, actor, me)
	if err != nil {
		return nil, err
	}
	for i := range views {
		if views[i].Account.ID == accountID && views[i].Link != nil {
			return &views[i], nil
		}
	}
	return nil, ErrNotFound
}

// SetDefaultPayoutAccount makes one of the asking investor's accounts the
// default: the one a withdrawal is offered first.
func (s *InvestorService) SetDefaultPayoutAccount(ctx context.Context, actor security.Subject, accountID string) (*PayoutAccountView, error) {
	g, err := security.Authorize(ctx, s.policy, actor, PayoutAccountsManage, Investor{})
	if err != nil {
		return nil, err
	}
	me, err := s.ownerByUser(ctx, g, actor, PayoutAccountsManage, Investors(s.db).Where("user_id", "=", actor.ID))
	if err != nil {
		return nil, err
	}
	view, err := s.accountToChange(ctx, g, actor, me, accountID)
	if err != nil {
		return nil, err
	}
	if !view.Usable {
		return nil, validation.Errors{"account": {message("account_inactive")}}
	}
	if view.Default {
		return view, nil
	}
	now := s.now()
	err = database.Transaction(ctx, s.db, func(ctx context.Context) error {
		if _, err := PayoutAccountLinks(s.db).Where("investor_id", "=", me.ID).Where("is_default", "=", 1).
			Update(ctx, g, map[string]any{"is_default": 0, "updated_at": now}); err != nil {
			return err
		}
		view.Link.Default, view.Link.UpdatedAt = true, now
		_, err := view.Link.Save(ctx, g)
		return err
	})
	if err != nil {
		return nil, err
	}
	view.Default = true
	if err := s.record(ctx, g, actor, EventPayoutAccountDefault, "investor", me.ID, map[string]any{"account_id": accountID}); err != nil {
		return nil, err
	}
	return view, nil
}

// ReplacePayoutAccount declares a new account of the same method, at the
// method's current version, in place of one of the asking investor's: the
// old one is disabled in the wallet and marked replaced, and the new one
// takes its place as the default when the old one was. An account a
// withdrawal is waiting on is not replaced.
func (s *InvestorService) ReplacePayoutAccount(ctx context.Context, actor security.Subject, accountID string, details map[string]string) (*PayoutAccountView, error) {
	g, err := security.Authorize(ctx, s.policy, actor, PayoutAccountsManage, Investor{})
	if err != nil {
		return nil, err
	}
	me, err := s.ownerByUser(ctx, g, actor, PayoutAccountsManage, Investors(s.db).Where("user_id", "=", actor.ID))
	if err != nil {
		return nil, err
	}
	old, err := s.accountToChange(ctx, g, actor, me, accountID)
	if err != nil {
		return nil, err
	}
	if old.Open {
		return nil, validation.Errors{"account": {message("open_withdrawal")}}
	}
	if !old.Active() || old.Method == nil {
		return nil, validation.Errors{"account": {message("account_inactive")}}
	}
	method, version, err := s.methodToDeclare(ctx, g, old.Method.Slug)
	if err != nil {
		return nil, err
	}
	var (
		account *wallet.PayoutAccount
		link    *PayoutAccountLink
	)
	err = database.Transaction(ctx, s.db, func(ctx context.Context) error {
		account, link, err = s.declare(ctx, g, actor, me, method, version, details, old.Default)
		if err != nil {
			return err
		}
		if _, err := s.wallets.DisablePayoutAccount(ctx, actor, old.Account.ID); err != nil {
			return err
		}
		old.Link.Status, old.Link.ReplacedBy, old.Link.Default, old.Link.UpdatedAt = LinkReplaced, link.ID, false, s.now()
		_, err := old.Link.Save(ctx, g)
		return err
	})
	if err != nil {
		return nil, err
	}
	if err := s.record(ctx, g, actor, EventPayoutAccountReplaced, "investor", me.ID, map[string]any{
		"account_id": account.ID, "replaces": old.Account.ID, "kind": account.Kind,
	}); err != nil {
		return nil, err
	}
	return &PayoutAccountView{Account: account, Link: link, Method: method, Version: version, Label: account.Label,
		MaskedLabel: version.Schema.MaskedLabelOf(map[string]string(account.Details)), Default: bool(link.Default), Usable: true}, nil
}

// RemovePayoutAccount removes one of the asking investor's accounts: it is
// disabled in the wallet and takes no new withdrawal, and the requests that
// used it keep their snapshot of it. An account a withdrawal is waiting on
// is not removed, and neither is the default while another account could
// take its place: the investor chooses the new default first.
func (s *InvestorService) RemovePayoutAccount(ctx context.Context, actor security.Subject, accountID string) (*PayoutAccountView, error) {
	g, err := security.Authorize(ctx, s.policy, actor, PayoutAccountsManage, Investor{})
	if err != nil {
		return nil, err
	}
	me, err := s.ownerByUser(ctx, g, actor, PayoutAccountsManage, Investors(s.db).Where("user_id", "=", actor.ID))
	if err != nil {
		return nil, err
	}
	view, err := s.accountToChange(ctx, g, actor, me, accountID)
	if err != nil {
		return nil, err
	}
	if !view.Active() {
		return nil, validation.Errors{"account": {message("account_inactive")}}
	}
	switch {
	case view.Open:
		return nil, validation.Errors{"account": {message("open_withdrawal")}}
	case view.RemoveBlocked != "":
		return nil, validation.Errors{"account": {message("default_remove")}}
	}
	err = database.Transaction(ctx, s.db, func(ctx context.Context) error {
		if _, err := s.wallets.DisablePayoutAccount(ctx, actor, view.Account.ID); err != nil {
			return err
		}
		view.Link.Status, view.Link.Default, view.Link.UpdatedAt = LinkRemoved, false, s.now()
		_, err := view.Link.Save(ctx, g)
		return err
	})
	if err != nil {
		return nil, err
	}
	view.Default, view.Usable = false, false
	if err := s.record(ctx, g, actor, EventPayoutAccountRemoved, "investor", me.ID, map[string]any{"account_id": accountID, "kind": view.Account.Kind}); err != nil {
		return nil, err
	}
	return view, nil
}
