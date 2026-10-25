package investor

import (
	"context"
	"io"
	"regexp"
	"strings"
	"time"

	"github.com/arandu-io/framework/data"
	"github.com/arandu-io/framework/security"
	"github.com/arandu-io/framework/validation"
	wallet "github.com/hyz-is/arandu-wallet"
)

// The operator's side of the investors' withdrawals, and the investor's
// cancellation. The money moves in arandu-wallet -- held when asked for,
// captured when paid, released when rejected or cancelled -- and every step
// here asks the wallet first and writes this package's record after it.

// invoiceOfRequest finds the invoice a withdrawal request pays, after the
// caller authorized the probe, and asks the policy about its investor.
func (s *InvestorService) invoiceOfRequest(ctx context.Context, actor security.Subject, g security.Grant, requestID string, action security.Action) (*Invoice, *Investor, error) {
	inv, err := Invoices(s.db).Where("withdrawal_request_id", "=", requestID).First(ctx, g)
	if err != nil {
		return nil, nil, err
	}
	if inv == nil {
		return nil, nil, ErrNotFound
	}
	owner, err := Investors(s.db).WhereKey(inv.InvestorID).First(ctx, g)
	if err != nil {
		return nil, nil, err
	}
	if owner == nil {
		return nil, nil, ErrNotFound
	}
	if _, err := security.Authorize(ctx, s.policy, actor, action, *owner); err != nil {
		return nil, nil, err
	}
	return inv, owner, nil
}

// follow writes the wallet request's state on this package's record of it,
// creating the record of a request asked for before records existed.
func (s *InvestorService) follow(ctx context.Context, g security.Grant, req *wallet.WithdrawalRequest, inv *Invoice, owner *Investor) (*WithdrawalRecord, error) {
	rec, err := WithdrawalRecords(s.db).Where("request_id", "=", req.ID).First(ctx, g)
	if err != nil {
		return nil, err
	}
	if rec == nil {
		if rec, err = WithdrawalRecords(s.db).New(); err != nil {
			return nil, err
		}
		if rec.ID, err = data.NewID(); err != nil {
			return nil, err
		}
		rec.TenantID = data.Tenant(g)
		rec.RequestID, rec.InvoiceID, rec.InvestorID = req.ID, inv.ID, owner.ID
		rec.InvestorName, rec.InvestorDocument = owner.DisplayName(), owner.Document
		rec.AccountID, rec.Amount = req.AccountID, int64(req.Amount)
		if link, err := PayoutAccountLinks(s.db).Where("account_id", "=", req.AccountID).First(ctx, g); err != nil {
			return nil, err
		} else if link != nil {
			rec.MethodID, rec.VersionID = link.MethodID, link.VersionID
		}
		rec.RequestedBy, rec.RequestedAt = req.RequestedBy, req.RequestedAt
		rec.CreatedAt = s.now()
	}
	if rec.ProofID == "" && req.EndToEndID != "" {
		rec.ProofID = req.EndToEndID
	}
	rec.Follow(req, s.now())
	if _, err := rec.Save(ctx, g); err != nil {
		return nil, err
	}
	// A paid invoice is withdrawn in its own row too, so the investor's
	// invoices are filtered by it in the database.
	if req.Status == wallet.WithdrawalPaid && inv.Status != InvoiceWithdrawn && inv.WithdrawalRequestID == req.ID {
		inv.Status, inv.UpdatedAt = InvoiceWithdrawn, s.now()
		if _, err := inv.Save(ctx, g); err != nil {
			return nil, err
		}
	}
	return rec, nil
}

// recordWithdrawal writes the entry of an act on a withdrawal.
func (s *InvestorService) recordWithdrawal(ctx context.Context, g security.Grant, actor security.Subject, event string, req *wallet.WithdrawalRequest, extra map[string]any) error {
	properties := map[string]any{"amount": int64(req.Amount), "status": string(req.Status)}
	for k, v := range extra {
		properties[k] = v
	}
	return s.record(ctx, g, actor, event, "wallet_withdrawal_request", req.ID, properties)
}

