package public

import service "github.com/ahmethakanbesel/smart-campaign-composer/internal/service/settings"

// SettingsHandlers are the tenant settings use cases the server needs.
type SettingsHandlers struct {
	settings *service.Service
}

// NewSettingsHandlers returns the settings handler set.
func NewSettingsHandlers(settings *service.Service) SettingsHandlers {
	return SettingsHandlers{settings: settings}
}
