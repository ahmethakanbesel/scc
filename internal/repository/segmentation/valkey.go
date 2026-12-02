// The preview cache keeps recent reach results in Valkey, keyed by tenant and rule hash. It may lose
// entries at any time; a miss only costs a query.

package segmentation

import (
	"context"
	"encoding/json"
	"time"

	"github.com/ahmethakanbesel/smart-campaign-composer/internal/domain/segmentation"

	"github.com/prometheus/client_golang/prometheus"
	"github.com/redis/go-redis/v9"
)

// Cache is the Valkey adapter.
type Cache struct {
	rdb          *redis.Client
	hits, misses prometheus.Counter
}

// NewCache returns the cache.
func NewCache(rdb *redis.Client, reg prometheus.Registerer) *Cache {
	c := &Cache{
		rdb:    rdb,
		hits:   prometheus.NewCounter(prometheus.CounterOpts{Name: "scc_segment_preview_cache_hits_total", Help: "Previews answered from the cache."}),
		misses: prometheus.NewCounter(prometheus.CounterOpts{Name: "scc_segment_preview_cache_misses_total", Help: "Previews computed in ClickHouse."}),
	}
	reg.MustRegister(c.hits, c.misses)
	return c
}

// The version in the cacheKey changes with the cached shape, so an older entry is never read as the new one.
func cacheKey(k string) string { return "scc:preview:v2:" + k }

// Get returns a cached reach.
func (c *Cache) Get(ctx context.Context, k string) (segmentation.Reach, bool) {
	b, err := c.rdb.Get(ctx, cacheKey(k)).Bytes()
	var r segmentation.Reach
	if err != nil || json.Unmarshal(b, &r) != nil {
		c.misses.Inc()
		return r, false
	}
	c.hits.Inc()
	return r, true
}

// Set stores a reach; failures are ignored.
func (c *Cache) Set(ctx context.Context, k string, r segmentation.Reach, ttl time.Duration) {
	b, err := json.Marshal(r)
	if err == nil {
		_ = c.rdb.Set(ctx, cacheKey(k), b, ttl).Err()
	}
}
