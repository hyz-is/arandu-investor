package feature_test

import (
	"context"
	"database/sql"
	"path/filepath"
	"testing"
	"time"

	"github.com/arandu-io/framework/data"
	"github.com/arandu-io/framework/foundation"
	"github.com/arandu-io/framework/security"
	hedatabase "github.com/arandu-io/hesape/database"
	sqliteconnector "github.com/arandu-io/hesape/database/connectors/sqlite"
	"github.com/arandu-io/hesape/database/migrations"
	activitylog "github.com/hyz-is/arandu-activitylog"
	wallet "github.com/hyz-is/arandu-wallet"

	investor "github.com/hyz-is/arandu-investor"
)

// upgrade is a database as an earlier release left it: arandu-wallet's and
// activitylog's tables, and this package's migrations up to the one named,
// with the rest still to run.
type upgrade struct {
	sql     *sql.DB
	conn    migrations.Connection
	pending []foundation.Migration
	module  *investor.Module
	wallets *wallet.WalletService
}

func upgradeFrom(t *testing.T, last string) upgrade {
	t.Helper()
	path := filepath.Join(t.TempDir(), "upgrade.sqlite")
	handle, err := sql.Open(sqliteconnector.SQLiteConnector{}.DriverName(), "file:"+path+dsn)
	if err != nil {
		t.Fatal(err)
	}
	handle.SetMaxOpenConns(4)
	t.Cleanup(func() { _ = handle.Close() })
	connection := hedatabase.NewConnection(handle, path, "", map[string]any{"driver": string(hedatabase.DialectSQLite), "name": "upgrade"})
	db := data.Wrap(handle, data.DialectSQLite)
	sessions := security.NewSessionStore([]byte(appKey), time.Hour, false, security.NewMemoryBackend())
	walletModule, err := wallet.New(wallet.Config{Tenant: tenant, Receipts: testDisk(t)}, db, sessions)
	if err != nil {
		t.Fatal(err)
	}
	activity, err := activitylog.New(activitylog.Config{Tenant: tenant}, db, sessions)
	if err != nil {
		t.Fatal(err)
	}
	module, err := investor.New(investor.Config{Files: testDisk(t), Wallet: walletModule.Service(), Activity: activity.Logger()}, db, sessions)
	if err != nil {
		t.Fatal(err)
	}
	conn := hedatabase.ForMigrations(connection)
	ctx := context.Background()
	for _, m := range append(walletModule.Migrations(), activity.Migrations()...) {
		if err := m.Up(ctx, conn); err != nil {
			t.Fatalf("applying %s: %v", m.GetName(), err)
		}
	}
	u := upgrade{sql: handle, conn: conn, module: module, wallets: walletModule.Service()}
	applied := true
	for _, m := range module.Migrations() {
		if applied {
			if err := m.Up(ctx, conn); err != nil {
				t.Fatalf("applying %s: %v", m.GetName(), err)
			}
		} else {
			u.pending = append(u.pending, m)
		}
		if m.GetName() == last {
			applied = false
		}
	}
	return u
}

// finish runs the migrations still to run, twice: each one is idempotent
// where it writes rows, and the second run of the row-writing ones changes
// nothing.
func (u upgrade) finish(t *testing.T) {
	t.Helper()
	for _, m := range u.pending {
		if err := m.Up(context.Background(), u.conn); err != nil {
			t.Fatalf("applying %s: %v", m.GetName(), err)
		}
	}
}

func (u upgrade) exec(t *testing.T, q string, args ...any) {
	t.Helper()
	if _, err := u.sql.ExecContext(context.Background(), q, args...); err != nil {
		t.Fatalf("%s: %v", q, err)
	}
}

func TestTheContractsAlreadySignedStayOnTheNetWithTheCostsShown(t *testing.T) {
	t.Parallel()
	u := upgradeFrom(t, "20261012_0008_create_investor_invoice_entries")
	now := time.Now().UTC()
	u.exec(t, `INSERT INTO investor_contracts (id, tenant_id, investor_id, number, version, root_id, signed_on, starts_on, ends_on,
		share_bps, billing_day, all_products, status, file_key, file_name, file_type, file_size, file_sha256, created_by, created_at, updated_at)
		VALUES ('c1', ?, 'i1', 'C-1', 1, 'c1', '2026-09-15', '2026-09-20', '', 1500, 20, 1, 'active', 'k', 'c.pdf', 'application/pdf', 4, 'x', 'admin', ?, ?)`,
		tenant, now, now)
	u.exec(t, `INSERT INTO investor_entries (id, tenant_id, product_id, kind, occurred_at, occurred_on, gross, fee, net, fee_detail,
		description, source, external_ref, reverses_id, created_by, created_at, updated_at)
		VALUES ('e1', ?, 'loccrm', 'sale', ?, '2026-10-05', 1000, 0, 1000, '', 'Cliente Fulano', 'api', 'mp:123', '', 'admin', ?, ?)`,
		tenant, now, now, now)
	u.finish(t)

	var base string
	var shown int
	if err := u.sql.QueryRow(`SELECT share_base, show_costs FROM investor_contracts WHERE id = 'c1'`).Scan(&base, &shown); err != nil {
		t.Fatal(err)
	}
	if base != "net" || shown != 1 {
		t.Fatalf("the contract signed before became %s, costs shown %d; want net and shown", base, shown)
	}
	var ref string
	if err := u.sql.QueryRow(`SELECT public_ref FROM investor_entries WHERE id = 'e1'`).Scan(&ref); err != nil {
		t.Fatal(err)
	}
	if ref == "" || ref != (investor.Entry{ID: "e1"}).PublicReference() {
		t.Fatalf("the entry recorded before has the reference %q", ref)
	}
}
