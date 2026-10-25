package investor

import (
	"context"
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"errors"
	"fmt"
	"sort"
	"strings"
	"time"

	"github.com/arandu-io/framework/data"
	"github.com/arandu-io/framework/security"
	"github.com/arandu-io/framework/validation"
	"github.com/arandu-io/hesape/database"
	"github.com/arandu-io/hesape/encryption"
	"github.com/arandu-io/hesape/webhook"
)

// The integrations of the internal API: created, rotated and disabled by the
// admin, their secrets sealed with a key derived from the application's key
// for this purpose alone, bound to the tenant and the integration, so a
// sealed secret copied onto another row does not open there.

// MinKeyBytes is the shortest application key Config.Key takes.
const MinKeyBytes = 32

// SecretOverlap is how long a rotated secret keeps signing, so a sender
// moves to the new one without a call refused in between.
const SecretOverlap = 24 * time.Hour

// sealer seals an integration's secret.
type sealer struct{ enc *encryption.Encrypter }

func newSealer(appKey []byte) (*sealer, error) {
	mac := hmac.New(sha256.New, appKey)
	// The label is fixed: every secret already sealed was sealed under it.
	_, _ = mac.Write([]byte("arandu-investor:integration:seal:v1"))
	enc, err := encryption.NewEncrypter(mac.Sum(nil), encryption.AES256GCM)
	if err != nil {
		return nil, err
	}
	return &sealer{enc: enc}, nil
}

func sealPrefix(tenant, id string) string { return "investor:v1\x00" + tenant + "\x00" + id + "\x00" }

func (s *sealer) seal(tenant, id, value string) (string, error) {
	return s.enc.EncryptString(sealPrefix(tenant, id) + value)
}

// errSealedElsewhere is a sealed secret opened on a row it was not sealed
// for.
var errSealedElsewhere = errors.New("investor: the sealed secret belongs to another integration")

func (s *sealer) open(tenant, id, sealed string) (string, error) {
	plain, err := s.enc.DecryptString(sealed)
	if err != nil {
		return "", err
	}
	prefix := sealPrefix(tenant, id)
	if !strings.HasPrefix(plain, prefix) {
		return "", errSealedElsewhere
	}
	return strings.TrimPrefix(plain, prefix), nil
}

// routesTenant is the tenant the integrations' routes are read in: no
// application names a customer so, and the Grant it gives reaches no row of
// a table scoped by tenant.
const routesTenant = "investor-integration-routes"

// ErrNoKey is an integration asked for while Config.Key is empty.
var ErrNoKey = errors.New("investor: no application key was configured (Config.Key), so no integration secret can be sealed")

// newSecret is 32 random bytes, as unpadded base64url text.
func newSecret() (string, error) {
	b := make([]byte, 32)
	if _, err := rand.Read(b); err != nil {
		return "", err
	}
	return base64.RawURLEncoding.EncodeToString(b), nil
}

// IntegrationRequest names an integration.
type IntegrationRequest struct{ Name string }

// Integrations lists the tenant's integrations, newest first.
func (s *InvestorService) Integrations(ctx context.Context, actor security.Subject) ([]*Integration, error) {
	g, err := security.Authorize(ctx, s.policy, actor, IntegrationsManage, Investor{})
	if err != nil {
		return nil, err
	}
	return Integrations(s.db).OrderByDesc("created_at").OrderByDesc("id").Get(ctx, g)
}

// Integration answers one of the tenant's integrations.
func (s *InvestorService) Integration(ctx context.Context, actor security.Subject, id string) (*Integration, error) {
	g, err := security.Authorize(ctx, s.policy, actor, IntegrationsManage, Investor{})
	if err != nil {
		return nil, err
	}
	record, err := Integrations(s.db).WhereKey(id).First(ctx, g)
	if err != nil {
		return nil, err
	}
	if record == nil {
		return nil, ErrNotFound
	}
	return record, nil
}

