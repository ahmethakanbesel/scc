package sender

import (
	"context"

	service "github.com/ahmethakanbesel/smart-campaign-composer/internal/service/sender"

	"github.com/ahmethakanbesel/smart-campaign-composer/internal/domain/sender"
	"github.com/ahmethakanbesel/smart-campaign-composer/internal/platform/jobs"
	"github.com/ahmethakanbesel/smart-campaign-composer/internal/platform/tenant"
)

// registerWorkers connects job kinds to use cases. The job carries the tenant; every handler runs
// with it in the context (DECISIONS.md, 32).
func registerWorkers(r *jobs.Runner, fan *service.FanoutService, del *service.Deliverer, consent service.Consent) {
	jobs.Register(r, func(ctx context.Context, j jobs.Job[sender.FreezeJob]) error {
		t := tenant.Trusted(j.Args.Tenant)
		wait, err := fan.Freeze(tenant.With(ctx, t), t, j.Args.Dispatch, j.Attempt)
		if err != nil {
			return err
		}
		if wait > 0 {
			return jobs.Snooze(wait)
		}
		return nil
	})
	jobs.Register(r, func(ctx context.Context, j jobs.Job[sender.PageJob]) error {
		t := tenant.Trusted(j.Args.Tenant)
		return fan.Page(tenant.With(ctx, t), t, j.Args.Dispatch, j.Args.Channel)
	})
	jobs.Register(r, func(ctx context.Context, j jobs.Job[sender.OptoutJob]) error {
		t := tenant.Trusted(j.Args.Tenant)
		return consent.Withdraw(tenant.With(ctx, t), t, j.Args.Customer, j.Args.Channel, j.Args.Source, j.Args.At)
	})
	jobs.Register(r, func(ctx context.Context, j jobs.Job[sender.DeliveryJob]) error {
		t := tenant.Trusted(j.Args.Tenant)
		out, err := del.Deliver(tenant.With(ctx, t), t, j.Args.Message, j.LastAttempt())
		switch {
		case err != nil:
			return err
		case out.Snooze > 0:
			return jobs.Snooze(out.Snooze)
		}
		return out.Retry
	})
}