// StartPaying is the operator taking an investor's withdrawal to pay it: the
// request goes to processing, the investor can no longer cancel it, and the
// record keeps who took it and when.
func (s *InvestorService) StartPaying(ctx context.Context, actor security.Subject, requestID string) (*wallet.WithdrawalRequest, error) {
	g, err := security.Authorize(ctx, s.policy, actor, WithdrawalsOperate, Investor{})
	if err != nil {
		return nil, err
	}
	if _, err := Invoices(s.db).Where("withdrawal_request_id", "=", requestID).First(ctx, g); err != nil {
		return nil, err
	}
	inv, owner, err := s.invoiceOfRequest(ctx, actor, g, requestID, WithdrawalsOperate)
	if err != nil {
		return nil, err
	}
	req, err := s.wallets.StartProcessing(ctx, actor, requestID)
	if err != nil {
		return nil, err
	}
	if _, err := s.follow(ctx, g, req, inv, owner); err != nil {
		return nil, err
	}
	if err := s.recordWithdrawal(ctx, g, actor, EventWithdrawalTaken, req, map[string]any{"taken_by": req.ProcessingBy}); err != nil {
		return nil, err
	}
	return req, nil
}

// WithdrawalPayment is the proof the operator gives that an investor's
// withdrawal was paid: the payment's identifier, checked against the
// ProofPattern of the method version the account was declared with, and the
// receipt beside it. A crypto payment also carries the asset sent, the
// amount of it and the reais one unit was quoted at.
type WithdrawalPayment struct {
	RequestID   string
	ProofID     string
	ReceiptName string
	ReceiptType string
	Asset       string
	AssetAmount string
	Quote       string
}

// decimalText is a positive decimal written as text: "0.00412", "352318,22".
var decimalText = regexp.MustCompile(`^[0-9]{1,18}([.,][0-9]{1,18})?$`)

// PayWithdrawal records that the operator paid an investor's withdrawal: the
// identifier is checked against the method's proof pattern and stored as it
// prescribes, the receipt is kept by arandu-wallet, the hold is captured. No
// withdrawal is paid without both.
func (s *InvestorService) PayWithdrawal(ctx context.Context, actor security.Subject, in WithdrawalPayment, receipt io.Reader) (*wallet.WithdrawalRequest, error) {
	g, err := security.Authorize(ctx, s.policy, actor, WithdrawalsOperate, Investor{})
	if err != nil {
		return nil, err
	}
	if _, err := Invoices(s.db).Where("withdrawal_request_id", "=", in.RequestID).First(ctx, g); err != nil {
		return nil, err
	}
	inv, owner, err := s.invoiceOfRequest(ctx, actor, g, in.RequestID, WithdrawalsOperate)
	if err != nil {
		return nil, err
	}
	rec, err := WithdrawalRecords(s.db).Where("request_id", "=", in.RequestID).First(ctx, g)
	if err != nil {
		return nil, err
	}
	pattern, crypto := ProofPattern{}, false
	if rec != nil && rec.VersionID != "" {
		version, err := PayoutMethodVersions(s.db).WhereKey(rec.VersionID).First(ctx, g)
		if err != nil {
			return nil, err
		}
		if version != nil {
			pattern, _ = ProofPatternOf(version.Schema.Proof)
			crypto = version.Schema.Proof == "crypto_tx"
		}
	}
	if pattern.Key == "" {
		pattern, _ = ProofPatternOf("any")
	}
	e := validation.Errors{}
	proof, ok := pattern.Normalize(in.ProofID)
	if strings.TrimSpace(in.ProofID) == "" {
		e.Add("end_to_end_id", message("required"))
	} else if !ok {
		e.Add("end_to_end_id", message("proof_invalid"))
	}
	if crypto {
		for field, value := range map[string]string{"asset_amount": in.AssetAmount, "quote": in.Quote} {
			if !decimalText.MatchString(strings.TrimSpace(value)) {
				e.Add(field, message("decimal"))
			}
		}
		validation.Required(e, "asset", strings.TrimSpace(in.Asset))
		validation.MaxLen(e, "asset", in.Asset, maxShortLen)
	}
	if e.Any() {
		return nil, e
	}
	req, err := s.wallets.PayWithdrawal(ctx, actor, wallet.PaymentInput{
		RequestID: in.RequestID, EndToEndID: proof, ReceiptName: in.ReceiptName, ReceiptType: in.ReceiptType,
	}, receipt)
	if err != nil {
		return nil, err
	}
	rec, err = s.follow(ctx, g, req, inv, owner)
	if err != nil {
		return nil, err
	}
	rec.ProofID = proof
	if crypto {
		rec.Asset = strings.TrimSpace(in.Asset)
		rec.AssetAmount = strings.ReplaceAll(strings.TrimSpace(in.AssetAmount), ",", ".")
		rec.Quote = strings.ReplaceAll(strings.TrimSpace(in.Quote), ",", ".")
	}
	if _, err := rec.Save(ctx, g); err != nil {
		return nil, err
	}
	extra := map[string]any{"end_to_end_id": proof, "receipt_name": req.ReceiptName, "receipt_sha256": req.ReceiptSHA256}
	if crypto {
		extra["asset"], extra["asset_amount"], extra["quote"] = rec.Asset, rec.AssetAmount, rec.Quote
	}
	if err := s.recordWithdrawal(ctx, g, actor, EventWithdrawalPaid, req, extra); err != nil {
		return nil, err
	}
	return req, nil
}

