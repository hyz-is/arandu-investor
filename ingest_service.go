package investor

import (
	"context"
	"encoding/base64"
	"errors"
	"strings"
	"time"

	"github.com/arandu-io/framework/security"
	"github.com/arandu-io/framework/validation"
)

// The internal API's use cases: a batch of entries recorded as an
// integration's machine subject, each answered on its own, and the
// reconciliation that pages through what was recorded.

// MaxIngestBatch is how many entries one call of the internal API carries.
const MaxIngestBatch = 500

// The answers of one entry of a batch.
const (
	// IngestRecorded is an entry recorded by this call.
	IngestRecorded = "recorded"
	// IngestDuplicate is an entry whose external reference was recorded
	// before: the entry already recorded is answered, and nothing changes.
	IngestDuplicate = "duplicate"
	// IngestRejected is an entry refused, with the errors by field.
	IngestRejected = "rejected"
)

// IngestResult is the answer about one entry of a batch.
type IngestResult struct {
	// Index is the entry's position in the batch, from zero.
	Index       int
	ExternalRef string
	Status      string
	// Entry is the entry recorded, or the one recorded before, nil when
	// rejected.
	Entry *Entry
	// NextPeriod says the entry is dated in a period already closed, and is
	// counted in the next closing instead.
	NextPeriod bool
	// Errors are why it was rejected, by field.
	Errors validation.Errors
}

// RecordEntries records a batch of up to MaxIngestBatch entries sent through
// the internal API, as the integration's machine subject: each one is
// recorded, answered as a duplicate of the one recorded before with its
// external reference, or rejected with its errors, and one refused entry
// does not refuse the others. The tenant is the subject's, which the
// integration's signature resolved to.
func (s *InvestorService) RecordEntries(ctx context.Context, actor security.Subject, batch []EntryRequest) ([]IngestResult, error) {
	if len(batch) == 0 || len(batch) > MaxIngestBatch {
		return nil, validation.Errors{"entries": {message("ingest_batch", map[string]any{"max": MaxIngestBatch})}}
	}
	g, err := security.Authorize(ctx, s.policy, actor, EntriesIngest, Investor{})
	if err != nil {
		return nil, err
	}
	// The closed periods, by the products their contracts count: an entry
	// dated inside one is counted in the next closing.
	invoices, err := Invoices(s.db).Get(ctx, g)
	if err != nil {
		return nil, err
	}
	contracts, err := Contracts(s.db).Where("status", "=", string(ContractActive)).Get(ctx, g)
	if err != nil {
		return nil, err
	}
	scopes := map[string]Scope{}
	for _, c := range contracts {
		if scopes[c.RootID], err = s.scopeOfContract(ctx, g, c); err != nil {
			return nil, err
		}
	}
	closedFor := func(product string, day Day) bool {
		for _, inv := range invoices {
			if scope, ok := scopes[inv.RootID]; ok && scope.covers(product) && !day.Before(inv.PeriodStart) && day.Before(inv.PeriodEnd) {
				return true
			}
		}
		return false
	}

	out := make([]IngestResult, 0, len(batch))
	recorded, duplicates, rejected := 0, 0, 0
	for i, in := range batch {
		r := IngestResult{Index: i, ExternalRef: strings.TrimSpace(in.ExternalRef)}
		if errs := in.Validate(); errs.Any() {
			r.Status, r.Errors = IngestRejected, errs
			rejected++
			out = append(out, r)
			continue
		}
		existing, err := Entries(s.db).Where("external_ref", "=", r.ExternalRef).First(ctx, g)
		if err != nil {
			return nil, err
		}
		if existing != nil {
			r.Status, r.Entry = IngestDuplicate, existing
			duplicates++
			out = append(out, r)
			continue
		}
		entry, err := s.insertEntry(ctx, actor, g, in, SourceIngest)
		if err != nil {
			return nil, err
		}
		r.Status, r.Entry = IngestRecorded, entry
		if entry.CreatedBy != actor.ID {
			// A concurrent call recorded it first.
			r.Status = IngestDuplicate
			duplicates++
		} else {
			recorded++
		}
		r.NextPeriod = closedFor(entry.ProductID, entry.OccurredOn)
		out = append(out, r)
	}
	if err := s.record(ctx, g, actor, EventEntriesIngested, "investor_integration", strings.TrimPrefix(actor.ID, ingestSubjectPrefix), map[string]any{
		"recorded": recorded, "duplicates": duplicates, "rejected": rejected,
	}); err != nil {
		return nil, err
	}
	return out, nil
}

// ReconciliationPage is a page of the entries an integration's tenant
// recorded, in the order they were recorded, and the cursor of the next
// page, empty on the last.
type ReconciliationPage struct {
	Entries    []*Entry
	NextCursor string
}

// MaxReconciliationPage is how many entries one page of the reconciliation
// carries.
const MaxReconciliationPage = 500

// Reconcile pages, by keyset, through the entries recorded since the instant
// given, in the order they were recorded: what a sender compares against
// what it sent. The cursor is the one the previous page answered.
func (s *InvestorService) Reconcile(ctx context.Context, actor security.Subject, since time.Time, cursor string, limit int) (*ReconciliationPage, error) {
	if limit <= 0 || limit > MaxReconciliationPage {
		limit = MaxReconciliationPage
	}
	afterAt, afterID, err := decodeReconciliationCursor(cursor)
	if err != nil {
		return nil, validation.Errors{"cursor": {message("cursor")}}
	}
	g, err := security.Authorize(ctx, s.policy, actor, EntriesIngest, Investor{})
	if err != nil {
		return nil, err
	}
	q := Entries(s.db).Where("created_at", ">=", since.UTC())
	if afterID != "" {
		q = q.Where(func(w *EntryQuery) {
			w.Where("created_at", ">", afterAt).OrWhere(func(eq *EntryQuery) {
				eq.Where("created_at", "=", afterAt).Where("id", ">", afterID)
			})
		})
	}
	rows, err := q.OrderBy("created_at").OrderBy("id").Limit(limit).Get(ctx, g)
	if err != nil {
		return nil, err
	}
	page := &ReconciliationPage{Entries: rows}
	if len(rows) == limit {
		last := rows[len(rows)-1]
		page.NextCursor = encodeReconciliationCursor(last.CreatedAt, last.ID)
	}
	return page, nil
}

// errCursor is a cursor this package did not write.
var errCursor = errors.New("investor: the cursor is not one a reconciliation answered")

func encodeReconciliationCursor(at time.Time, id string) string {
	return base64.RawURLEncoding.EncodeToString([]byte(at.UTC().Format(time.RFC3339Nano) + "|" + id))
}

func decodeReconciliationCursor(cursor string) (time.Time, string, error) {
	if cursor == "" {
		return time.Time{}, "", nil
	}
	raw, err := base64.RawURLEncoding.DecodeString(cursor)
	if err != nil {
		return time.Time{}, "", errCursor
	}
	at, id, ok := strings.Cut(string(raw), "|")
	if !ok || id == "" {
		return time.Time{}, "", errCursor
	}
	t, err := time.Parse(time.RFC3339Nano, at)
	if err != nil {
		return time.Time{}, "", errCursor
	}
	return t, id, nil
}
