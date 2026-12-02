package sender_test

import (
	"context"
	"log/slog"
	"testing"

	schema "github.com/ahmethakanbesel/smart-campaign-composer/internal/repository/schema/sender"

	"github.com/ahmethakanbesel/smart-campaign-composer/internal/platform/jobs"
	"github.com/ahmethakanbesel/smart-campaign-composer/internal/platform/migrate"
	"github.com/ahmethakanbesel/smart-campaign-composer/internal/platform/testinfra"
)

func migrated(t *testing.T) testinfra.Postgres {
	t.Helper()
	pg := testinfra.StartPostgres(t)
	ctx := context.Background()
	log := slog.New(slog.DiscardHandler)
	if err := migrate.Postgres(ctx, pg.OwnerURL("sender"), schema.Migrations(), log); err != nil {
		t.Fatal(err)
	}
	if err := jobs.Migrate(ctx, pg.OwnerURL("sender"), "scc_app", log); err != nil {
		t.Fatal(err)
	}
	return pg
}

func TestSchemaFollowsTenancyRules(t *testing.T) {
	pg := migrated(t)
	testinfra.CheckTenancy(t, pg.OwnerURL("sender"), []string{"delivery_backlog"})
}
