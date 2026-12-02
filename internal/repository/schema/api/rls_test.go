package api_test

import (
	"context"
	"errors"
	"log/slog"
	"testing"

	schema "github.com/ahmethakanbesel/smart-campaign-composer/internal/repository/schema/api"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/ahmethakanbesel/smart-campaign-composer/internal/platform/migrate"
	"github.com/ahmethakanbesel/smart-campaign-composer/internal/platform/pg"
	"github.com/ahmethakanbesel/smart-campaign-composer/internal/platform/tenant"
	"github.com/ahmethakanbesel/smart-campaign-composer/internal/platform/testinfra"
)

// TestRowLevelSecurity checks the "Mistake → What stops it" table of DECISIONS.md, 32 against a real
// database, connected as scc_app.
func TestRowLevelSecurity(t *testing.T) {
	ctx := context.Background()
	p := testinfra.StartPostgres(t)
	if err := migrate.Postgres(ctx, p.OwnerURL("api"), schema.Migrations(), slog.New(slog.DiscardHandler)); err != nil {
		t.Fatal(err)
	}
	a, b, user := uuid.New(), uuid.New(), uuid.New()
	admin, err := pgx.Connect(ctx, p.OwnerURL("api"))
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = admin.Close(ctx) }()
	if _, err := admin.Exec(ctx, `INSERT INTO tenants (id, slug, name) VALUES ($1, 'tenant-a', 'A'), ($2, 'tenant-b', 'B')`, a, b); err != nil {
		t.Fatal(err)
	}
	if _, err := admin.Exec(ctx, `INSERT INTO users (id, email, name, password_hash) VALUES ($1, 'u@example.com', 'U', 'x')`, user); err != nil {
		t.Fatal(err)
	}

	db, err := pg.Open(ctx, p.AppURL("api"), 4, 0)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	ta, tb := tenant.Trusted(a), tenant.Trusted(b)
	campaign := uuid.New()

	// Inserts omit tenant_id; the column default fills it in.
	if err := db.InTenant(ctx, ta, func(tx pg.Tx) error {
		_, err := tx.Exec(ctx, `INSERT INTO campaigns (id, name, brief, languages, created_by) VALUES ($1, 'c', 'b', '{tr}', $2)`, campaign, user)
		return err
	}); err != nil {
		t.Fatalf("insert as tenant A: %v", err)
	}

	tests := []struct {
		name string
		t    tenant.ID
		sql  string
		args []any
		// want: rows affected or seen; -1 means an error is expected
		want int64
	}{
		{name: "owner sees its row", t: ta, sql: `SELECT count(*) FROM campaigns`, want: 1},
		{name: "a query without a filter sees only its tenant", t: tb, sql: `SELECT count(*) FROM campaigns`, want: 0},
		{name: "another tenant can't update the row", t: tb, sql: `UPDATE campaigns SET name = 'x' WHERE id = $1`, args: []any{campaign}, want: 0},
		{name: "another tenant can't delete the row", t: tb, sql: `DELETE FROM campaigns WHERE id = $1`, args: []any{campaign}, want: 0},
		{name: "writing another tenant's id is rejected", t: tb, sql: `INSERT INTO campaigns (tenant_id, id, name, brief, languages, created_by) VALUES ($1, $2, 'c', 'b', '{tr}', $3)`, args: []any{a, uuid.New(), user}, want: -1},
		{name: "moving a row to another tenant is not allowed", t: ta, sql: `UPDATE campaigns SET tenant_id = $1 WHERE id = $2`, args: []any{b, campaign}, want: -1},
		{name: "a child row can't point at another tenant's parent", t: tb, sql: `INSERT INTO campaign_content (campaign_id, channel, language, variant) VALUES ($1, 'sms', 'tr', 'A')`, args: []any{campaign}, want: -1},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			var got int64
			err := db.InTenant(ctx, tt.t, func(tx pg.Tx) error {
				if tt.sql[0] == 'S' {
					return tx.QueryRow(ctx, tt.sql, tt.args...).Scan(&got)
				}
				tag, err := tx.Exec(ctx, tt.sql, tt.args...)
				got = tag.RowsAffected()
				return err
			})
			if err != nil {
				got = -1
			}
			if got != tt.want {
				t.Errorf("got %d (err %v), want %d", got, err, tt.want)
			}
		})
	}

	t.Run("no tenant fails closed", func(t *testing.T) {
		err := db.InGlobal(ctx, func(tx pg.Tx) error {
			_, err := tx.Exec(ctx, `SELECT count(*) FROM campaigns`)
			return err
		})
		if err == nil || !pg.HasCode(err, pg.CodeInsufficientPrivilege) {
			t.Errorf("query without a tenant: err = %v, want insufficient_privilege", err)
		}
		if errors.Is(err, tenant.ErrMissing) {
			t.Error("the database, not Go, should have refused")
		}
	})
}
