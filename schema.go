package investor

import (
	"context"
	"fmt"
	"time"

	"github.com/arandu-io/framework/data"

	"github.com/arandu-io/hesape/database/migrations"
	"github.com/arandu-io/hesape/database/schema"
	"github.com/arandu-io/hesape/translation"
)

// The migrations added after the first release, each beside what it changes.
// Their names are declared in module.go, with the slice Migrations returns.

var _ migrations.ReversibleMigration = addContractShareBase{}

// addContractShareBase gives every contract version the base its share is
// taken of and whether the investor reads the costs, and every invoice the
// base it closed on.
//
// The contracts already registered keep the calculation they were signed
// under: net, with the costs shown. Changing either is an amendment, decided
// by the admin, never something a migration does.
type addContractShareBase struct{ migrations.BaseMigration }

// GetName is the migration's identity, and it carries the order.
func (addContractShareBase) GetName() string { return migrationContractShareBase }

// Up adds the columns, with the defaults of earlier releases.
func (addContractShareBase) Up(ctx context.Context, conn migrations.Connection) error {
	if err := conn.Schema().Table(ctx, contractsTable, func(table *schema.Blueprint) {
		table.String("share_base", maxShortLen).Default(string(ShareOfNet))
		table.UnsignedSmallInteger("show_costs").Default(1)
	}); err != nil {
		return err
	}
	return conn.Schema().Table(ctx, invoicesTable, func(table *schema.Blueprint) {
		table.String("share_base", maxShortLen).Default(string(ShareOfNet))
	})
}

// Down drops them.
func (addContractShareBase) Down(ctx context.Context, conn migrations.Connection) error {
	if err := conn.Schema().DropColumns(ctx, invoicesTable, []string{"share_base"}); err != nil {
		return err
	}
	return conn.Schema().DropColumns(ctx, contractsTable, []string{"share_base", "show_costs"})
}

var _ migrations.ReversibleMigration = addEntryPublicRef{}

// addEntryPublicRef gives every entry the reference an investor reads it by,
// derived from its id, and writes it on the entries already recorded.
type addEntryPublicRef struct{ migrations.BaseMigration }

// GetName is the migration's identity, and it carries the order.
func (addEntryPublicRef) GetName() string { return migrationEntryPublicRef }

// Up adds the column and its index, then fills it. The filling reads before
// it writes and is the same reference the code derives, so running it again
// changes nothing.
func (addEntryPublicRef) Up(ctx context.Context, conn migrations.Connection) error {
	if err := conn.Schema().Table(ctx, entriesTable, func(table *schema.Blueprint) {
		table.String("public_ref", maxShortLen).Default("")
		table.Index([]string{"tenant_id", "public_ref"}, "investor_entries_public_ref_idx")
	}); err != nil {
		return err
	}
	rows, err := conn.Select(ctx, "SELECT id FROM "+entriesTable+" WHERE public_ref = ?", []any{""})
	if err != nil {
		return err
	}
	for _, row := range rows {
		id := textOf(row["id"])
		if id == "" {
			continue
		}
		if _, err := conn.Statement(ctx, "UPDATE "+entriesTable+" SET public_ref = ? WHERE id = ?", []any{publicReference(id), id}); err != nil {
			return err
		}
	}
	return nil
}

// Down drops the column and its index.
func (addEntryPublicRef) Down(ctx context.Context, conn migrations.Connection) error {
	if err := conn.Schema().Table(ctx, entriesTable, func(table *schema.Blueprint) {
		table.DropIndex("investor_entries_public_ref_idx")
	}); err != nil {
		return err
	}
	return conn.Schema().DropColumns(ctx, entriesTable, []string{"public_ref"})
}

// textOf reads a text column of a row a migration selected, whatever type the
// driver answered it in.
func textOf(v any) string {
	switch v := v.(type) {
	case string:
		return v
	case []byte:
		return string(v)
	case nil:
		return ""
	default:
		return fmt.Sprint(v)
	}
}

var _ migrations.ReversibleMigration = createPayoutMethods{}

// createPayoutMethods is the three tables of the payout methods: the
// methods, their versions, and the link of each investor's account to the
// method and the version it was declared with.
type createPayoutMethods struct{ migrations.BaseMigration }

// GetName is the migration's identity, and it carries the order.
func (createPayoutMethods) GetName() string { return migrationPayoutMethods }

