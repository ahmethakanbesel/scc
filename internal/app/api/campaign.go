package api

import (
	"context"
	"log/slog"
	"time"

	"github.com/ahmethakanbesel/smart-campaign-composer/internal/client/sender"
	"github.com/ahmethakanbesel/smart-campaign-composer/internal/platform/jobs"
	"github.com/ahmethakanbesel/smart-campaign-composer/internal/platform/pg"
	repository "github.com/ahmethakanbesel/smart-campaign-composer/internal/repository/campaign"
	service "github.com/ahmethakanbesel/smart-campaign-composer/internal/service/campaign"
)

var (
	_ service.Store      = (*repository.Store)(nil)
	_ service.Auditor    = (*repository.AuditStore)(nil)
	_ service.Dispatcher = (*sender.Client)(nil)
)

func newAuditStore(db *pg.DB, log *slog.Logger) *repository.AuditStore {
	return repository.NewAuditStore(db, log)
}

func newCampaigns(db *pg.DB, runner *jobs.Runner, comp func(context.Context) (service.Composer, error), settings service.SettingsSource,
	dispatcher service.Dispatcher, audit service.Auditor, concurrency int, now func() time.Time,
) *service.Service {
	return service.NewService(repository.NewStore(db, runner), comp, settings, dispatcher, audit, concurrency, now)
}

// composerFunc turns the lazy composer's getter into the one the campaign use cases take. The
// compiler checks that the composer implements what they need.
func composerFunc[C service.Composer](get func(context.Context) (C, error)) func(context.Context) (service.Composer, error) {
	return func(ctx context.Context) (service.Composer, error) {
		c, err := get(ctx)
		if err != nil {
			return nil, err
		}
		return c, nil
	}
}
