package segmentation

import (
	"context"
	"fmt"
	"log/slog"
	"net/url"

	schema "github.com/ahmethakanbesel/smart-campaign-composer/internal/repository/schema/segmentation"

	"github.com/ahmethakanbesel/smart-campaign-composer/internal/platform/migrate"
	repository "github.com/ahmethakanbesel/smart-campaign-composer/internal/repository/segmentation"
)

// Migrate applies the ClickHouse migrations as the writer user.
func Migrate(ctx context.Context, cfg *Config, log *slog.Logger) error {
	dsn := url.URL{
		Scheme: "clickhouse",
		User:   url.UserPassword(cfg.ClickHouseUser, cfg.ClickHousePassword),
		Host:   cfg.ClickHouseAddr,
		Path:   "/" + cfg.ClickHouseDatabase,
	}
	if cfg.IngestMode == "kafka" {
		if err := repository.EnsureTopics(ctx, cfg.KafkaBrokers, cfg.KafkaPartitions); err != nil {
			return fmt.Errorf("kafka topics: %w", err)
		}
		log.InfoContext(ctx, "kafka topics ready", "topics", repository.Topics, "partitions", cfg.KafkaPartitions)
	}
	return migrate.ClickHouse(ctx, dsn.String(), schema.Migrations(), log)
}
