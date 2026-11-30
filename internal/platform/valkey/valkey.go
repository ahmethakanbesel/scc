// Package valkey opens the Valkey client. Valkey holds only data we can lose (DECISIONS.md, 13).
package valkey

import (
	"context"
	"fmt"

	"github.com/redis/go-redis/v9"
)

// Open connects to url (redis://host:port/db).
func Open(url string) (*redis.Client, error) {
	opts, err := redis.ParseURL(url)
	if err != nil {
		return nil, fmt.Errorf("valkey url: %w", err)
	}
	return redis.NewClient(opts), nil
}

// Ping is a readiness check.
func Ping(c *redis.Client) func(ctx context.Context) error {
	return func(ctx context.Context) error { return c.Ping(ctx).Err() }
}
