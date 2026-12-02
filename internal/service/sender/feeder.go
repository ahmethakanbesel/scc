// The feeder admits queued messages into the delivery queues round robin across tenants, keeping
// only a short queue of ready jobs per channel (DECISIONS.md, 36). One sender process runs it at a
// time.

package sender

import (
	"context"
	"log/slog"
	"time"

	"github.com/google/uuid"
	"github.com/prometheus/client_golang/prometheus"

	"github.com/ahmethakanbesel/smart-campaign-composer/internal/platform/tenant"
)

// FeederStore is what the feeder reads and writes.
type FeederStore interface {
	// Ready counts delivery jobs of a channel that are available or running.
	Ready(ctx context.Context, channel string) (int, error)
	// Waiting lists tenants with work for a channel, least recently served first.
	Waiting(ctx context.Context, channel string) ([]uuid.UUID, error)
	// Admit creates delivery jobs for up to n of a tenant's oldest unadmitted messages and returns
	// how many it admitted.
	Admit(ctx context.Context, t tenant.ID, channel string, n int, now time.Time) (int, error)
	// Served records a turn; Drop removes a tenant with nothing left, unless new work arrived after
	// since.
	Served(ctx context.Context, channel string, t uuid.UUID, now time.Time) error
	Drop(ctx context.Context, channel string, t uuid.UUID, since time.Time) error
}

// FeederOptions size the feeder.
type FeederOptions struct {
	Channels []string
	Interval time.Duration
	Target   int
	Quantum  int
}

// Feeder is the round-robin admission loop.
type Feeder struct {
	store    FeederStore
	opts     FeederOptions
	now      func() time.Time
	log      *slog.Logger
	admitted *prometheus.CounterVec
	waiting  *prometheus.GaugeVec
}

// NewFeeder returns a feeder.
func NewFeeder(store FeederStore, opts FeederOptions, now func() time.Time, log *slog.Logger, reg prometheus.Registerer) *Feeder {
	f := &Feeder{
		store: store, opts: opts, now: now, log: log,
		admitted: prometheus.NewCounterVec(prometheus.CounterOpts{Name: "scc_feeder_admitted_total", Help: "Delivery jobs created by the feeder."}, []string{"channel"}),
		waiting:  prometheus.NewGaugeVec(prometheus.GaugeOpts{Name: "scc_feeder_tenants_waiting", Help: "Tenants with messages waiting for admission."}, []string{"channel"}),
	}
	reg.MustRegister(f.admitted, f.waiting)
	return f
}

// Run ticks until ctx ends.
func (f *Feeder) Run(ctx context.Context) error {
	t := time.NewTicker(f.opts.Interval)
	defer t.Stop()
	for {
		for _, ch := range f.opts.Channels {
			if err := f.Tick(ctx, ch); err != nil && ctx.Err() == nil {
				f.log.WarnContext(ctx, "feeder tick failed", "channel", ch, "error", err)
			}
		}
		select {
		case <-ctx.Done():
			return nil
		case <-t.C:
		}
	}
}

// Tick fills one channel's ready queue: up to Quantum messages per tenant per turn, tenants in
// least-recently-served order, until the queue holds Target jobs or nobody has work.
func (f *Feeder) Tick(ctx context.Context, channel string) error {
	started := f.now()
	ready, err := f.store.Ready(ctx, channel)
	if err != nil {
		return err
	}
	free := f.opts.Target - ready
	if free <= 0 {
		return nil
	}
	tenants, err := f.store.Waiting(ctx, channel)
	if err != nil {
		return err
	}
	f.waiting.WithLabelValues(channel).Set(float64(len(tenants)))
	active := tenants
	for free > 0 && len(active) > 0 {
		var still []uuid.UUID
		for _, id := range active {
			if free <= 0 {
				break
			}
			n, err := f.store.Admit(ctx, tenant.Trusted(id), channel, min(f.opts.Quantum, free), f.now())
			if err != nil {
				return err
			}
			if n == 0 {
				if err := f.store.Drop(ctx, channel, id, started); err != nil {
					return err
				}
				continue
			}
			free -= n
			f.admitted.WithLabelValues(channel).Add(float64(n))
			if err := f.store.Served(ctx, channel, id, f.now()); err != nil {
				return err
			}
			still = append(still, id)
		}
		active = still
	}
	return nil
}