// Up creates the tables.
func (createPayoutMethods) Up(ctx context.Context, conn migrations.Connection) error {
	if err := conn.Schema().Create(ctx, payoutMethodsTable, func(table *schema.Blueprint) {
		table.String("id", maxIdentifierLen).Primary()
		table.String("tenant_id", maxIdentifierLen)
		table.String("slug", maxShortLen)
		table.String("name", maxNameLen)
		table.String("description", maxTextLen).Default("")
		table.String("icon", maxShortLen).Default("other")
		table.String("status", maxShortLen)
		table.Integer("position").Default(0)
		table.Integer("current_version").Default(0)
		table.String("created_by", maxIdentifierLen)
		table.Timestamp("created_at")
		table.Timestamp("updated_at")

		// The slug is the Kind of every account of the method: one per tenant.
		table.Unique([]string{"tenant_id", "slug"}, "investor_payout_methods_slug_uq")
		table.Index([]string{"tenant_id", "position", "id"}, "investor_payout_methods_position_idx")
	}); err != nil {
		return err
	}
	if err := conn.Schema().Create(ctx, payoutMethodVersionsTable, func(table *schema.Blueprint) {
		table.String("id", maxIdentifierLen).Primary()
		table.String("tenant_id", maxIdentifierLen)
		table.String("method_id", maxIdentifierLen)
		table.Integer("version")
		table.String("status", maxShortLen)
		table.Text("definition")
		table.String("published_by", maxIdentifierLen).Default("")
		table.Timestamp("published_at").Nullable()
		table.String("created_by", maxIdentifierLen)
		table.Timestamp("created_at")
		table.Timestamp("updated_at")

		// One row per version of a method: two admins publishing at once both
		// write N+1, and the index refuses the second.
		table.Unique([]string{"tenant_id", "method_id", "version"}, "investor_payout_method_versions_uq")
	}); err != nil {
		return err
	}
	return conn.Schema().Create(ctx, payoutAccountLinksTable, func(table *schema.Blueprint) {
		table.String("id", maxIdentifierLen).Primary()
		table.String("tenant_id", maxIdentifierLen)
		table.String("investor_id", maxIdentifierLen)
		table.String("account_id", maxIdentifierLen)
		table.String("method_id", maxIdentifierLen)
		table.String("version_id", maxIdentifierLen)
		table.UnsignedSmallInteger("is_default").Default(0)
		table.String("status", maxShortLen)
		table.String("replaced_by", maxIdentifierLen).Default("")
		table.String("created_by", maxIdentifierLen)
		table.Timestamp("created_at")
		table.Timestamp("updated_at")

		// An account belongs to one investor, one method and one version.
		table.Unique([]string{"tenant_id", "account_id"}, "investor_payout_account_links_account_uq")
		table.Index([]string{"tenant_id", "investor_id", "status"}, "investor_payout_account_links_investor_idx")
		table.Index([]string{"tenant_id", "method_id", "status"}, "investor_payout_account_links_method_idx")
	})
}

// Down drops them.
func (createPayoutMethods) Down(ctx context.Context, conn migrations.Connection) error {
	for _, t := range []string{payoutAccountLinksTable, payoutMethodVersionsTable, payoutMethodsTable} {
		if err := conn.Schema().DropIfExists(ctx, t); err != nil {
			return err
		}
	}
	return nil
}

var _ migrations.ReversibleMigration = seedPayoutMethods{}

// seedPayoutMethods gives every tenant that has investors the methods it
// starts with, and ties every PIX key and bank account its investors
// declared before the methods existed to PIX v1 or TED v1, by the account's
// kind. The most recent account still enabled becomes the investor's
// default. It reads arandu-wallet's accounts and writes none of them, and
// running it again changes nothing: a tenant with methods is not seeded
// twice, and an account with a link is not linked twice.
//
// The labels are the module's, in Config.Locale and from Config.Translator
// before the shipped catalogue, so the methods speak the language the
// application does. The migration keeps the locale and the translator rather
// than the module: the migrations registry compares what two applications of
// one process declare under a name -- a test suite boots one per test -- and
// two modules over the same configuration declare the same migration.
type seedPayoutMethods struct {
	migrations.BaseMigration
	locale     string
	translator *translation.Translator
}

// labels are the sentences the methods are seeded with.
func (m seedPayoutMethods) labels() Labels {
	return Labels{Locale: m.locale, module: &Module{cfg: Config{Translator: m.translator}}}
}

