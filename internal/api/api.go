// Package api wires the api service: sign-in, campaigns, the LLM composer and settings.
package api

import (
	"context"
	"net/http"
	"sync"
	"time"

	"github.com/ahmethakanbesel/smart-campaign-composer/internal/api/auth"
	"github.com/ahmethakanbesel/smart-campaign-composer/internal/api/campaign"
	"github.com/ahmethakanbesel/smart-campaign-composer/internal/api/composer"
	"github.com/ahmethakanbesel/smart-campaign-composer/internal/api/httpapi"
	"github.com/ahmethakanbesel/smart-campaign-composer/internal/api/ingestkeys"
	"github.com/ahmethakanbesel/smart-campaign-composer/internal/api/llm/anthropic"
	"github.com/ahmethakanbesel/smart-campaign-composer/internal/api/llm/guard"
	"github.com/ahmethakanbesel/smart-campaign-composer/internal/api/llm/recorder"
	"github.com/ahmethakanbesel/smart-campaign-composer/internal/api/members"
	"github.com/ahmethakanbesel/smart-campaign-composer/internal/api/pgstore"
	"github.com/ahmethakanbesel/smart-campaign-composer/internal/api/segclient"
	"github.com/ahmethakanbesel/smart-campaign-composer/internal/api/senderclient"
	"github.com/ahmethakanbesel/smart-campaign-composer/internal/api/settings"
	"github.com/ahmethakanbesel/smart-campaign-composer/internal/platform/breaker"
	"github.com/ahmethakanbesel/smart-campaign-composer/internal/platform/config"
	"github.com/ahmethakanbesel/smart-campaign-composer/internal/platform/httpx"
	"github.com/ahmethakanbesel/smart-campaign-composer/internal/platform/internaltoken"
	"github.com/ahmethakanbesel/smart-campaign-composer/internal/platform/jobs"
	"github.com/ahmethakanbesel/smart-campaign-composer/internal/platform/pg"
	"github.com/ahmethakanbesel/smart-campaign-composer/internal/platform/run"
	"github.com/ahmethakanbesel/smart-campaign-composer/internal/platform/valkey"
)

