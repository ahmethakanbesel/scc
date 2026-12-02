// Package api wires the api binary: sign-in, campaigns, the LLM composer and settings. Each area is
// built in its own file (auth.go, campaign.go, composer.go, settings.go, ingestkey.go,
// idempotency.go), which imports only that area's use cases and storage (DECISIONS.md, 42).
package api

import (
	"context"
	"net/http"
	"time"

	"github.com/ahmethakanbesel/smart-campaign-composer/internal/client/llm/anthropic"
	"github.com/ahmethakanbesel/smart-campaign-composer/internal/client/llm/guard"
	"github.com/ahmethakanbesel/smart-campaign-composer/internal/client/llm/recorder"
	"github.com/ahmethakanbesel/smart-campaign-composer/internal/client/segmentation"
	"github.com/ahmethakanbesel/smart-campaign-composer/internal/client/sender"
	"github.com/ahmethakanbesel/smart-campaign-composer/internal/domain/campaign"
	httpapi "github.com/ahmethakanbesel/smart-campaign-composer/internal/httpapi/v1/public"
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
	seg, err := segmentation.New(cfg.SegmentationURL, "api", signer, env.Clients.Client("segmentation", cfg.ClientTimeout), segmentation.Retry{})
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
	comp := newComposer(llm, seg, cfg)

	settingsStore := newSettingsStore(db)
	senderClient, err := sender.New(cfg.SenderURL, signer, env.Clients.Client("sender", cfg.ClientTimeout), settingsStore, now)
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
	audit := newAuditStore(db, env.Log)
	campaigns := newCampaigns(db, runner, composerFunc(comp.get), settingsStore, senderClient, audit, cfg.LLMMaxConcurrency, now)
	registerWorkers(runner, campaigns)
	keys := newKeys(db, now)
	srv := httpapi.New(httpapi.Handlers{
		Auth:      authHandlers(db, cfg.SessionTTL, now),
		Campaigns: httpapi.NewCampaignHandlers(campaigns, audit),
		Settings:  settingsHandlers(settingsStore, audit),
		Keys:      httpapi.NewKeyHandlers(keys),
	}, seg, senderClient, newIdempotency(db, cfg.IdempotencyTTL, now, env), httpapi.NewMetrics(env.Registry), httpapi.Options{
		CookieSecure: cfg.CookieSecure, AllowScenario: env.Stage != config.Prod,
	}, env.Log)

	mux := http.NewServeMux()
	mux.Handle("POST /internal/ingest-keys/verify", httpapi.VerifyIngestKey(keys, internaltoken.New(cfg.AuthToken, 5*time.Minute, now), 5*time.Minute))
	mux.Handle("/u/", httpapi.NewUnsubscribe(cfg.UnsubscribeSigningKey, senderClient, cfg.UnsubscribeRatePerMinute, now))
	mux.Handle("/", srv.Handler())
	server := httpx.NewServer(cfg.HTTPAddr, httpx.Instrument(env.Registry, mux), cfg.Server)
	return []run.Component{
		func(ctx context.Context) error { return httpx.Serve(ctx, server, cfg.ShutdownTimeout) },
		retention(db, cfg.LLMCallsRetention, now, env.Log),
		runner.Run,
		func(ctx context.Context) error { <-ctx.Done(); db.Close(); return rdb.Close() },
	}, nil
}
