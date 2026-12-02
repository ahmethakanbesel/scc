// Package sender wires the sender binary: dispatches, fan-out, the round-robin feeder, delivery
// workers, breakers, rate limits and provider callbacks.
package sender

import (
	"context"
	"time"

	"github.com/ahmethakanbesel/smart-campaign-composer/internal/client/provider"
	"github.com/ahmethakanbesel/smart-campaign-composer/internal/client/segmentation"
	"github.com/ahmethakanbesel/smart-campaign-composer/internal/domain/sender"
	httpapi "github.com/ahmethakanbesel/smart-campaign-composer/internal/httpapi/v1/sender"
	"github.com/ahmethakanbesel/smart-campaign-composer/internal/platform/breaker"
	"github.com/ahmethakanbesel/smart-campaign-composer/internal/platform/httpx"
	"github.com/ahmethakanbesel/smart-campaign-composer/internal/platform/internaltoken"
	"github.com/ahmethakanbesel/smart-campaign-composer/internal/platform/jobs"
	"github.com/ahmethakanbesel/smart-campaign-composer/internal/platform/pg"
	"github.com/ahmethakanbesel/smart-campaign-composer/internal/platform/run"
	"github.com/ahmethakanbesel/smart-campaign-composer/internal/platform/valkey"
	repository "github.com/ahmethakanbesel/smart-campaign-composer/internal/repository/sender"
	service "github.com/ahmethakanbesel/smart-campaign-composer/internal/service/sender"
)

// Channels the sender delivers on.
var Channels = []string{"sms", "email"}

const feederLock = 0x5cc_f33d

