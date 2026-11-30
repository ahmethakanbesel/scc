// Package seed fills the stack with synthetic tenants, users, customers, events and consent.
package seed

import (
	"context"
	"log/slog"
)

// Run seeds the stack. It is safe to run more than once.
func Run(ctx context.Context, _ *Config, log *slog.Logger) error {
	log.InfoContext(ctx, "nothing to seed yet")
	return nil
}
