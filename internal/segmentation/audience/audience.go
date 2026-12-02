// Package audience answers "how many customers does this rule reach?" for the plan screen.
package audience

import (
	"context"
	"errors"
	"time"

	"github.com/ahmethakanbesel/smart-campaign-composer/internal/platform/tenant"
	"github.com/ahmethakanbesel/smart-campaign-composer/internal/segmentation/rule"
)

// Reach is the size of a rule's audience at a point in time.
type Reach struct {
	Total      int64
	SMS        int64 // with SMS consent and a phone number
	Email      int64 // with email consent and an address
	Both       int64 // reachable on both channels (DECISIONS.md, 41)
	ByLanguage map[string]int64
	Samples    []Sample
	AsOf       time.Time
	Cached     bool
}

// Sample is a matching customer shown as an example. It never goes to the LLM.
type Sample struct {
	CustomerID uint64
	FirstName  string
	City       string
	Language   string
}

// Counter counts a rule's audience. It is implemented by the ClickHouse store.
type Counter interface {
	Reach(ctx context.Context, t tenant.ID, r rule.Rule, asOf time.Time, samples int) (Reach, error)
}

// Cache keeps recent results; it may lose entries at any time.
type Cache interface {
	Get(ctx context.Context, key string) (Reach, bool)
	Set(ctx context.Context, key string, r Reach, ttl time.Duration)
}

// ErrBusy is returned when too many previews are running and the caller gave up waiting.
var ErrBusy = errors.New("too many previews are running")

// Service runs previews with a concurrency limit, a timeout and a cache.
type Service struct {
	counter Counter
	cache   Cache
	slots   chan struct{}
	timeout time.Duration
	ttl     time.Duration
	samples int
	now     func() time.Time
}

// Options configure a Service.
type Options struct {
	MaxConcurrency int
	Timeout        time.Duration
	CacheTTL       time.Duration
	Samples        int
}

// NewService returns a preview service. cache may be nil.
func NewService(counter Counter, cache Cache, opts Options, now func() time.Time) *Service {
	return &Service{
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
func (s *Service) Preview(ctx context.Context, t tenant.ID, r rule.Rule, asOf *time.Time) (Reach, error) {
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
		return Reach{}, ErrBusy
	}

	reach, err := s.counter.Reach(ctx, t, r, at, s.samples)
	if err != nil {
		return Reach{}, err
	}
	reach.AsOf = at
	if asOf == nil && s.cache != nil {
		s.cache.Set(ctx, key, reach, s.ttl)
	}
	return reach, nil
}
