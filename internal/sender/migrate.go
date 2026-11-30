package sender

import (
	"context"
	"log/slog"

	"github.com/ahmethakanbesel/smart-campaign-composer/internal/platform/migrate"
	"github.com/ahmethakanbesel/smart-campaign-composer/internal/sender/pgstore"
)

// Migrate applies the sender database migrations as the table owner.
func Migrate(ctx context.Context, cfg *Config, log *slog.Logger) error {
	return migrate.Postgres(ctx, cfg.MigrateDatabaseURL, pgstore.Migrations(), log)
}
