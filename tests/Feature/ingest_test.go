package feature_test

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/arandu-io/framework/security"
	"github.com/arandu-io/hesape/database"
	hhttp "github.com/arandu-io/hesape/http"
	"github.com/arandu-io/hesape/webhook"

	investor "github.com/hyz-is/arandu-investor"
)

// ingestServer is the application's router with hesape's webhook module
// holding the investor package's receivers, over the world's database.
func ingestServer(t *testing.T, w world) (*httptest.Server, *webhook.Module) {
	t.Helper()
	hooks, err := webhook.New(webhook.Config{Key: []byte(appKey), Receivers: w.module.Receivers()}, w.db, nil)
	if err != nil {
		t.Fatalf("building the webhook module: %v", err)
	}
	conn := database.ForMigrations(w.conn)
	for _, m := range hooks.Migrations() {
		if err := m.Up(context.Background(), conn); err != nil {
			t.Fatalf("applying %s: %v", m.GetName(), err)
		}
	}
	w.module.UseCalls(hooks.CallService())
	mux := http.NewServeMux()
	for _, action := range hooks.HTTPActions() {
		action := action
		mux.HandleFunc(action.Method+" "+action.Path, func(rw http.ResponseWriter, r *http.Request) {
			ctx := hhttp.NewContext(rw, r, nil, nil)
			if err := action.Action(ctx); err != nil {
				status := http.StatusInternalServerError
				if s, ok := err.(interface{ HTTPStatus() int }); ok {
					status = s.HTTPStatus()
				}
				rw.WriteHeader(status)
			}
		})
	}
	srv := httptest.NewServer(mux)
	t.Cleanup(srv.Close)
	return srv, hooks
}

var deliveries int

// signed sends a call signed in the Arandu dialect with the secret.
func signed(t *testing.T, method, url, secret string, body []byte) (*http.Response, map[string]any) {
	t.Helper()
	deliveries++
	ts := strconv.FormatInt(time.Now().Unix(), 10)
	id := fmt.Sprintf("dlv-%d-%d", time.Now().UnixNano(), deliveries)
	req, _ := http.NewRequest(method, url, bytes.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("X-Arandu-Timestamp", ts)
	req.Header.Set("X-Arandu-Delivery-Id", id)
	req.Header.Set("X-Arandu-Signature", webhook.Sign([]byte(secret), ts, id, body))
	res, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatalf("calling: %v", err)
	}
	defer res.Body.Close()
	var out map[string]any
	_ = json.NewDecoder(res.Body).Decode(&out)
	return res, out
}

func batchOf(entries ...map[string]any) []byte {
	body, _ := json.Marshal(map[string]any{"entries": entries, "tenant_id": "globex"})
	return body
}

func sale(ref, on string, gross int64) map[string]any {
	return map[string]any{"external_ref": ref, "kind": "sale", "product_id": "loccrm", "occurred_at": on + "T12:00:00-03:00", "gross": gross, "fee": 100, "fee_detail": "gateway"}
}

