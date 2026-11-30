package api

import (
	"context"
	"log/slog"

	"github.com/ahmethakanbesel/smart-campaign-composer/internal/api/pgstore"
	"github.com/ahmethakanbesel/smart-campaign-composer/internal/platform/migrate"
)

// Migrate applies the api database migrations as the table owner.
func Migrate(ctx context.Context, cfg *Config, log *slog.Logger) error {
	return migrate.Postgres(ctx, cfg.MigrateDatabaseURL, pgstore.Migrations(), log)
}
