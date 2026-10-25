package investor

import (
	"time"

	"github.com/arandu-io/hesape/database/model"
)

// Integration is one system that records entries through the internal API:
// the Olho de Águia's API, the application's own billing. It belongs to the
// tenant whose admin created it, and its secret -- sealed at rest, shown in
// clear once, when it is made or rotated -- is what signs its calls, which is
// how a call says whose it is: nothing a request names is the tenant.
type Integration struct {
	model.Model

	ID       string `db:"id"`
	TenantID string `db:"tenant_id"`
	Name     string `db:"name"`

	// Secret is the signing secret, sealed; PreviousSecret the one it
	// replaced, still accepted until PreviousUntil, so a sender rotates
	// without a gap.
	Secret         string     `db:"secret"`
	PreviousSecret string     `db:"previous_secret"`
	PreviousUntil  *time.Time `db:"previous_until"`

	Status IntegrationStatus `db:"status"`

	// LastCallAt is when its last call was processed.
	LastCallAt *time.Time `db:"last_call_at"`

	CreatedBy string    `db:"created_by"`
	CreatedAt time.Time `db:"created_at"`
	UpdatedAt time.Time `db:"updated_at"`
}

// IntegrationStatus is whether an integration's calls are taken.
type IntegrationStatus string

const (
	// IntegrationActive takes calls.
	IntegrationActive IntegrationStatus = "active"
	// IntegrationDisabled takes none: its calls are refused as unresolved.
	IntegrationDisabled IntegrationStatus = "disabled"
)

var integrationTable = model.NewTable(model.TableSpec{
	Name:      integrationsTable,
	New:       func() model.Entity { return new(Integration) },
	ManualKey: true,
})

// IntegrationRoute says which tenant an integration's calls belong to. It is
// the one table read across tenants, by the receiver alone, before a call's
// signature is checked: the id in the address is opaque and random, the
// tenant it answers is only a candidate until the signature checks against
// that tenant's integration, and nothing else is in the row.
type IntegrationRoute struct {
	model.Model

	ID          string    `db:"id"`
	OwnerTenant string    `db:"owner_tenant"`
	CreatedAt   time.Time `db:"created_at"`
	UpdatedAt   time.Time `db:"updated_at"`
}

var integrationRouteTable = model.NewTable(model.TableSpec{
	Name:      integrationRoutesTable,
	New:       func() model.Entity { return new(IntegrationRoute) },
	ManualKey: true,
	Global:    true,
})

const (
	integrationsTable      = "investor_integrations"
	integrationRoutesTable = "investor_integration_routes"
)

// IsActive reports whether the integration's calls are taken.
func (i Integration) IsActive() bool { return i.Status == IntegrationActive }
