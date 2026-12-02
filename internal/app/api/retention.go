package api

import (
	"context"
	"log/slog"
	"time"

	"github.com/ahmethakanbesel/smart-campaign-composer/internal/platform/pg"
	"github.com/ahmethakanbesel/smart-campaign-composer/internal/platform/tenant"
	repository "github.com/ahmethakanbesel/smart-campaign-composer/internal/repository/retention"
)

// retention deletes old LLM call logs (LLM_CALLS_RETENTION) and expired idempotency records every
// hour, tenant by tenant. Running it in several api processes is harmless.
func retention(db *pg.DB, keep time.Duration, now func() time.Time, log *slog.Logger) func(ctx context.Context) error {
	return func(ctx context.Context) error {
		tick := time.NewTicker(time.Hour)
		defer tick.Stop()
		for {
			ids, err := repository.Tenants(ctx, db)
			for _, id := range ids {
				n, perr := repository.Purge(ctx, db, tenant.Trusted(id), now().Add(-keep), now())
				if perr != nil {
					err = perr
					continue
				}
				if n > 0 {
					log.InfoContext(ctx, "old records deleted", "tenant", id, "rows", n)
				}
			}
			if err != nil && ctx.Err() == nil {
				log.WarnContext(ctx, "retention clean-up failed", "error", err)
			}
			select {
			case <-ctx.Done():
				return nil
			case <-tick.C:
			}
		}
	}
}