// CreateIntegration makes an integration and answers its secret, in clear,
// this once: it is never shown again, only rotated.
func (s *InvestorService) CreateIntegration(ctx context.Context, actor security.Subject, in IntegrationRequest) (*Integration, string, error) {
	e := validation.Errors{}
	validation.Required(e, "name", strings.TrimSpace(in.Name))
	validation.MaxLen(e, "name", in.Name, maxNameLen)
	if e.Any() {
		return nil, "", e
	}
	g, err := security.Authorize(ctx, s.policy, actor, IntegrationsManage, Investor{})
	if err != nil {
		return nil, "", err
	}
	if s.sealer == nil {
		return nil, "", ErrNoKey
	}
	record, err := Integrations(s.db).New()
	if err != nil {
		return nil, "", err
	}
	if record.ID, err = data.NewID(); err != nil {
		return nil, "", err
	}
	secret, err := newSecret()
	if err != nil {
		return nil, "", err
	}
	now := s.now()
	record.TenantID = data.Tenant(g)
	record.Name = strings.TrimSpace(in.Name)
	if record.Secret, err = s.sealer.seal(record.TenantID, record.ID, secret); err != nil {
		return nil, "", err
	}
	record.Status = IntegrationActive
	record.CreatedBy = actor.ID
	record.CreatedAt, record.UpdatedAt = now, now
	route, err := IntegrationRoutes(s.db).New()
	if err != nil {
		return nil, "", err
	}
	route.ID, route.OwnerTenant = record.ID, data.Tenant(g)
	route.CreatedAt, route.UpdatedAt = now, now
	err = database.Transaction(ctx, s.db, func(ctx context.Context) error {
		if _, err := record.Save(ctx, g); err != nil {
			return err
		}
		_, err := route.Save(ctx, g)
		return err
	})
	if err != nil {
		return nil, "", err
	}
	if err := s.record(ctx, g, actor, EventIntegrationCreated, "investor_integration", record.ID, map[string]any{"name": record.Name}); err != nil {
		return nil, "", err
	}
	return record, secret, nil
}

// RotateIntegrationSecret gives an integration a new secret and answers it,
// in clear, this once. The secret it replaces keeps signing for
// SecretOverlap.
func (s *InvestorService) RotateIntegrationSecret(ctx context.Context, actor security.Subject, id string) (*Integration, string, error) {
	g, err := security.Authorize(ctx, s.policy, actor, IntegrationsManage, Investor{})
	if err != nil {
		return nil, "", err
	}
	record, err := Integrations(s.db).WhereKey(id).First(ctx, g)
	if err != nil {
		return nil, "", err
	}
	if record == nil {
		return nil, "", ErrNotFound
	}
	if s.sealer == nil {
		return nil, "", ErrNoKey
	}
	secret, err := newSecret()
	if err != nil {
		return nil, "", err
	}
	sealed, err := s.sealer.seal(record.TenantID, record.ID, secret)
	if err != nil {
		return nil, "", err
	}
	until := s.now().Add(SecretOverlap)
	record.PreviousSecret, record.PreviousUntil, record.Secret = record.Secret, &until, sealed
	record.UpdatedAt = s.now()
	if _, err := record.Save(ctx, g); err != nil {
		return nil, "", err
	}
	if err := s.record(ctx, g, actor, EventIntegrationRotated, "investor_integration", record.ID, map[string]any{"previous_until": until.Format(time.RFC3339)}); err != nil {
		return nil, "", err
	}
	return record, secret, nil
}

// DisableIntegration stops taking an integration's calls.
func (s *InvestorService) DisableIntegration(ctx context.Context, actor security.Subject, id string) (*Integration, error) {
	g, err := security.Authorize(ctx, s.policy, actor, IntegrationsManage, Investor{})
	if err != nil {
		return nil, err
	}
	record, err := Integrations(s.db).WhereKey(id).First(ctx, g)
	if err != nil {
		return nil, err
	}
	if record == nil {
		return nil, ErrNotFound
	}
	record.Status, record.UpdatedAt = IntegrationDisabled, s.now()
	if _, err := record.Save(ctx, g); err != nil {
		return nil, err
	}
	if err := s.record(ctx, g, actor, EventIntegrationDisabled, "investor_integration", record.ID, nil); err != nil {
		return nil, err
	}
	return record, nil
}

// IntegrationSecrets are the secrets that sign an integration's calls now:
// the current one and, during an overlap, the previous one.
type IntegrationSecrets struct {
	Tenant   string
	Current  string
	Previous []string
}

