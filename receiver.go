package investor

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/arandu-io/framework/data"
	"github.com/arandu-io/framework/validation"
	"github.com/arandu-io/hesape/auth"
	"github.com/arandu-io/hesape/webhook"
)

// The internal API's receivers, on hesape's webhook module: the signature,
// the stored call, the processing again of a call that failed, and the
// scheduled clean are the module's; what this package adds is who a call is
// from and what it records. The application puts them among its receivers:
//
//	webhooks, err := webhook.New(webhook.Config{Key: appKey, Receivers: investorModule.Receivers()}, db, guard)
//
// Both answer under Prefix + Paths.Ingest + "/{integration}", the integration
// being the id the admin's screen shows. A call is signed in the Arandu
// dialect -- X-Arandu-Timestamp, X-Arandu-Delivery-Id and X-Arandu-Signature,
// the hex HMAC-SHA256 of "timestamp.delivery-id.body" under the integration's
// secret -- and the tenant is the one whose integration's secret checked.

// The names of the receivers, which are also the names their calls are
// listed under.
const (
	ReceiverEntries        = "investor-entries"
	ReceiverReconciliation = "investor-reconciliation"
)

// MaxIngestBody is the largest body a call of the internal API carries: a
// full batch with room to spare.
const MaxIngestBody = 2 << 20

// Receivers are the internal API's two receivers: POST a batch of entries,
// and GET the reconciliation of what was recorded (?since=&cursor=).
func (m *Module) Receivers() []webhook.Receiver {
	mount := m.URLs().Ingest() + "/{integration}"
	resolve := webhook.ResolverFunc(m.resolveIntegration)
	// An unknown integration and a signature that does not check answer the
	// same 401: nothing tells a caller which integrations exist.
	refusals := webhook.Statuses{InvalidSignature: http.StatusUnauthorized, Unresolved: http.StatusUnauthorized}
	return []webhook.Receiver{
		{
			Name: ReceiverEntries, Mount: mount, Methods: []string{http.MethodPost},
			Resolve: resolve, Validator: webhook.Arandu{}, MaxBodyBytes: MaxIngestBody, Statuses: refusals,
			ProcessSync: webhook.SyncProcessorFunc(m.processEntries),
		},
		{
			Name: ReceiverReconciliation, Mount: mount + "/reconciliation", Methods: []string{http.MethodGet},
			Resolve: resolve, Validator: webhook.Arandu{}, URL: webhook.URLFull, Statuses: refusals,
			ProcessSync: webhook.SyncProcessorFunc(m.processReconciliation),
		},
	}
}

// resolveIntegration finds the integration a call is addressed to: whose it
// is, and the secrets its signature is checked against.
func (m *Module) resolveIntegration(r *http.Request) (webhook.Resolution, error) {
	id := strings.TrimSpace(r.PathValue("integration"))
	if id == "" {
		return webhook.Resolution{}, ErrNotFound
	}
	secrets, err := m.svc.signingSecrets(r.Context(), id)
	if errors.Is(err, ErrNoKey) {
		return webhook.Resolution{}, fmt.Errorf("%w: %v", webhook.ErrReceiverUnavailable, err)
	}
	if err != nil {
		return webhook.Resolution{}, err
	}
	return webhook.Resolution{Tenant: secrets.Tenant, Secret: secrets.Current, PreviousSecrets: secrets.Previous, Reference: id}, nil
}

// ingestBody is what a batch of entries is sent as.
type ingestBody struct {
	Entries []ingestEntry `json:"entries"`
}

// ingestEntry is one entry of a batch, as the README documents it.
type ingestEntry struct {
	ExternalRef string `json:"external_ref"`
	Kind        string `json:"kind"`
	ProductID   string `json:"product_id"`
	OccurredAt  string `json:"occurred_at"`
	Gross       int64  `json:"gross"`
	Fee         int64  `json:"fee"`
	FeeDetail   string `json:"fee_detail"`
	Description string `json:"description"`
}

// answer writes a processor's answer as JSON.
func answer(status int, body any) (webhook.ProcessResult, error) {
	encoded, err := json.Marshal(body)
	if err != nil {
		return webhook.ProcessResult{}, err
	}
	return webhook.ProcessResult{Status: status, Body: encoded, ContentType: "application/json"}, nil
}