// GetName is the migration's identity, and it carries the order.
func (seedPayoutMethods) GetName() string { return migrationSeedPayoutMethods }

// walletAccountsTable is arandu-wallet's table of payout accounts, read and
// never written here.
const walletAccountsTable = "wallet_payout_accounts"

// Up seeds and links.
func (m seedPayoutMethods) Up(ctx context.Context, conn migrations.Connection) error {
	tenants, err := conn.Select(ctx, "SELECT DISTINCT tenant_id FROM "+investorsTable, nil)
	if err != nil {
		return err
	}
	hasWallet, err := conn.Schema().HasTable(ctx, walletAccountsTable)
	if err != nil {
		return err
	}
	now := time.Now().UTC()
	for _, row := range tenants {
		tenant := textOf(row["tenant_id"])
		versions, err := m.seedTenant(ctx, conn, tenant, now)
		if err != nil {
			return err
		}
		if !hasWallet {
			continue
		}
		if err := linkTenantAccounts(ctx, conn, tenant, versions, now); err != nil {
			return err
		}
	}
	return nil
}

// seedTenant writes the seeded methods of a tenant that has none, and
// answers the first version of each method by slug.
func (m seedPayoutMethods) seedTenant(ctx context.Context, conn migrations.Connection, tenant string, now time.Time) (map[string]seededVersion, error) {
	existing, err := conn.Select(ctx, "SELECT id, slug FROM "+payoutMethodsTable+" WHERE tenant_id = ?", []any{tenant})
	if err != nil {
		return nil, err
	}
	if len(existing) == 0 {
		for i, seed := range seededMethods(m.labels()) {
			methodID, err := data.NewID()
			if err != nil {
				return nil, err
			}
			versionID, err := data.NewID()
			if err != nil {
				return nil, err
			}
			body, err := seed.schema.Value()
			if err != nil {
				return nil, err
			}
			current, versionStatus := 1, VersionPublished
			var publishedAt any = now
			if seed.status == MethodDraft {
				current, versionStatus, publishedAt = 0, VersionDraft, nil
			}
			if _, err := conn.Statement(ctx, "INSERT INTO "+payoutMethodsTable+
				" (id, tenant_id, slug, name, description, icon, status, position, current_version, created_by, created_at, updated_at)"+
				" VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)",
				[]any{methodID, tenant, seed.slug, seed.name, seed.description, seed.icon, string(seed.status), i + 1, current, "migration", now, now}); err != nil {
				return nil, err
			}
			publishedBy := ""
			if versionStatus == VersionPublished {
				publishedBy = "migration"
			}
			if _, err := conn.Statement(ctx, "INSERT INTO "+payoutMethodVersionsTable+
				" (id, tenant_id, method_id, version, status, definition, published_by, published_at, created_by, created_at, updated_at)"+
				" VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)",
				[]any{versionID, tenant, methodID, 1, string(versionStatus), body, publishedBy, publishedAt, "migration", now, now}); err != nil {
				return nil, err
			}
		}
	}
	rows, err := conn.Select(ctx, "SELECT m.slug AS slug, m.id AS method_id, v.id AS version_id FROM "+payoutMethodsTable+" m JOIN "+
		payoutMethodVersionsTable+" v ON v.method_id = m.id AND v.tenant_id = m.tenant_id AND v.version = 1 WHERE m.tenant_id = ?", []any{tenant})
	if err != nil {
		return nil, err
	}
	out := map[string]seededVersion{}
	for _, r := range rows {
		out[textOf(r["slug"])] = seededVersion{method: textOf(r["method_id"]), version: textOf(r["version_id"])}
	}
	return out, nil
}

// seededVersion is the first version of a method.
type seededVersion struct{ method, version string }

