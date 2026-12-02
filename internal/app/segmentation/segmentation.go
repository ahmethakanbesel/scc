// Package segmentation wires the segmentation binary: catalog, rule checking, previews, snapshots
// and intake on top of ClickHouse.
package segmentation

import (
	"context"
	"errors"
	"time"

	"github.com/go-redis/redis_rate/v10"

	"github.com/ahmethakanbesel/smart-campaign-composer/internal/domain/segmentation"
	httpapi "github.com/ahmethakanbesel/smart-campaign-composer/internal/httpapi/v1/segmentation"
	"github.com/ahmethakanbesel/smart-campaign-composer/internal/platform/httpx"
	"github.com/ahmethakanbesel/smart-campaign-composer/internal/platform/internaltoken"
	"github.com/ahmethakanbesel/smart-campaign-composer/internal/platform/run"
	"github.com/ahmethakanbesel/smart-campaign-composer/internal/platform/valkey"
	repository "github.com/ahmethakanbesel/smart-campaign-composer/internal/repository/segmentation"
	service "github.com/ahmethakanbesel/smart-campaign-composer/internal/service/segmentation"
)

// Languages content can be written in. The api manages which are enabled; the catalog lists all.
var Languages = []string{"tr", "en"}

// NewCatalog returns the catalog for cfg.
func NewCatalog(cfg *Config) *segmentation.Catalog {
	return segmentation.New(segmentation.Limits{
		MaxDepth: cfg.RuleMaxDepth, MaxConditions: cfg.RuleMaxConditions, MaxInValues: cfg.RuleMaxInValues, MaxAmount: 365,
	}, Languages)
}

// New builds the service's components.
func New(ctx context.Context, cfg *Config, env run.Env) ([]run.Component, error) {
	store, err := repository.Open(ctx, repository.Options{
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
	previews := service.NewReachService(store, repository.NewCache(rdb, env.Registry), service.ReachOptions{
		MaxConcurrency: cfg.PreviewMaxConcurrency, Timeout: cfg.PreviewTimeout, CacheTTL: cfg.PreviewCacheTTL, Samples: cfg.PreviewSampleSize,
	}, now)
	snapshots := service.NewSnapshotService(store, cfg.SnapshotMaxConcurrency, 10*time.Minute, now, env.Log)
	var writer service.Writer = store
	var closeKafka func()
	if cfg.IngestMode == "kafka" {
		kw, err := repository.NewKafkaWriter(cfg.KafkaBrokers, store, cfg.KafkaProduceTimeout, env.Registry)
		if err != nil {
			return nil, err
		}
		env.Ready("kafka", kw.Ping)
		writer, closeKafka = kw, kw.Close
	}
	intake := service.NewIngestService(writer, service.IngestLimits{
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
