// Package previewcache keeps recent reach results in Valkey, keyed by tenant and rule hash. It may lose
// entries at any time; a miss only costs a query.
package previewcache

import (
	"context"
	"encoding/json"
	"time"

	"github.com/prometheus/client_golang/prometheus"
	"github.com/redis/go-redis/v9"

	"github.com/ahmethakanbesel/smart-campaign-composer/internal/segmentation/audience"
)

var _ audience.Cache = (*Cache)(nil)

// Cache is the Valkey adapter.
type Cache struct {
	rdb          *redis.Client
	hits, misses prometheus.Counter
}

// New returns the cache.
func New(rdb *redis.Client, reg prometheus.Registerer) *Cache {
	c := &Cache{
		rdb:    rdb,
		hits:   prometheus.NewCounter(prometheus.CounterOpts{Name: "scc_segment_preview_cache_hits_total", Help: "Previews answered from the cache."}),
		misses: prometheus.NewCounter(prometheus.CounterOpts{Name: "scc_segment_preview_cache_misses_total", Help: "Previews computed in ClickHouse."}),
	}
	reg.MustRegister(c.hits, c.misses)
	return c
}

// The version in the key changes with the cached shape, so an older entry is never read as the new one.
func key(k string) string { return "scc:preview:v2:" + k }

// Get returns a cached reach.
func (c *Cache) Get(ctx context.Context, k string) (audience.Reach, bool) {
	b, err := c.rdb.Get(ctx, key(k)).Bytes()
	var r audience.Reach
	if err != nil || json.Unmarshal(b, &r) != nil {
		c.misses.Inc()
		return r, false
	}
	c.hits.Inc()
	return r, true
}

// Set stores a reach; failures are ignored.
func (c *Cache) Set(ctx context.Context, k string, r audience.Reach, ttl time.Duration) {
	b, err := json.Marshal(r)
	if err == nil {
		_ = c.rdb.Set(ctx, key(k), b, ttl).Err()
	}
}