// linkTenantAccounts ties the PIX keys and the bank accounts of a tenant's
// investors to PIX v1 and TED v1.
func linkTenantAccounts(ctx context.Context, conn migrations.Connection, tenant string, versions map[string]seededVersion, now time.Time) error {
	investors, err := conn.Select(ctx, "SELECT id, user_id FROM "+investorsTable+" WHERE tenant_id = ?", []any{tenant})
	if err != nil {
		return err
	}
	for _, inv := range investors {
		investorID, userID := textOf(inv["id"]), textOf(inv["user_id"])
		accounts, err := conn.Select(ctx, "SELECT id, kind, disabled FROM "+walletAccountsTable+
			" WHERE tenant_id = ? AND holder_id = ? AND kind IN (?, ?) ORDER BY created_at, id", []any{tenant, userID, MethodPix, MethodTED})
		if err != nil {
			return err
		}
		linked, err := conn.Select(ctx, "SELECT account_id, is_default FROM "+payoutAccountLinksTable+" WHERE tenant_id = ? AND investor_id = ?", []any{tenant, investorID})
		if err != nil {
			return err
		}
		has := map[string]bool{}
		hasDefault := false
		for _, l := range linked {
			has[textOf(l["account_id"])] = true
			hasDefault = hasDefault || flagOf(l["is_default"])
		}
		// The default is the most recent account still enabled.
		chosen := ""
		if !hasDefault {
			for _, a := range accounts {
				if !flagOf(a["disabled"]) && !has[textOf(a["id"])] {
					chosen = textOf(a["id"])
				}
			}
		}
		for _, a := range accounts {
			accountID := textOf(a["id"])
			v, ok := versions[textOf(a["kind"])]
			if has[accountID] || !ok {
				continue
			}
			linkID, err := data.NewID()
			if err != nil {
				return err
			}
			status, isDefault := LinkActive, 0
			if flagOf(a["disabled"]) {
				status = LinkRemoved
			}
			if accountID == chosen {
				isDefault = 1
			}
			if _, err := conn.Statement(ctx, "INSERT INTO "+payoutAccountLinksTable+
				" (id, tenant_id, investor_id, account_id, method_id, version_id, is_default, status, replaced_by, created_by, created_at, updated_at)"+
				" VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)",
				[]any{linkID, tenant, investorID, accountID, v.method, v.version, isDefault, string(status), "", "migration", now, now}); err != nil {
				return err
			}
		}
	}
	return nil
}

// flagOf reads a yes-or-no column a migration selected.
func flagOf(v any) bool {
	var f Flag
	if err := f.Scan(v); err != nil {
		return false
	}
	return bool(f)
}

// Down removes what Up wrote: the links and the seeded methods it made.
// The methods an admin created and every account in the wallet are left.
func (seedPayoutMethods) Down(ctx context.Context, conn migrations.Connection) error {
	if _, err := conn.Statement(ctx, "DELETE FROM "+payoutAccountLinksTable+" WHERE created_by = ?", []any{"migration"}); err != nil {
		return err
	}
	if _, err := conn.Statement(ctx, "DELETE FROM "+payoutMethodVersionsTable+" WHERE created_by = ?", []any{"migration"}); err != nil {
		return err
	}
	_, err := conn.Statement(ctx, "DELETE FROM "+payoutMethodsTable+" WHERE created_by = ?", []any{"migration"})
	return err
}

var _ migrations.ReversibleMigration = createWithdrawalRecords{}

// createWithdrawalRecords is the table of this package's record of every
// withdrawal of an invoice, with the indexes the operator's queue reads by:
// the state first, the oldest first.
type createWithdrawalRecords struct{ migrations.BaseMigration }

// GetName is the migration's identity, and it carries the order.
func (createWithdrawalRecords) GetName() string { return migrationWithdrawalRecords }

// Up creates the table.
func (createWithdrawalRecords) Up(ctx context.Context, conn migrations.Connection) error {
	return conn.Schema().Create(ctx, withdrawalRecordsTable, func(table *schema.Blueprint) {
		table.String("id", maxIdentifierLen).Primary()
		table.String("tenant_id", maxIdentifierLen)
		table.String("request_id", maxIdentifierLen)
		table.String("invoice_id", maxIdentifierLen)
		table.String("investor_id", maxIdentifierLen)
		table.String("investor_name", maxNameLen)
		table.String("investor_document", maxDocumentLen)
		table.String("account_id", maxIdentifierLen)
		table.String("method_id", maxIdentifierLen).Default("")
		table.String("version_id", maxIdentifierLen).Default("")
		table.BigInteger("amount")
		table.String("status", maxShortLen)
		table.String("requested_by", maxIdentifierLen)
		table.Timestamp("requested_at")
		table.String("taken_by", maxIdentifierLen).Default("")
		table.Timestamp("taken_at").Nullable()
		table.String("closed_by", maxIdentifierLen).Default("")
		table.Timestamp("closed_at").Nullable()
		table.String("proof_id", maxIdentifierLen).Default("")
		table.String("reason", maxTextLen).Default("")
		table.String("asset", maxShortLen).Default("")
		table.String("asset_amount", maxShortLen).Default("")
		table.String("quote", maxShortLen).Default("")
		table.Timestamp("created_at")
		table.Timestamp("updated_at")

		table.Unique([]string{"tenant_id", "request_id"}, "investor_withdrawals_request_uq")
		table.Index([]string{"tenant_id", "status", "requested_at", "id"}, "investor_withdrawals_queue_idx")
		table.Index([]string{"tenant_id", "investor_id", "status"}, "investor_withdrawals_investor_idx")
		table.Index([]string{"tenant_id", "method_id", "status"}, "investor_withdrawals_method_idx")
		table.Index([]string{"tenant_id", "proof_id"}, "investor_withdrawals_proof_idx")
	})
}

