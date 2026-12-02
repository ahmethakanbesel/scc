package api

import (
	httpapi "github.com/ahmethakanbesel/smart-campaign-composer/internal/httpapi/v1/public"
	"github.com/ahmethakanbesel/smart-campaign-composer/internal/platform/pg"
	repository "github.com/ahmethakanbesel/smart-campaign-composer/internal/repository/settings"
	service "github.com/ahmethakanbesel/smart-campaign-composer/internal/service/settings"
)

var _ service.Store = (*repository.Store)(nil)

func newSettingsStore(db *pg.DB) *repository.Store { return repository.NewStore(db) }

func settingsHandlers(store *repository.Store, audit service.Auditor) httpapi.SettingsHandlers {
	return httpapi.NewSettingsHandlers(service.NewService(store, audit))
}
