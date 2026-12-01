// Package segmentation wires the segmentation service: catalog, rule checking, previews, snapshots
// and intake on top of ClickHouse.
package segmentation

import (
	"context"
	"errors"
	"time"

	"github.com/go-redis/redis_rate/v10"

	"github.com/ahmethakanbesel/smart-campaign-composer/internal/platform/httpx"
	"github.com/ahmethakanbesel/smart-campaign-composer/internal/platform/internaltoken"
	"github.com/ahmethakanbesel/smart-campaign-composer/internal/platform/run"
	"github.com/ahmethakanbesel/smart-campaign-composer/internal/platform/valkey"
	"github.com/ahmethakanbesel/smart-campaign-composer/internal/segmentation/audience"
	"github.com/ahmethakanbesel/smart-campaign-composer/internal/segmentation/catalog"
	"github.com/ahmethakanbesel/smart-campaign-composer/internal/segmentation/chstore"
	"github.com/ahmethakanbesel/smart-campaign-composer/internal/segmentation/httpapi"
	"github.com/ahmethakanbesel/smart-campaign-composer/internal/segmentation/ingest"
	"github.com/ahmethakanbesel/smart-campaign-composer/internal/segmentation/kafkastore"
	"github.com/ahmethakanbesel/smart-campaign-composer/internal/segmentation/previewcache"
	"github.com/ahmethakanbesel/smart-campaign-composer/internal/segmentation/snapshot"
)

// Languages content can be written in. The api manages which are enabled; the catalog lists all.
var Languages = []string{"tr", "en"}

// NewCatalog returns the catalog for cfg.
func NewCatalog(cfg *Config) *catalog.Catalog {
	return catalog.New(catalog.Limits{
		MaxDepth: cfg.RuleMaxDepth, MaxConditions: cfg.RuleMaxConditions, MaxInValues: cfg.RuleMaxInValues, MaxAmount: 365,
	}, Languages)
}

// New builds the service's components.
func New(ctx context.Context, cfg *Config, env run.Env) ([]run.Component, error) {
	store, err := chstore.Open(ctx, chstore.Options{
		Addr: cfg.ClickHouseAddr, Database: cfg.ClickHouseDatabase,
		User: cfg.ClickHouseUser, Password: cfg.ClickHousePassword,
		ReaderUser: cfg.ClickHouseReadonlyUser, ReaderPassword: cfg.ClickHouseReadonlyPassword,
		MaxExecutionTime: cfg.ClickHouseMaxExecutionTime, MaxRowsToRead: cfg.ClickHouseMaxRowsToRead,
		MaxMemoryUsage: cfg.ClickHouseMaxMemoryUsage, AsyncInsert: cfg.ClickHouseAsyncInsert,
	})
	if err != nil {
		return nil, err
	}
	env.Ready("clickhouse", store.Ping)

	now := time.Now
	rdb, err := valkey.Open(cfg.URL)
	if err != nil {
		return nil, err
	}
	env.Ready("valkey", valkey.Ping(rdb))
	cat := NewCatalog(cfg)
	previews := audience.NewService(store, previewcache.New(rdb, env.Registry), audience.Options{
		MaxConcurrency: cfg.PreviewMaxConcurrency, Timeout: cfg.PreviewTimeout, CacheTTL: cfg.PreviewCacheTTL, Samples: cfg.PreviewSampleSize,
	}, now)
	snapshots := snapshot.NewService(store, cfg.SnapshotMaxConcurrency, 10*time.Minute, now, env.Log)
	var writer ingest.Writer = store
	var closeKafka func()
	if cfg.IngestMode == "kafka" {
		kw, err := kafkastore.New(cfg.KafkaBrokers, store, cfg.KafkaProduceTimeout, env.Registry)
		if err != nil {
			return nil, err
		}
		env.Ready("kafka", kw.Ping)
		writer, closeKafka = kw, kw.Close
	}
	intake := ingest.NewService(writer, ingest.Limits{
		MaxProperties: cfg.IngestMaxProperties, FutureClamp: cfg.IngestFutureClamp, MaxEventAge: cfg.IngestMaxEventAge,
	}, now)
	signer := internaltoken.New(cfg.AuthToken, time.Minute, now)
	met := httpapi.NewMetrics(env.Registry)
	keys := httpapi.NewIngestAuth(cfg.APIURL, signer, redis_rate.NewLimiter(rdb), cfg.IngestRatePerSecond, cfg.IngestKeyCacheTTL, now, met)
	handler := httpapi.New(cat, previews, snapshots, intake, store, met, cfg.MembersPageMax, env.Log).Handler(signer, keys)
	srv := httpx.NewServer(cfg.HTTPAddr, httpx.Instrument(env.Registry, handler), cfg.Server)

	return []run.Component{
		func(ctx context.Context) error { return httpx.Serve(ctx, srv, cfg.ShutdownTimeout) },
		snapshots.Run,
		func(ctx context.Context) error {
			<-ctx.Done()
			if closeKafka != nil {
				closeKafka()
			}
			return errors.Join(store.Close(), rdb.Close())
		},
	}, nil
}