// PayInvestorWithdrawal records that the operator paid an investor's
// withdrawal, with the receipt.
//
// Deprecated: it is PayWithdrawal with the end-to-end identifier as the
// proof, kept for code written for earlier releases.
func (s *InvestorService) PayInvestorWithdrawal(ctx context.Context, actor security.Subject, in wallet.PaymentInput, receipt io.Reader) (*wallet.WithdrawalRequest, error) {
	g, err := security.Authorize(ctx, s.policy, actor, WithdrawalsOperate, Investor{})
	if err != nil {
		return nil, err
	}
	if _, err := Invoices(s.db).Where("withdrawal_request_id", "=", in.RequestID).First(ctx, g); err != nil {
		return nil, err
	}
	return s.PayWithdrawal(ctx, actor, WithdrawalPayment{
		RequestID: in.RequestID, ProofID: in.EndToEndID, ReceiptName: in.ReceiptName, ReceiptType: in.ReceiptType,
	}, receipt)
}

// RejectInvestorWithdrawal refuses an investor's withdrawal with the reason
// they will read. The hold is released and the invoice can be asked for
// again.
func (s *InvestorService) RejectInvestorWithdrawal(ctx context.Context, actor security.Subject, requestID, reason string) (*wallet.WithdrawalRequest, error) {
	g, err := security.Authorize(ctx, s.policy, actor, WithdrawalsOperate, Investor{})
	if err != nil {
		return nil, err
	}
	if _, err := Invoices(s.db).Where("withdrawal_request_id", "=", requestID).First(ctx, g); err != nil {
		return nil, err
	}
	inv, owner, err := s.invoiceOfRequest(ctx, actor, g, requestID, WithdrawalsOperate)
	if err != nil {
		return nil, err
	}
	req, err := s.wallets.RejectWithdrawal(ctx, actor, requestID, reason)
	if err != nil {
		return nil, err
	}
	if _, err := s.follow(ctx, g, req, inv, owner); err != nil {
		return nil, err
	}
	if err := s.recordWithdrawal(ctx, g, actor, EventWithdrawalRejected, req, map[string]any{"reason": req.RejectedReason}); err != nil {
		return nil, err
	}
	return req, nil
}

// CancelWithdrawal is the investor taking back the request for one of their
// invoices while no operator has taken it: the hold is released and the
// invoice can be asked for again. Once taken, it is refused.
func (s *InvestorService) CancelWithdrawal(ctx context.Context, actor security.Subject, invoiceID string) (*wallet.WithdrawalRequest, error) {
	g, err := security.Authorize(ctx, s.policy, actor, PayoutAccountsManage, Investor{})
	if err != nil {
		return nil, err
	}
	inv, err := Invoices(s.db).WhereKey(invoiceID).First(ctx, g)
	if err != nil {
		return nil, err
	}
	if inv == nil || inv.WithdrawalRequestID == "" {
		return nil, ErrNotFound
	}
	_, owner, err := s.invoiceOfRequest(ctx, actor, g, inv.WithdrawalRequestID, PayoutAccountsManage)
	if err != nil {
		return nil, err
	}
	rec, err := WithdrawalRecords(s.db).Where("request_id", "=", inv.WithdrawalRequestID).First(ctx, g)
	if err != nil {
		return nil, err
	}
	if rec != nil && rec.Status != wallet.WithdrawalRequested && rec.Status != wallet.WithdrawalCancelled {
		return nil, validation.Errors{"withdrawal": {message("cancel_taken")}}
	}
	req, err := s.wallets.CancelWithdrawal(ctx, actor, inv.WithdrawalRequestID)
	if err != nil {
		if rec != nil {
			return nil, validation.Errors{"withdrawal": {message("cancel_taken")}}
		}
		return nil, err
	}
	if _, err := s.follow(ctx, g, req, inv, owner); err != nil {
		return nil, err
	}
	if err := s.recordWithdrawal(ctx, g, actor, EventWithdrawalCancelled, req, nil); err != nil {
		return nil, err
	}
	return req, nil
}

