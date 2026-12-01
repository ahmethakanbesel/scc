// Package sender wires the sender service: dispatches, fan-out, the round-robin feeder, delivery
// workers, breakers, rate limits and provider callbacks.
package sender

import (
	"context"
	"time"

	"github.com/ahmethakanbesel/smart-campaign-composer/internal/platform/breaker"
	"github.com/ahmethakanbesel/smart-campaign-composer/internal/platform/httpx"
	"github.com/ahmethakanbesel/smart-campaign-composer/internal/platform/internaltoken"
	"github.com/ahmethakanbesel/smart-campaign-composer/internal/platform/jobs"
	"github.com/ahmethakanbesel/smart-campaign-composer/internal/platform/pg"
	"github.com/ahmethakanbesel/smart-campaign-composer/internal/platform/run"
	"github.com/ahmethakanbesel/smart-campaign-composer/internal/platform/valkey"
	"github.com/ahmethakanbesel/smart-campaign-composer/internal/sender/delivery"
	"github.com/ahmethakanbesel/smart-campaign-composer/internal/sender/fanout"
	"github.com/ahmethakanbesel/smart-campaign-composer/internal/sender/feeder"
	"github.com/ahmethakanbesel/smart-campaign-composer/internal/sender/httpapi"
	"github.com/ahmethakanbesel/smart-campaign-composer/internal/sender/optout"
	"github.com/ahmethakanbesel/smart-campaign-composer/internal/sender/pgstore"
	"github.com/ahmethakanbesel/smart-campaign-composer/internal/sender/providerclient"
	"github.com/ahmethakanbesel/smart-campaign-composer/internal/sender/ratelimit"
	"github.com/ahmethakanbesel/smart-campaign-composer/internal/sender/segclient"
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
			pgstore.ControlQueue: cfg.WorkersControl, delivery.Queue("sms"): cfg.WorkersSMS, delivery.Queue("email"): cfg.WorkersEmail,
			optout.Queue: cfg.WorkersCallbacks, "maintenance": cfg.WorkersMaintenance,
		},
		MaxAttempts: cfg.SendMaxAttempts,
		Backoff: func(attempt int) time.Duration {
			return delivery.Backoff(attempt, cfg.SendBackoffBase, cfg.SendBackoffMax, delivery.RandN)
		},
		Logger: env.Log,
	})
	if err != nil {
		return nil, err
	}
	store := pgstore.New(db, runner)

	signer := internaltoken.New(cfg.AuthToken, time.Minute, now)
	seg, err := segclient.New(cfg.SegmentationURL, signer, env.Clients.Client("segmentation", cfg.ClientTimeout),
		segclient.Retry{Attempts: cfg.RetryAttempts, Base: cfg.RetryBaseDelay, Max: cfg.RetryMaxDelay})
	if err != nil {
		return nil, err
	}
	met := newMetrics(env.Registry)
	fan := fanout.NewService(store, seg, fanout.Options{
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
	refs := delivery.NewRefSigner(cfg.AuthToken)
	del := delivery.NewDeliverer(store, providerclient.New(cfg.ProviderURL, cfg.ProviderAPIKey, env.Clients.Client("provider", cfg.ProviderTimeout), now),
		ratelimit.New(rdb, map[string]int{"sms": cfg.RateLimitSMS, "email": cfg.RateLimitEmail}), breakerAdapter{breakers}, seg, refs,
		delivery.Options{Deadline: cfg.SendDeadline, RetryAfterMax: cfg.RetryAfterMax, MinSnooze: 10 * time.Millisecond, ConsentRecheckAfter: cfg.ConsentRecheckAfter, Observer: met}, now)
	registerWorkers(runner, fan, del, seg)

	feed := feeder.New(store, feeder.Options{Channels: Channels, Interval: cfg.FeederInterval, Target: cfg.FeederQueueTarget, Quantum: cfg.FeederQuantum},
		now, env.Log, env.Registry)

	srv := httpapi.New(store, breakers, refs, httpapi.Options{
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

func (b breakerAdapter) Call(ctx context.Context, channel string, send func() delivery.Result) (delivery.Result, bool) {
	var res delivery.Result
	open := b.set.Execute(ctx, channel, func() bool {
		res = send()
		return (res.Class == delivery.Retryable && res.HTTPStatus != 429) || res.Class == delivery.Systemic
	})
	return res, open
}
