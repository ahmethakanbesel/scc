package api

import (
	"context"
	"log/slog"

	"github.com/ahmethakanbesel/smart-campaign-composer/internal/platform/jobs"
	"github.com/ahmethakanbesel/smart-campaign-composer/internal/platform/migrate"
	schema "github.com/ahmethakanbesel/smart-campaign-composer/internal/repository/schema/api"
)

// Migrate applies the api database migrations and River's tables as the table owner.
func Migrate(ctx context.Context, cfg *Config, log *slog.Logger) error {
	if err := migrate.Postgres(ctx, cfg.MigrateDatabaseURL, schema.Migrations(), log); err != nil {
		return err
	}
	return jobs.Migrate(ctx, cfg.MigrateDatabaseURL, "scc_app", log)
}
