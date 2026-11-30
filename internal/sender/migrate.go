package sender

import (
	"context"
	"log/slog"

	"github.com/ahmethakanbesel/smart-campaign-composer/internal/platform/jobs"
	"github.com/ahmethakanbesel/smart-campaign-composer/internal/platform/migrate"
	"github.com/ahmethakanbesel/smart-campaign-composer/internal/sender/pgstore"
)

// Migrate applies the sender database migrations and River's, as the table owner.
func Migrate(ctx context.Context, cfg *Config, log *slog.Logger) error {
	if err := migrate.Postgres(ctx, cfg.MigrateDatabaseURL, pgstore.Migrations(), log); err != nil {
		return err
	}
	return jobs.Migrate(ctx, cfg.MigrateDatabaseURL, "scc_app", log)
}
