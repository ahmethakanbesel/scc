package segmentation

import (
	"context"
	"fmt"
	"log/slog"
	"net/url"

	"github.com/ahmethakanbesel/smart-campaign-composer/internal/platform/migrate"
	"github.com/ahmethakanbesel/smart-campaign-composer/internal/segmentation/chstore"
	"github.com/ahmethakanbesel/smart-campaign-composer/internal/segmentation/kafkastore"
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
		if err := kafkastore.EnsureTopics(ctx, cfg.KafkaBrokers, cfg.KafkaPartitions); err != nil {
			return fmt.Errorf("kafka topics: %w", err)
		}
		log.InfoContext(ctx, "kafka topics ready", "topics", kafkastore.Topics, "partitions", cfg.KafkaPartitions)
	}
	return migrate.ClickHouse(ctx, dsn.String(), chstore.Migrations(), log)
}