// signingSecrets answers whose an integration is and the secrets its calls
// are checked against, for the receiver alone: asked as the integration's
// own machine subject, and answering nothing for an integration that is
// disabled or does not exist. The tenant read off the route is a candidate
// until a signature checks against these secrets.
func (s *InvestorService) signingSecrets(ctx context.Context, integrationID string) (*IntegrationSecrets, error) {
	if s.sealer == nil {
		return nil, ErrNoKey
	}
	// The route is the one row read across tenants. Its table is Global, so
	// the tenant of the Grant it is read with filters nothing; the machine
	// subject is asked about in routesTenant, a tenant that owns no row of any
	// other table, so the Grant reaches nothing else.
	probe, err := security.Authorize(ctx, s.policy, IngestSubject(integrationID, routesTenant), EntriesIngest, Investor{})
	if err != nil {
		return nil, err
	}
	route, err := IntegrationRoutes(s.db).WhereKey(integrationID).First(ctx, probe)
	if err != nil {
		return nil, err
	}
	if route == nil || route.OwnerTenant == "" {
		return nil, ErrNotFound
	}
	g, err := security.Authorize(ctx, s.policy, IngestSubject(integrationID, route.OwnerTenant), EntriesIngest, Investor{})
	if err != nil {
		return nil, err
	}
	record, err := Integrations(s.db).WhereKey(integrationID).First(ctx, g)
	if err != nil {
		return nil, err
	}
	if record == nil || !record.IsActive() {
		return nil, ErrNotFound
	}
	current, err := s.sealer.open(record.TenantID, record.ID, record.Secret)
	if err != nil {
		return nil, fmt.Errorf("investor: opening the secret of integration %s: %w", record.ID, err)
	}
	out := &IntegrationSecrets{Tenant: data.Tenant(g), Current: current}
	if record.PreviousSecret != "" && record.PreviousUntil != nil && s.now().Before(*record.PreviousUntil) {
		previous, err := s.sealer.open(record.TenantID, record.ID, record.PreviousSecret)
		if err == nil {
			out.Previous = append(out.Previous, previous)
		}
	}
	return out, nil
}

// IntegrationCall is one call an integration made, as hesape's webhook
// module stored it.
type IntegrationCall struct {
	Call        *webhook.Call
	Integration *Integration
}

// IntegrationCalls are the latest calls of the tenant's integrations, newest
// first, read through hesape's webhook module as the subject asking: the
// webhook module's own policy decides too, so the admin is given its
// webhook.CallList action beside this package's. Nil when the application
// did not hand the module the webhook module's CallService.
func (s *InvestorService) IntegrationCalls(ctx context.Context, actor security.Subject, limit int) ([]IntegrationCall, error) {
	g, err := security.Authorize(ctx, s.policy, actor, IntegrationsManage, Investor{})
	if err != nil {
		return nil, err
	}
	integrations, err := Integrations(s.db).Get(ctx, g)
	if err != nil {
		return nil, err
	}
	if s.calls == nil {
		return nil, nil
	}
	byID := map[string]*Integration{}
	for _, i := range integrations {
		byID[i.ID] = i
	}
	var out []IntegrationCall
	for _, name := range []string{ReceiverEntries, ReceiverReconciliation} {
		calls, err := s.calls.List(ctx, actor, webhook.CallFilter{Name: name}, database.Query{Limit: limit})
		if err != nil {
			return nil, err
		}
		for _, c := range calls {
			if i := byID[c.Reference]; i != nil {
				out = append(out, IntegrationCall{Call: c, Integration: i})
			}
		}
	}
	sort.SliceStable(out, func(a, b int) bool { return out[a].Call.CreatedAt.After(out[b].Call.CreatedAt) })
	if limit > 0 && len(out) > limit {
		out = out[:limit]
	}
	return out, nil
}

// ReprocessCall sends one of an integration's stored calls to its processor
// again, on the queue: the call that failed, after the cause was fixed.
func (s *InvestorService) ReprocessCall(ctx context.Context, actor security.Subject, integrationID, callID string) error {
	g, err := security.Authorize(ctx, s.policy, actor, IntegrationsManage, Investor{})
	if err != nil {
		return err
	}
	record, err := Integrations(s.db).WhereKey(integrationID).First(ctx, g)
	if err != nil {
		return err
	}
	if record == nil || s.calls == nil {
		return ErrNotFound
	}
	call, err := s.calls.Find(ctx, actor, callID)
	if err != nil {
		return err
	}
	if call.Reference != record.ID || (call.Name != ReceiverEntries && call.Name != ReceiverReconciliation) {
		return ErrNotFound
	}
	if err := s.calls.Process(ctx, actor, call.ID); err != nil {
		return err
	}
	return s.record(ctx, g, actor, EventCallReprocessed, "investor_integration", record.ID, map[string]any{"call_id": call.ID, "status": string(call.Status)})
}