// New builds the service's components.
func New(ctx context.Context, cfg *Config, env run.Env) ([]run.Component, error) {
	now := time.Now
	db, err := pg.Open(ctx, cfg.DatabaseURL, cfg.DatabaseMaxConns, cfg.DatabaseMinConns)
	if err != nil {
		return nil, err
	}
	env.Ready("postgres", db.Ping)
	rdb, err := valkey.Open(cfg.URL)
	if err != nil {
		return nil, err
	}
	env.Ready("valkey", valkey.Ping(rdb))

	runner, err := jobs.New(ctx, cfg.DatabaseURL, int32(cfg.WorkersSMS+cfg.WorkersEmail+cfg.WorkersControl+10), jobs.Config{ //nolint:gosec // small
		Queues: map[string]int{
			repository.ControlQueue: cfg.WorkersControl, sender.DeliveryQueue("sms"): cfg.WorkersSMS, sender.DeliveryQueue("email"): cfg.WorkersEmail,
			sender.OptoutQueue: cfg.WorkersCallbacks, "maintenance": cfg.WorkersMaintenance,
		},
		MaxAttempts: cfg.SendMaxAttempts,
		Backoff: func(attempt int) time.Duration {
			return sender.Backoff(attempt, cfg.SendBackoffBase, cfg.SendBackoffMax, sender.RandN)
		},
		Logger: env.Log,
	})
	if err != nil {
		return nil, err
	}
	store := repository.New(db, runner)

	signer := internaltoken.New(cfg.AuthToken, time.Minute, now)
	seg, err := segmentation.New(cfg.SegmentationURL, "sender", signer, env.Clients.Client("segmentation", cfg.ClientTimeout),
		segmentation.Retry{Attempts: cfg.RetryAttempts, Base: cfg.RetryBaseDelay, Max: cfg.RetryMaxDelay})
	if err != nil {
		return nil, err
	}
	met := newMetrics(env.Registry)
	fan := service.NewFanoutService(store, seg, service.FanoutOptions{
		OnMessage: met.written,
		PageSize:  cfg.FanoutPageSize, PollBase: cfg.SnapshotPollBase, PollMax: cfg.SnapshotPollMax,
		FreezeTimeout: 30 * time.Minute, LinkBase: cfg.TrackingBaseURL,
		UnsubscribeBase: cfg.PublicBaseURL, UnsubscribeKey: []byte(cfg.UnsubscribeSigningKey),
	}, now)

	breakerSettings := breaker.Settings{
		ConsecutiveFailures: cfg.ConsecutiveFailures, FailureRatio: cfg.FailureRatio, MinRequests: cfg.MinRequests,
		OpenTimeout: cfg.OpenTimeout, HalfOpenRequests: cfg.HalfOpenRequests, Shared: cfg.Shared, StateTTL: cfg.StateTTL, LockTTL: cfg.LockTTL,
	}
	onChange := func(name, from, to string) {
		env.Log.WarnContext(ctx, "circuit breaker changed", "channel", name, "from", from, "to", to)
	}
	breakers := breaker.New(Channels, breakerSettings, rdb, now, onChange) //nolint:contextcheck // the state-change hook has no context
	breakers.Register(env.Registry)
	refs := sender.NewRefSigner(cfg.AuthToken)
	del := service.NewDeliverer(store, provider.New(cfg.ProviderURL, cfg.ProviderAPIKey, env.Clients.Client("provider", cfg.ProviderTimeout), now),
		repository.NewLimiter(rdb, map[string]int{"sms": cfg.RateLimitSMS, "email": cfg.RateLimitEmail}), breakerAdapter{breakers}, seg, refs,
		service.DeliveryOptions{Deadline: cfg.SendDeadline, RetryAfterMax: cfg.RetryAfterMax, MinSnooze: 10 * time.Millisecond, ConsentRecheckAfter: cfg.ConsentRecheckAfter, Observer: met}, now)
	registerWorkers(runner, fan, del, seg)

	feed := service.NewFeeder(store, service.FeederOptions{Channels: Channels, Interval: cfg.FeederInterval, Target: cfg.FeederQueueTarget, Quantum: cfg.FeederQuantum},
		now, env.Log, env.Registry)

	srv := httpapi.New(service.NewDispatchService(store, now), breakers, refs, httpapi.Options{
		CallbackKey: cfg.CallbackSigningKey, CallbackMaxAge: cfg.CallbackMaxAge, CallbackMaxBody: cfg.CallbackMaxBodyBytes, Channels: Channels,
	}, now, env.Log, env.Registry)
	server := httpx.NewServer(cfg.HTTPAddr, httpx.Instrument(env.Registry, srv.Handler(signer)), cfg.Server)

	return []run.Component{
		func(ctx context.Context) error { return httpx.Serve(ctx, server, cfg.ShutdownTimeout) },
		runner.Run,
		func(ctx context.Context) error { return leader(ctx, db, feed.Run) },
		func(ctx context.Context) error { <-ctx.Done(); db.Close(); return rdb.Close() },
	}, nil
}

// leader runs fn while this process holds the feeder lock, and keeps trying to take it otherwise.
func leader(ctx context.Context, db *pg.DB, fn func(context.Context) error) error {
	for {
		if _, err := db.WithLock(ctx, feederLock, fn); err != nil && ctx.Err() == nil {
			_ = err // the lock connection broke; try again
		}
		select {
		case <-ctx.Done():
			return nil
		case <-time.After(2 * time.Second):
		}
	}
}

// breakerAdapter turns provider results into breaker failures: only temporary errors (except 429,
// which is the provider pacing us) and systemic errors count; a bad recipient says nothing about the
// provider's health.
type breakerAdapter struct{ set *breaker.Set }

func (b breakerAdapter) OpenFor(ctx context.Context, channel string) time.Duration {
	return b.set.OpenFor(ctx, channel)
}

func (b breakerAdapter) Call(ctx context.Context, channel string, send func() sender.Result) (sender.Result, bool) {
	var res sender.Result
	open := b.set.Execute(ctx, channel, func() bool {
		res = send()
		return (res.Class == sender.Retryable && res.HTTPStatus != 429) || res.Class == sender.Systemic
	})
	return res, open
}