// Down drops it.
func (createWithdrawalRecords) Down(ctx context.Context, conn migrations.Connection) error {
	return conn.Schema().DropIfExists(ctx, withdrawalRecordsTable)
}

var _ migrations.ReversibleMigration = addEntryListingIndexes{}

// addEntryListingIndexes adds the indexes the admin's books are filtered and
// ordered by, tenant first: by kind, by source, by product, by day.
type addEntryListingIndexes struct{ migrations.BaseMigration }

// GetName is the migration's identity, and it carries the order.
func (addEntryListingIndexes) GetName() string { return migrationEntryIndexes }

// entryListingIndexes are the indexes and their columns.
var entryListingIndexes = []struct {
	name    string
	columns []string
}{
	{"investor_entries_occurred_idx", []string{"tenant_id", "occurred_at", "id"}},
	{"investor_entries_kind_idx", []string{"tenant_id", "kind", "occurred_at"}},
	{"investor_entries_source_idx", []string{"tenant_id", "source", "occurred_at"}},
	{"investor_entries_product_idx", []string{"tenant_id", "product_id", "occurred_at"}},
}

// Up adds the indexes.
func (addEntryListingIndexes) Up(ctx context.Context, conn migrations.Connection) error {
	return conn.Schema().Table(ctx, entriesTable, func(table *schema.Blueprint) {
		for _, ix := range entryListingIndexes {
			table.Index(ix.columns, ix.name)
		}
	})
}

// Down drops them.
func (addEntryListingIndexes) Down(ctx context.Context, conn migrations.Connection) error {
	return conn.Schema().Table(ctx, entriesTable, func(table *schema.Blueprint) {
		for _, ix := range entryListingIndexes {
			table.DropIndex(ix.name)
		}
	})
}

var _ migrations.ReversibleMigration = createIntegrations{}

// createIntegrations is the table of the internal API's integrations, and
// the one table read across tenants: which tenant an integration's id
// belongs to.
type createIntegrations struct{ migrations.BaseMigration }

// GetName is the migration's identity, and it carries the order.
func (createIntegrations) GetName() string { return migrationIntegrations }

// Up creates the tables.
func (createIntegrations) Up(ctx context.Context, conn migrations.Connection) error {
	if err := conn.Schema().Create(ctx, integrationsTable, func(table *schema.Blueprint) {
		table.String("id", maxIdentifierLen).Primary()
		table.String("tenant_id", maxIdentifierLen)
		table.String("name", maxNameLen)
		table.Text("secret")
		table.Text("previous_secret").Nullable()
		table.Timestamp("previous_until").Nullable()
		table.String("status", maxShortLen)
		table.Timestamp("last_call_at").Nullable()
		table.String("created_by", maxIdentifierLen)
		table.Timestamp("created_at")
		table.Timestamp("updated_at")

		table.Index([]string{"tenant_id", "created_at", "id"}, "investor_integrations_tenant_idx")
	}); err != nil {
		return err
	}
	return conn.Schema().Create(ctx, integrationRoutesTable, func(table *schema.Blueprint) {
		table.String("id", maxIdentifierLen).Primary()
		table.String("owner_tenant", maxIdentifierLen)
		table.Timestamp("created_at")
		table.Timestamp("updated_at")
	})
}

// Down drops them.
func (createIntegrations) Down(ctx context.Context, conn migrations.Connection) error {
	if err := conn.Schema().DropIfExists(ctx, integrationRoutesTable); err != nil {
		return err
	}
	return conn.Schema().DropIfExists(ctx, integrationsTable)
}