// WithdrawalQuery narrows the operator's queue. Every field is optional;
// Page counts from one.
type WithdrawalQuery struct {
	// Statuses are the states shown; empty is the work to do, requested and
	// processing.
	Statuses   []wallet.WithdrawalStatus
	MethodID   string
	InvestorID string
	// From and To bound the day the withdrawal was asked for, both included.
	From, To Day
	// Search finds the investor's name or document, the request's id and
	// the payment's identifier.
	Search string
	// Newest orders the newest first; the queue's own order is the oldest
	// first, the one waiting longest at the top.
	Newest        bool
	Page, PerPage int
}

// WithdrawalQueue is a page of the operator's queue and how many withdrawals
// the whole of it holds, narrowed, searched and ordered in the database.
// Before it reads, the records of the withdrawals arandu-wallet still holds
// open, and of the latest it closed, are brought up to the wallet's state.
func (s *InvestorService) WithdrawalQueue(ctx context.Context, actor security.Subject, q WithdrawalQuery) ([]*WithdrawalRecord, int, error) {
	if !q.From.IsZero() && !q.To.IsZero() && q.To.Before(q.From) {
		return nil, 0, validation.Errors{"to": {message("not_before_from")}}
	}
	g, err := security.Authorize(ctx, s.policy, actor, WithdrawalsOperate, Investor{})
	if err != nil {
		return nil, 0, err
	}
	if _, err := WithdrawalRecords(s.db).Count(ctx, g); err != nil {
		return nil, 0, err
	}
	if err := s.syncWithdrawals(ctx, g, actor); err != nil {
		return nil, 0, err
	}
	if q.PerPage <= 0 || q.PerPage > maxLimit {
		q.PerPage = defaultLimit
	}
	if q.Page < 1 {
		q.Page = 1
	}
	statuses := q.Statuses
	if len(statuses) == 0 {
		statuses = []wallet.WithdrawalStatus{wallet.WithdrawalRequested, wallet.WithdrawalProcessing}
	}
	in := make([]any, 0, len(statuses))
	for _, st := range statuses {
		in = append(in, string(st))
	}
	filtered := func() *WithdrawalRecordQuery {
		b := WithdrawalRecords(s.db).WhereIn("status", in)
		if q.MethodID != "" {
			b = b.Where("method_id", "=", q.MethodID)
		}
		if q.InvestorID != "" {
			b = b.Where("investor_id", "=", q.InvestorID)
		}
		if !q.From.IsZero() {
			b = b.Where("requested_at", ">=", dayStart(q.From, s.location()))
		}
		if !q.To.IsZero() {
			b = b.Where("requested_at", "<", dayStart(q.To.AddDays(1), s.location()))
		}
		if term := strings.TrimSpace(q.Search); term != "" {
			like := "%" + term + "%"
			digits := digitsOf(term)
			b = b.Where(func(w *WithdrawalRecordQuery) {
				w.Where("investor_name", "like", like).OrWhere("request_id", "=", term).OrWhere("proof_id", "=", term).
					OrWhere("proof_id", "=", strings.ToUpper(term)).OrWhere("proof_id", "=", strings.ToLower(term))
				if digits != "" {
					w.OrWhere("investor_document", "like", "%"+digits+"%")
				}
			})
		}
		return b
	}
	total, err := filtered().Count(ctx, g)
	if err != nil {
		return nil, 0, err
	}
	page := filtered()
	if q.Newest {
		page = page.OrderByDesc("requested_at").OrderByDesc("id")
	} else {
		page = page.OrderBy("requested_at").OrderBy("id")
	}
	rows, err := page.Offset((q.Page-1)*q.PerPage).Limit(q.PerPage).Get(ctx, g)
	if err != nil {
		return nil, 0, err
	}
	return rows, int(total), nil
}

// dayStart is the first instant of a day in the location, in UTC.
func dayStart(d Day, loc *time.Location) time.Time {
	t := d.Time()
	return time.Date(t.Year(), t.Month(), t.Day(), 0, 0, 0, 0, loc).UTC()
}

