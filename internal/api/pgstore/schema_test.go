package pgstore_test

import (
	"context"
	"log/slog"
	"testing"

	"github.com/ahmethakanbesel/smart-campaign-composer/internal/api/pgstore"
	"github.com/ahmethakanbesel/smart-campaign-composer/internal/platform/migrate"
	"github.com/ahmethakanbesel/smart-campaign-composer/internal/platform/testinfra"
)

// Global tables hold access metadata read before a tenant is chosen.
var global = []string{"tenants", "users", "sessions", "memberships", "ingest_keys"}

func TestSchemaFollowsTenancyRules(t *testing.T) {
	pg := testinfra.StartPostgres(t)
	if err := migrate.Postgres(context.Background(), pg.OwnerURL("api"), pgstore.Migrations(), slog.New(slog.DiscardHandler)); err != nil {
		t.Fatal(err)
	}
	testinfra.CheckTenancy(t, pg.OwnerURL("api"), global)
}
