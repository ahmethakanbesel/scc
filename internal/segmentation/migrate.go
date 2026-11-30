package segmentation

import (
	"context"
	"log/slog"
	"net/url"

	"github.com/ahmethakanbesel/smart-campaign-composer/internal/platform/migrate"
	"github.com/ahmethakanbesel/smart-campaign-composer/internal/segmentation/chstore"
)

// Migrate applies the ClickHouse migrations as the writer user.
func Migrate(ctx context.Context, cfg *Config, log *slog.Logger) error {
	dsn := url.URL{
		Scheme: "clickhouse",
		User:   url.UserPassword(cfg.ClickHouseUser, cfg.ClickHousePassword),
		Host:   cfg.ClickHouseAddr,
		Path:   "/" + cfg.ClickHouseDatabase,
	}
	return migrate.ClickHouse(ctx, dsn.String(), chstore.Migrations(), log)
}