// syncWithdrawals brings the records up to the wallet's state: the requests
// it holds open, and the latest it holds, whatever their state -- which is
// also how a request asked for before records existed gets one.
func (s *InvestorService) syncWithdrawals(ctx context.Context, g security.Grant, actor security.Subject) error {
	seen := map[string]bool{}
	var requests []*wallet.WithdrawalRequest
	for _, f := range []wallet.WithdrawalFilter{
		{Status: wallet.WithdrawalRequested, Limit: 200},
		{Status: wallet.WithdrawalProcessing, Limit: 200},
		{Limit: 200},
	} {
		page, err := s.wallets.WithdrawalRequestsOf(ctx, actor, f)
		if err != nil {
			return err
		}
		for _, r := range page {
			if !seen[r.ID] {
				seen[r.ID] = true
				requests = append(requests, r)
			}
		}
	}
	if len(requests) == 0 {
		return nil
	}
	ids := make([]any, 0, len(requests))
	for _, r := range requests {
		ids = append(ids, r.ID)
	}
	invoices, err := Invoices(s.db).WhereIn("withdrawal_request_id", ids).Get(ctx, g)
	if err != nil {
		return err
	}
	records, err := WithdrawalRecords(s.db).WhereIn("request_id", ids).Get(ctx, g)
	if err != nil {
		return err
	}
	byRequest := map[string]*Invoice{}
	for _, inv := range invoices {
		byRequest[inv.WithdrawalRequestID] = inv
	}
	known := map[string]*WithdrawalRecord{}
	for _, r := range records {
		known[r.RequestID] = r
	}
	owners := map[string]*Investor{}
	for _, r := range requests {
		inv := byRequest[r.ID]
		if inv == nil {
			continue
		}
		if rec := known[r.ID]; rec != nil && rec.Status == r.Status {
			continue
		}
		owner, ok := owners[inv.InvestorID]
		if !ok {
			if owner, err = Investors(s.db).WhereKey(inv.InvestorID).First(ctx, g); err != nil {
				return err
			}
			owners[inv.InvestorID] = owner
		}
		if owner == nil {
			continue
		}
		if _, err := s.follow(ctx, g, r, inv, owner); err != nil {
			return err
		}
	}
	return nil
}

// WithdrawalDetail is one withdrawal as the operator checks it before paying:
// the request, the invoice, the investor, the account as the version it was
// declared with draws it, and the states it went through.
type WithdrawalDetail struct {
	Record   *WithdrawalRecord
	Request  *wallet.WithdrawalRequest
	Invoice  *Invoice
	Investor *Investor
	Method   *PayoutMethod
	Version  *PayoutMethodVersion
	// Details are the account's values when the request was made, by field
	// key, read from the request's snapshot of the account.
	Details map[string]string
	// HolderName and HolderDocument are whose account it is, for the
	// operator to check against the investor's registration.
	HolderName, HolderDocument string
	// History is every state the request went through, oldest first.
	History []WithdrawalStep
}

// WithdrawalStep is one state a withdrawal went through.
type WithdrawalStep struct {
	Status wallet.WithdrawalStatus
	By     string
	At     time.Time
}

// Withdrawal answers one withdrawal for the operator.
func (s *InvestorService) Withdrawal(ctx context.Context, actor security.Subject, requestID string) (*WithdrawalDetail, error) {
	g, err := security.Authorize(ctx, s.policy, actor, WithdrawalsOperate, Investor{})
	if err != nil {
		return nil, err
	}
	if _, err := WithdrawalRecords(s.db).Where("request_id", "=", requestID).First(ctx, g); err != nil {
		return nil, err
	}
	inv, owner, err := s.invoiceOfRequest(ctx, actor, g, requestID, WithdrawalsOperate)
	if err != nil {
		return nil, err
	}
	req, err := s.requestOf(ctx, actor, owner, requestID)
	if err != nil {
		return nil, err
	}
	rec, err := s.follow(ctx, g, req, inv, owner)
	if err != nil {
		return nil, err
	}
	d := &WithdrawalDetail{Record: rec, Request: req, Invoice: inv, Investor: owner, Details: map[string]string{},
		HolderName: req.AccountSnapshot["holder_name"], HolderDocument: req.AccountSnapshot["holder_document"]}
	for k, v := range req.AccountSnapshot {
		if key, ok := strings.CutPrefix(k, "details."); ok {
			d.Details[key] = v
		}
	}
	if rec.MethodID != "" {
		if d.Method, err = PayoutMethods(s.db).WhereKey(rec.MethodID).First(ctx, g); err != nil {
			return nil, err
		}
	}
	if rec.VersionID != "" {
		if d.Version, err = PayoutMethodVersions(s.db).WhereKey(rec.VersionID).First(ctx, g); err != nil {
			return nil, err
		}
	}
	d.History = append(d.History, WithdrawalStep{Status: wallet.WithdrawalRequested, By: req.RequestedBy, At: req.RequestedAt})
	if req.ProcessingAt != nil {
		d.History = append(d.History, WithdrawalStep{Status: wallet.WithdrawalProcessing, By: req.ProcessingBy, At: *req.ProcessingAt})
	}
	if req.ClosedAt != nil {
		d.History = append(d.History, WithdrawalStep{Status: req.Status, By: req.ClosedBy, At: *req.ClosedAt})
	}
	return d, nil
}

