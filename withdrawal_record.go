package investor

import (
	"time"

	"github.com/arandu-io/hesape/database/model"
	wallet "github.com/hyz-is/arandu-wallet"
)

// WithdrawalRecord is this package's record of one withdrawal of an invoice:
// the arandu-wallet request that holds the money, the account and the method
// version it is paid by, who took it, and the proof it was paid with. The
// wallet owns the money and its state; this row is what the queue is
// searched and filtered by in the database, what a method's version reads a
// payment's identifier with, and where a crypto payment's quote is kept.
//
// Every change of state through this package writes the wallet first and
// this row after it, in the same call. A change made through the wallet's
// own routes reaches this row the next time the request is read here.
type WithdrawalRecord struct {
	model.Model

	ID       string `db:"id"`
	TenantID string `db:"tenant_id"`

	// RequestID is the arandu-wallet withdrawal request.
	RequestID string `db:"request_id"`

	InvoiceID  string `db:"invoice_id"`
	InvestorID string `db:"investor_id"`
	// InvestorName and InvestorDocument are the investor's when the
	// withdrawal was asked for: what the operator searches the queue by.
	InvestorName     string `db:"investor_name"`
	InvestorDocument string `db:"investor_document"`

	// AccountID is the wallet's payout account; MethodID and VersionID the
	// method and the version it was declared with, which the account is
	// drawn by and the payment's identifier is checked against.
	AccountID string `db:"account_id"`
	MethodID  string `db:"method_id"`
	VersionID string `db:"version_id"`

	// Amount is centavos.
	Amount int64 `db:"amount"`

	// Status is the wallet request's, as last seen here.
	Status wallet.WithdrawalStatus `db:"status"`

	RequestedBy string     `db:"requested_by"`
	RequestedAt time.Time  `db:"requested_at"`
	TakenBy     string     `db:"taken_by"`
	TakenAt     *time.Time `db:"taken_at"`
	ClosedBy    string     `db:"closed_by"`
	ClosedAt    *time.Time `db:"closed_at"`

	// ProofID is the payment's identifier, as the method's ProofPattern
	// stores it.
	ProofID string `db:"proof_id"`
	// Reason is why it was rejected.
	Reason string `db:"reason"`

	// Asset, AssetAmount and Quote are a crypto payment's: the asset sent,
	// the amount of it, and the reais one unit was quoted at. Decimal text,
	// as typed, never a float.
	Asset       string `db:"asset"`
	AssetAmount string `db:"asset_amount"`
	Quote       string `db:"quote"`

	CreatedAt time.Time `db:"created_at"`
	UpdatedAt time.Time `db:"updated_at"`
}

const withdrawalRecordsTable = "investor_withdrawals"

var withdrawalRecordTable = model.NewTable(model.TableSpec{
	Name:      withdrawalRecordsTable,
	New:       func() model.Entity { return new(WithdrawalRecord) },
	ManualKey: true,
})

// IsOpen reports whether the withdrawal still holds its amount.
func (w WithdrawalRecord) IsOpen() bool {
	return w.Status == wallet.WithdrawalRequested || w.Status == wallet.WithdrawalProcessing
}

// Follow brings the record to the state the wallet's request is in.
func (w *WithdrawalRecord) Follow(req *wallet.WithdrawalRequest, now time.Time) {
	w.Status = req.Status
	if req.ProcessingBy != "" {
		w.TakenBy, w.TakenAt = req.ProcessingBy, req.ProcessingAt
	}
	if req.ClosedBy != "" {
		w.ClosedBy, w.ClosedAt = req.ClosedBy, req.ClosedAt
	}
	if req.RejectedReason != "" {
		w.Reason = req.RejectedReason
	}
	w.UpdatedAt = now.UTC()
}

// openWithdrawalStatuses are the states that still hold the amount.
func openWithdrawalStatuses() []any {
	return []any{string(wallet.WithdrawalRequested), string(wallet.WithdrawalProcessing)}
}
