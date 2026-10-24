package investor

import (
	"context"
	"fmt"

	"github.com/arandu-io/hesape/database/migrations"
	"github.com/arandu-io/hesape/database/schema"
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
