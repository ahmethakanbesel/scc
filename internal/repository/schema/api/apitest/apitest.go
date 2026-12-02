// Package apitest sets up the api database for integration tests: migrated, with two tenants that each
// have one admin.
package apitest

import (
	"context"
	"log/slog"
	"testing"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/ahmethakanbesel/smart-campaign-composer/internal/platform/migrate"
	"github.com/ahmethakanbesel/smart-campaign-composer/internal/platform/pg"
	"github.com/ahmethakanbesel/smart-campaign-composer/internal/platform/tenant"
	"github.com/ahmethakanbesel/smart-campaign-composer/internal/platform/testinfra"
	schema "github.com/ahmethakanbesel/smart-campaign-composer/internal/repository/schema/api"
)

// Tenants is a migrated api database with tenants A and B, each with an admin (UserA, UserB) allowed
// to send SMS.
type Tenants struct {
	DB           *pg.DB // connected as the app role, so row-level security applies
	A, B         tenant.ID
	UserA, UserB uuid.UUID
}

// TwoTenants starts Postgres, migrates the api database and adds the two tenants.
func TwoTenants(t *testing.T) Tenants {
	t.Helper()
	ctx := context.Background()
	p := testinfra.StartPostgres(t)
	if err := migrate.Postgres(ctx, p.OwnerURL("api"), schema.Migrations(), slog.New(slog.DiscardHandler)); err != nil {
		t.Fatal(err)
	}
	a, b, userA, userB := uuid.New(), uuid.New(), uuid.New(), uuid.New()
	owner, err := pgx.Connect(ctx, p.OwnerURL("api"))
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = owner.Close(ctx) }()
	for _, q := range []struct {
		sql  string
		args []any
	}{
		{`INSERT INTO tenants (id, slug, name) VALUES ($1, 'tenant-a', 'A'), ($2, 'tenant-b', 'B')`, []any{a, b}},
		{`INSERT INTO users (id, email, name, password_hash) VALUES ($1, 'a@example.com', 'A', 'x'), ($2, 'b@example.com', 'B', 'x')`, []any{userA, userB}},
		{`INSERT INTO memberships (tenant_id, user_id, role, channels) VALUES ($1, $2, 'admin', '{sms}'), ($3, $4, 'admin', '{sms}')`, []any{a, userA, b, userB}},
	} {
		if _, err := owner.Exec(ctx, q.sql, q.args...); err != nil {
			t.Fatal(err)
		}
	}
	db, err := pg.Open(ctx, p.AppURL("api"), 4, 0)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(db.Close)
	return Tenants{DB: db, A: tenant.Trusted(a), B: tenant.Trusted(b), UserA: userA, UserB: userB}
}