// requestOf finds one of the investor's withdrawal requests in the wallet,
// asked as the subject, so the wallet's policy decides what it shows.
func (s *InvestorService) requestOf(ctx context.Context, actor security.Subject, owner *Investor, requestID string) (*wallet.WithdrawalRequest, error) {
	requests, err := s.wallets.WithdrawalRequestsOf(ctx, actor, wallet.WithdrawalFilter{HolderID: owner.UserID, Limit: 200})
	if err != nil {
		return nil, err
	}
	for _, r := range requests {
		if r.ID == requestID {
			return r, nil
		}
	}
	return nil, ErrNotFound
}

// InvoiceFilter narrows the investor's invoices. Page counts from one.
type InvoiceFilter struct {
	// Status is one InvoiceStatus, or "withdrawn" for the paid ones; empty
	// is all of them.
	Status InvoiceStatus
	// Year is the year the period closed in; zero is every year.
	Year          int
	Page, PerPage int
}

// InvoicePage is a page of one investor's invoices, newest period first,
// with each one's withdrawal, narrowed and counted in the database: the
// investor reads their own, the admin anybody's.
func (s *InvestorService) InvoicePage(ctx context.Context, actor security.Subject, investorID string, q InvoiceFilter) ([]InvoiceView, int, error) {
	g, err := security.Authorize(ctx, s.policy, actor, ReportsView, Investor{})
	if err != nil {
		return nil, 0, err
	}
	owner, err := Investors(s.db).WhereKey(investorID).First(ctx, g)
	if err != nil {
		return nil, 0, err
	}
	if owner == nil {
		return nil, 0, ErrNotFound
	}
	if _, err := security.Authorize(ctx, s.policy, actor, ReportsView, *owner); err != nil {
		return nil, 0, err
	}
	if q.PerPage <= 0 || q.PerPage > maxLimit {
		q.PerPage = defaultLimit
	}
	if q.Page < 1 {
		q.Page = 1
	}
	filtered := func() *InvoiceQuery {
		b := Invoices(s.db).Where("investor_id", "=", owner.ID)
		if q.Status != "" {
			b = b.Where("status", "=", string(q.Status))
		}
		if q.Year > 0 {
			b = b.Where("period_end", ">=", Day(time.Date(q.Year, 1, 1, 0, 0, 0, 0, time.UTC).Format(DayLayout))).
				Where("period_end", "<", Day(time.Date(q.Year+1, 1, 1, 0, 0, 0, 0, time.UTC).Format(DayLayout)))
		}
		return b
	}
	total, err := filtered().Count(ctx, g)
	if err != nil {
		return nil, 0, err
	}
	invoices, err := filtered().OrderByDesc("period_end").OrderBy("root_id").
		Offset((q.Page-1)*q.PerPage).Limit(q.PerPage).Get(ctx, g)
	if err != nil {
		return nil, 0, err
	}
	shown, err := s.costsShown(ctx, g, actor, owner.ID)
	if err != nil {
		return nil, 0, err
	}
	out := make([]InvoiceView, 0, len(invoices))
	for _, inv := range invoices {
		v, err := s.viewOf(ctx, actor, inv)
		if err != nil {
			return nil, 0, err
		}
		if !shown[inv.RootID] {
			v.hideCosts()
		}
		out = append(out, *v)
	}
	return out, int(total), nil
}