// New builds the service's components.
func New(ctx context.Context, cfg *Config, env run.Env) ([]run.Component, error) {
	now := time.Now
	db, err := pg.Open(ctx, cfg.DatabaseURL, cfg.DatabaseMaxConns, cfg.DatabaseMinConns)
	if err != nil {
		return nil, err
	}
	env.Ready("postgres", db.Ping)

	signer := internaltoken.New(cfg.AuthToken, time.Minute, now)
	seg, err := segclient.New(cfg.SegmentationURL, signer, env.Clients.Client("segmentation", cfg.ClientTimeout))
	if err != nil {
		return nil, err
	}
	rdb, err := valkey.Open(cfg.URL)
	if err != nil {
		return nil, err
	}
	env.Ready("valkey", valkey.Ping(rdb))
	breakers := breaker.New([]string{guard.Name}, breaker.Settings{ //nolint:contextcheck // the state-change hook has no context
		ConsecutiveFailures: cfg.ConsecutiveFailures, FailureRatio: cfg.FailureRatio, MinRequests: cfg.MinRequests,
		OpenTimeout: cfg.OpenTimeout, HalfOpenRequests: cfg.HalfOpenRequests, Shared: cfg.Shared, StateTTL: cfg.StateTTL, LockTTL: cfg.LockTTL,
	}, rdb, now, func(name, from, to string) {
		env.Log.WarnContext(ctx, "circuit breaker changed", "breaker", name, "from", from, "to", to)
	})
	breakers.Register(env.Registry)
	llm := guard.New(recorder.New(anthropic.New(anthropic.Options{
		APIKey: cfg.AnthropicAPIKey, BaseURL: cfg.AnthropicBaseURL, MaxRetries: cfg.LLMSDKMaxRetries,
		Timeout: cfg.LLMTimeout, Fallbacks: cfg.LLMFallbacks,
	}, now), db, cfg.LLMProvider, env.Registry, env.Log), breakers)
	comp := &lazyComposer{build: func(ctx context.Context) (*composer.Composer, error) {
		cat, err := seg.Catalog(ctx)
		if err != nil {
			return nil, err
		}
		return composer.New(llm, seg, cat, composer.Config{
			PlanModel: cfg.LLMModelPlan, PlanEffort: cfg.LLMEffortPlan, ContentModel: cfg.LLMModelContent, ContentEffort: cfg.LLMEffortContent,
			MaxTokens: cfg.LLMMaxTokens, MaxRetries: cfg.LLMValidationMaxRetries, MaxVariants: cfg.MaxVariants,
		})
	}}

	settingsStore := pgstore.NewSettingsStore(db)
	sender, err := senderclient.New(cfg.SenderURL, signer, env.Clients.Client("sender", cfg.ClientTimeout), settingsStore, now)
	if err != nil {
		return nil, err
	}
	runner, err := jobs.New(ctx, cfg.DatabaseURL, int32(cfg.OutboxWorkers+2), jobs.Config{ //nolint:gosec // small
		Queues:      map[string]int{campaign.HandoverQueue: cfg.OutboxWorkers},
		MaxAttempts: cfg.OutboxMaxAttempts,
		Backoff:     backoff(cfg.OutboxBackoffBase, cfg.OutboxBackoffMax),
		Logger:      env.Log,
		Registry:    env.Registry,
	})
	if err != nil {
		return nil, err
	}
	audit := pgstore.NewAuditStore(db, env.Log)
	campaigns := campaign.NewService(pgstore.NewCampaignStore(db, runner), comp.get, settingsStore, sender, audit, cfg.LLMMaxConcurrency, now)
	registerWorkers(runner, campaigns)
	authSvc := auth.NewService(pgstore.NewAuthStore(db), cfg.SessionTTL, now)
	keys := ingestkeys.NewService(pgstore.NewIngestKeyStore(db), now)
	idem := httpapi.NewIdempotency(pgstore.NewIdempotencyStore(db), cfg.IdempotencyTTL, now, env.Log, env.Registry)
	srv := httpapi.New(authSvc, campaigns, settings.NewService(settingsStore), seg, sender, keys, members.NewService(pgstore.NewMemberStore(db)), idem, httpapi.NewMetrics(env.Registry), audit, httpapi.Options{
		CookieSecure: cfg.CookieSecure, AllowScenario: env.Stage != config.Prod,
	}, env.Log)

	mux := http.NewServeMux()
	mux.Handle("POST /internal/ingest-keys/verify", httpapi.VerifyIngestKey(keys, internaltoken.New(cfg.AuthToken, 5*time.Minute, now), 5*time.Minute))
	mux.Handle("/u/", httpapi.NewUnsubscribe(cfg.UnsubscribeSigningKey, sender, cfg.UnsubscribeRatePerMinute, now))
	mux.Handle("/", srv.Handler())
	server := httpx.NewServer(cfg.HTTPAddr, httpx.Instrument(env.Registry, mux), cfg.Server)
	return []run.Component{
		func(ctx context.Context) error { return httpx.Serve(ctx, server, cfg.ShutdownTimeout) },
		retention(db, cfg.LLMCallsRetention, now, env.Log),
		runner.Run,
		func(ctx context.Context) error { <-ctx.Done(); db.Close(); return rdb.Close() },
	}, nil
}

// lazyComposer builds the composer on first use: it needs the segmentation catalog, which may not be
// reachable when the api starts. A failed build is retried on the next call.
type lazyComposer struct {
	mu    sync.Mutex
	c     *composer.Composer
	build func(ctx context.Context) (*composer.Composer, error)
}

func (l *lazyComposer) get(ctx context.Context) (campaign.Composer, error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.c != nil {
		return l.c, nil
	}
	c, err := l.build(ctx)
	if err != nil {
		return nil, err
	}
	l.c = c
	return c, nil
}
