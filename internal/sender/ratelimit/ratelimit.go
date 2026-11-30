// Package ratelimit is the per-channel send limit shared by every sender worker: a GCRA limiter in
// Valkey (DECISIONS.md, 18).
package ratelimit

import (
	"context"
	"time"

	"github.com/go-redis/redis_rate/v10"
	"github.com/redis/go-redis/v9"

	"github.com/ahmethakanbesel/smart-campaign-composer/internal/sender/delivery"
)

var _ delivery.Limiter = (*Limiter)(nil)

// Limiter allows perSecond messages per channel across the cluster.
type Limiter struct {
	l     *redis_rate.Limiter
	rates map[string]int
}

// New returns a limiter with a rate per channel.
func New(rdb *redis.Client, rates map[string]int) *Limiter {
	return &Limiter{l: redis_rate.NewLimiter(rdb), rates: rates}
}

// Take reserves one send; it returns how long to wait when the channel is at its limit.
func (l *Limiter) Take(ctx context.Context, channel string) (time.Duration, error) {
	rate := l.rates[channel]
	if rate <= 0 {
		return 0, nil
	}
	res, err := l.l.Allow(ctx, "scc:rate:"+channel, redis_rate.Limit{Rate: rate, Burst: max(rate/10, 1), Period: time.Second})
	if err != nil {
		return 0, err
	}
	if res.Allowed > 0 {
		return 0, nil
	}
	return res.RetryAfter, nil
}
