package api

import (
	"context"
	"math/rand/v2"
	"time"

	"github.com/ahmethakanbesel/smart-campaign-composer/internal/domain/campaign"
	"github.com/ahmethakanbesel/smart-campaign-composer/internal/platform/jobs"
	"github.com/ahmethakanbesel/smart-campaign-composer/internal/platform/tenant"
	service "github.com/ahmethakanbesel/smart-campaign-composer/internal/service/campaign"
)

// registerWorkers adds the api's jobs. The tenant comes from the job's arguments, written in the
// transaction that checked access (DECISIONS.md, 32).
func registerWorkers(r *jobs.Runner, campaigns *service.Service) {
	jobs.Register(r, func(ctx context.Context, j jobs.Job[campaign.HandoverJob]) error {
		t := tenant.Trusted(j.Args.Tenant)
		return campaigns.HandOver(tenant.With(ctx, t), t, j.Args.Campaign, j.LastAttempt())
	})
}

// backoff grows exponentially up to maxWait, with full jitter so retries after an outage spread out.
func backoff(base, maxWait time.Duration) func(attempt int) time.Duration {
	return func(attempt int) time.Duration {
		ceiling := maxWait
		if attempt < 30 && base<<attempt < maxWait {
			ceiling = base << attempt
		}
		return time.Duration(rand.Int64N(int64(ceiling) + 1)) //nolint:gosec // jitter, not security
	}
}
