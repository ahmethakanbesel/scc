// Package api wires the api service: sign-in, campaigns, the LLM composer and settings.
package api

import (
	"context"
	"errors"
	"sync"
	"time"

	"github.com/google/uuid"

	"github.com/ahmethakanbesel/smart-campaign-composer/internal/api/auth"
	"github.com/ahmethakanbesel/smart-campaign-composer/internal/api/campaign"
	"github.com/ahmethakanbesel/smart-campaign-composer/internal/api/composer"
	"github.com/ahmethakanbesel/smart-campaign-composer/internal/api/httpapi"
	"github.com/ahmethakanbesel/smart-campaign-composer/internal/api/llm/anthropic"
	"github.com/ahmethakanbesel/smart-campaign-composer/internal/api/llm/recorder"
	"github.com/ahmethakanbesel/smart-campaign-composer/internal/api/pgstore"
	"github.com/ahmethakanbesel/smart-campaign-composer/internal/api/segclient"
	"github.com/ahmethakanbesel/smart-campaign-composer/internal/api/settings"
	"github.com/ahmethakanbesel/smart-campaign-composer/internal/platform/config"
	"github.com/ahmethakanbesel/smart-campaign-composer/internal/platform/httpx"
	"github.com/ahmethakanbesel/smart-campaign-composer/internal/platform/internaltoken"
	"github.com/ahmethakanbesel/smart-campaign-composer/internal/platform/pg"
	"github.com/ahmethakanbesel/smart-campaign-composer/internal/platform/run"
	"github.com/ahmethakanbesel/smart-campaign-composer/internal/platform/tenant"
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
	seg, err := segclient.New(cfg.SegmentationURL, signer, cfg.ClientTimeout)
	if err != nil {
		return nil, err
	}
	llm := recorder.New(anthropic.New(anthropic.Options{
		APIKey: cfg.AnthropicAPIKey, BaseURL: cfg.AnthropicBaseURL, MaxRetries: cfg.LLMSDKMaxRetries,
		Timeout: cfg.LLMTimeout, Fallbacks: cfg.LLMFallbacks,
	}, now), db, cfg.LLMProvider, env.Registry, env.Log)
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
	campaigns := campaign.NewService(pgstore.NewCampaignStore(db), comp.get, settingsStore, noSender{},
		pgstore.NewAuditStore(db, env.Log), cfg.LLMMaxConcurrency, now)
	authSvc := auth.NewService(pgstore.NewAuthStore(db), cfg.SessionTTL, now)
	srv := httpapi.New(authSvc, campaigns, settings.NewService(settingsStore), seg, httpapi.Options{
		CookieSecure: cfg.CookieSecure, AllowScenario: env.Stage != config.Prod,
	}, env.Log)

	server := httpx.NewServer(cfg.HTTPAddr, srv.Handler(), cfg.Server)
	return []run.Component{
		func(ctx context.Context) error { return httpx.Serve(ctx, server, cfg.ShutdownTimeout) },
		func(ctx context.Context) error { <-ctx.Done(); db.Close(); return nil },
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

// noSender is used until the sender client is wired.
type noSender struct{}

var errNoSender = errors.New("sender is not configured")

func (noSender) Dispatch(context.Context, tenant.ID, *campaign.Campaign) (uuid.UUID, error) {
	return uuid.Nil, errNoSender
}