func TestTheInternalAPIRecordsASignedBatchInTheIntegrationsTenant(t *testing.T) {
	t.Parallel()
	w := installWith(t, func(c *investor.Config) { c.Key = []byte(appKey) })
	ctx := context.Background()
	srv, _ := ingestServer(t, w)
	ana := registerPerson(t, w, "user-ana", cpfAna)
	c := contractOver(t, w, ana, 1500, "loccrm")
	record(t, w, "sale-1", investor.KindSale, "loccrm", "2026-10-05", 1000, 0)
	if _, err := w.svc.Close(ctx, admin(), c.ID, "2026-10-20"); err != nil {
		t.Fatal(err)
	}

	if _, _, err := w.svc.CreateIntegration(ctx, user("user-ana"), investor.IntegrationRequest{Name: "OdA"}); err == nil {
		t.Fatal("an investor created an integration")
	}
	integration, secret, err := w.svc.CreateIntegration(ctx, admin(), investor.IntegrationRequest{Name: "api.olhodeaguia.com"})
	if err != nil || len(secret) < 40 || strings.Contains(integration.Secret, secret) {
		t.Fatalf("creating: %v; the secret is sealed at rest: %v", err, !strings.Contains(integration.Secret, secret))
	}
	url := srv.URL + w.module.URLs().Ingest() + "/" + integration.ID

	// A wrong signature, or an integration that does not exist, is 401.
	if res, _ := signed(t, http.MethodPost, url, "not-the-secret", batchOf(sale("mp:1", "2026-10-22", 19900))); res.StatusCode != http.StatusUnauthorized {
		t.Fatalf("a wrong signature answered %d", res.StatusCode)
	}
	if res, _ := signed(t, http.MethodPost, srv.URL+w.module.URLs().Ingest()+"/nope", secret, batchOf(sale("mp:1", "2026-10-22", 19900))); res.StatusCode != http.StatusUnauthorized {
		t.Fatalf("an unknown integration answered %d", res.StatusCode)
	}

	body := batchOf(sale("mp:1", "2026-10-22", 19900), sale("mp:2", "2026-10-10", 9900),
		map[string]any{"external_ref": "mp:3", "kind": "sale", "product_id": "loccrm", "occurred_at": "ontem", "gross": 100})
	res, out := signed(t, http.MethodPost, url, secret, body)
	if res.StatusCode != http.StatusOK || out["recorded"].(float64) != 2 || out["rejected"].(float64) != 1 {
		t.Fatalf("the batch answered %d: %v", res.StatusCode, out)
	}
	results := out["results"].([]any)
	if r := results[1].(map[string]any); r["status"] != "recorded" || r["next_period"] != true {
		t.Fatalf("the late entry: %v", r)
	}
	if r := results[0].(map[string]any); r["next_period"] != false || r["public_ref"] == "" {
		t.Fatalf("the entry of the open period: %v", r)
	}
	if r := results[2].(map[string]any); r["status"] != "rejected" || r["errors"] == nil {
		t.Fatalf("the unreadable entry: %v", r)
	}

	// The tenant named in the body is ignored: the entries are the
	// integration's tenant's, and are marked as the internal API's.
	rows, _, err := w.svc.EntriesPage(ctx, admin(), investor.EntriesQuery{Source: investor.SourceIngest})
	if err != nil || len(rows) != 2 || rows[0].TenantID != tenant {
		t.Fatalf("the recorded entries: %d, %v", len(rows), err)
	}

	// Sending the batch again records nothing twice.
	res, out = signed(t, http.MethodPost, url, secret, body)
	if res.StatusCode != http.StatusOK || out["duplicates"].(float64) != 2 || out["recorded"].(float64) != 0 {
		t.Fatalf("the repeat answered %d: %v", res.StatusCode, out)
	}

	// More than 500 entries is refused whole.
	var many []map[string]any
	for i := 0; i <= investor.MaxIngestBatch; i++ {
		many = append(many, sale("bulk:"+strconv.Itoa(i), "2026-10-22", 100))
	}
	if res, _ := signed(t, http.MethodPost, url, secret, batchOf(many...)); res.StatusCode != http.StatusUnprocessableEntity {
		t.Fatalf("a batch of 501 answered %d", res.StatusCode)
	}

	// The reconciliation pages by keyset.
	res, out = signed(t, http.MethodGet, url+"/reconciliation?since=2026-01-01T00:00:00Z", secret, nil)
	if res.StatusCode != http.StatusOK || len(out["items"].([]any)) != 3 {
		t.Fatalf("the reconciliation answered %d: %v", res.StatusCode, out)
	}

	// A rotated secret: the new one signs, and the old one still does for
	// the overlap.
	_, rotated, err := w.svc.RotateIntegrationSecret(ctx, admin(), integration.ID)
	if err != nil || rotated == secret {
		t.Fatalf("rotating: %v", err)
	}
	for _, s := range []string{rotated, secret} {
		if res, _ := signed(t, http.MethodPost, url, s, batchOf(sale("mp:9", "2026-10-22", 100))); res.StatusCode != http.StatusOK {
			t.Fatalf("a call signed during the overlap answered %d", res.StatusCode)
		}
	}
	// Disabled, it is refused.
	if _, err := w.svc.DisableIntegration(ctx, admin(), integration.ID); err != nil {
		t.Fatal(err)
	}
	if res, _ := signed(t, http.MethodPost, url, rotated, batchOf(sale("mp:10", "2026-10-22", 100))); res.StatusCode != http.StatusUnauthorized {
		t.Fatalf("a disabled integration answered %d", res.StatusCode)
	}

	// The admin's screen lists the calls, through the webhook module's own
	// policy, which asks for its own action.
	webhookAdmin := admin()
	webhookAdmin.Actions = append(webhookAdmin.Actions, webhook.CallList)
	calls, err := w.svc.IntegrationCalls(ctx, webhookAdmin, 50)
	if err != nil || len(calls) < 4 {
		t.Fatalf("the calls: %d, %v", len(calls), err)
	}
}

func TestOnlyTheMachineSubjectRecordsThroughTheInternalAPI(t *testing.T) {
	t.Parallel()
	w := install(t)
	ctx := context.Background()
	batch := []investor.EntryRequest{{ExternalRef: "x", Kind: investor.KindSale, ProductID: "p", OccurredAt: day("2026-10-05"), Gross: 100}}
	for _, s := range []security.Subject{admin(), user("user-ana")} {
		if _, err := w.svc.RecordEntries(ctx, s, batch); err == nil {
			t.Errorf("%s recorded through the internal API", s.ID)
		}
	}
	results, err := w.svc.RecordEntries(ctx, investor.IngestSubject("int-1", tenant), batch)
	if err != nil || results[0].Status != investor.IngestRecorded || results[0].Entry.Source != investor.SourceIngest {
		t.Fatalf("the machine subject: %+v, %v", results, err)
	}
	// Another tenant's machine subject sees nothing of this one.
	results, err = w.svc.RecordEntries(ctx, investor.IngestSubject("int-2", "globex"), batch)
	if err != nil || results[0].Status != investor.IngestRecorded {
		t.Fatalf("another tenant's entry: %+v, %v", results, err)
	}
	page, err := w.svc.Reconcile(ctx, investor.IngestSubject("int-1", tenant), time.Time{}, "", 1)
	if err != nil || len(page.Entries) != 1 || page.Entries[0].TenantID != tenant {
		t.Fatalf("the reconciliation: %+v, %v", page, err)
	}
	if _, err := w.svc.Reconcile(ctx, investor.IngestSubject("int-1", tenant), time.Time{}, "garbage!", 1); err == nil {
		t.Fatal("a cursor nobody wrote was read")
	}
}