// processEntries records a batch as the integration's machine subject, in
// the tenant the call was resolved to.
func (m *Module) processEntries(ctx context.Context, g auth.Grant, call *webhook.Call) (webhook.ProcessResult, error) {
	subject := IngestSubject(call.Reference, data.Tenant(g))
	var body ingestBody
	if err := json.Unmarshal([]byte(call.Payload), &body); err != nil {
		return answer(http.StatusUnprocessableEntity, map[string]any{"errors": map[string][]string{"entries": {message("form_unreadable")}}})
	}
	batch := make([]EntryRequest, 0, len(body.Entries))
	unreadable := map[int]validation.Errors{}
	for i, e := range body.Entries {
		at, err := time.Parse(time.RFC3339, strings.TrimSpace(e.OccurredAt))
		if err != nil {
			unreadable[i] = validation.Errors{"occurred_at": {message("date_time")}}
		}
		batch = append(batch, EntryRequest{
			ExternalRef: e.ExternalRef, Kind: EntryKind(e.Kind), ProductID: e.ProductID, OccurredAt: at,
			Gross: e.Gross, Fee: e.Fee, FeeDetail: e.FeeDetail, Description: e.Description,
		})
	}
	results, err := m.svc.RecordEntries(ctx, subject, batch)
	var refused validation.Errors
	if errors.As(err, &refused) {
		return answer(http.StatusUnprocessableEntity, map[string]any{"errors": refused})
	}
	if err != nil {
		return webhook.ProcessResult{}, err
	}
	items := make([]map[string]any, 0, len(results))
	counts := map[string]int{IngestRecorded: 0, IngestDuplicate: 0, IngestRejected: 0}
	for _, r := range results {
		if errs, ok := unreadable[r.Index]; ok && r.Status != IngestRejected {
			r.Status, r.Errors, r.Entry = IngestRejected, errs, nil
		} else if ok {
			for field, messages := range errs {
				r.Errors[field] = messages
			}
		}
		counts[r.Status]++
		item := map[string]any{"index": r.Index, "external_ref": r.ExternalRef, "status": r.Status}
		if r.Entry != nil {
			item["entry_id"], item["public_ref"], item["next_period"] = r.Entry.ID, r.Entry.PublicReference(), r.NextPeriod
		}
		if len(r.Errors) > 0 {
			item["errors"] = r.Errors
		}
		items = append(items, item)
	}
	return answer(http.StatusOK, map[string]any{
		"results": items, "recorded": counts[IngestRecorded], "duplicates": counts[IngestDuplicate], "rejected": counts[IngestRejected],
	})
}

// processReconciliation answers a page of the entries recorded since
// ?since=, after ?cursor=.
func (m *Module) processReconciliation(ctx context.Context, g auth.Grant, call *webhook.Call) (webhook.ProcessResult, error) {
	subject := IngestSubject(call.Reference, data.Tenant(g))
	u, err := url.Parse(call.URL)
	if err != nil {
		return answer(http.StatusUnprocessableEntity, map[string]any{"errors": map[string][]string{"since": {message("date_time")}}})
	}
	q := u.Query()
	var since time.Time
	if raw := q.Get("since"); raw != "" {
		if since, err = time.Parse(time.RFC3339, raw); err != nil {
			return answer(http.StatusUnprocessableEntity, map[string]any{"errors": map[string][]string{"since": {message("date_time")}}})
		}
	}
	page, err := m.svc.Reconcile(ctx, subject, since, q.Get("cursor"), 0)
	var refused validation.Errors
	if errors.As(err, &refused) {
		return answer(http.StatusUnprocessableEntity, map[string]any{"errors": refused})
	}
	if err != nil {
		return webhook.ProcessResult{}, err
	}
	items := make([]map[string]any, 0, len(page.Entries))
	for _, e := range page.Entries {
		items = append(items, map[string]any{
			"entry_id": e.ID, "external_ref": e.ExternalRef, "public_ref": e.PublicReference(), "kind": string(e.Kind),
			"product_id": e.ProductID, "occurred_at": e.OccurredAt.UTC().Format(time.RFC3339), "gross": e.Gross, "fee": e.Fee,
			"source": string(e.Source), "recorded_at": e.CreatedAt.UTC().Format(time.RFC3339Nano),
		})
	}
	out := map[string]any{"items": items}
	if page.NextCursor != "" {
		out["next_cursor"] = page.NextCursor
	}
	return answer(http.StatusOK, out)
}
