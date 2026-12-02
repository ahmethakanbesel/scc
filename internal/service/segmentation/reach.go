// The reach preview: "how many customers does this rule reach?" for the plan screen.

package segmentation

import (
	"context"
	"errors"
	"time"

	"github.com/ahmethakanbesel/smart-campaign-composer/internal/domain/segmentation"
	"github.com/ahmethakanbesel/smart-campaign-composer/internal/platform/tenant"
)

// Counter counts a rule's audience. It is implemented by the ClickHouse store.
type Counter interface {
	Reach(ctx context.Context, t tenant.ID, r segmentation.Rule, asOf time.Time, samples int) (segmentation.Reach, error)
}

// Cache keeps recent results; it may lose entries at any time.
type Cache interface {
	Get(ctx context.Context, key string) (segmentation.Reach, bool)
	Set(ctx context.Context, key string, r segmentation.Reach, ttl time.Duration)
}

// ErrBusy is returned when too many previews are running and the caller gave up waiting.
var ErrBusy = errors.New("too many previews are running")

// ReachService runs previews with a concurrency limit, a timeout and a cache.
type ReachService struct {
	counter Counter
	cache   Cache
	slots   chan struct{}
	timeout time.Duration
	ttl     time.Duration
	samples int
	now     func() time.Time
}

// ReachOptions configure a Service.
type ReachOptions struct {
	MaxConcurrency int
	Timeout        time.Duration
	CacheTTL       time.Duration
	Samples        int
}

// NewReachService returns a preview service. cache may be nil.
func NewReachService(counter Counter, cache Cache, opts ReachOptions, now func() time.Time) *ReachService {
	return &ReachService{
		counter: counter,
		cache:   cache,
		slots:   make(chan struct{}, max(opts.MaxConcurrency, 1)),
		timeout: opts.Timeout,
		ttl:     opts.CacheTTL,
		samples: opts.Samples,
		now:     now,
	}
}

// Preview returns the reach of r. Without asOf, results are cached by tenant and rule hash and
// computed at the current time.
func (s *ReachService) Preview(ctx context.Context, t tenant.ID, r segmentation.Rule, asOf *time.Time) (segmentation.Reach, error) {
	key := t.String() + ":" + r.Hash()
	if asOf == nil && s.cache != nil {
		if hit, ok := s.cache.Get(ctx, key); ok {
			hit.Cached = true
			return hit, nil
		}
	}
	at := s.now().UTC()
	if asOf != nil {
		at = asOf.UTC()
	}

	ctx, cancel := context.WithTimeout(ctx, s.timeout)
	defer cancel()
	select {
	case s.slots <- struct{}{}:
		defer func() { <-s.slots }()
	case <-ctx.Done():
		return segmentation.Reach{}, ErrBusy
	}

	reach, err := s.counter.Reach(ctx, t, r, at, s.samples)
	if err != nil {
		return segmentation.Reach{}, err
	}
	reach.AsOf = at
	if asOf == nil && s.cache != nil {
		s.cache.Set(ctx, key, reach, s.ttl)
	}
	return reach, nil
}
