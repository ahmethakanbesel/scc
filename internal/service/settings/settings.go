// Package settings holds tenant settings that admins change at runtime: content languages, the
// fallback language, the time zone and quiet hours.
package settings

import (
	"context"

	"github.com/ahmethakanbesel/smart-campaign-composer/internal/domain/settings"

	"github.com/google/uuid"

	"github.com/ahmethakanbesel/smart-campaign-composer/internal/domain/auth"
	"github.com/ahmethakanbesel/smart-campaign-composer/internal/platform/tenant"
)

// Store keeps settings.
type Store interface {
	Get(ctx context.Context, t tenant.ID) (settings.Settings, error)
	Save(ctx context.Context, t tenant.ID, s settings.Settings, by uuid.UUID) (settings.Settings, error) // checks s.Version
}

// Service reads and changes settings.
type Service struct {
	store Store
	audit Auditor
}

// Auditor records who changed what.
type Auditor interface {
	Record(ctx context.Context, t tenant.ID, actor uuid.UUID, action, targetType, targetID string, details map[string]any)
}

// NewService returns the settings use cases. Every change is written to the audit log.
func NewService(store Store, audit Auditor) *Service { return &Service{store: store, audit: audit} }

// Get returns the tenant's settings.
func (s *Service) Get(ctx context.Context, t tenant.ID) (settings.Settings, error) {
	return s.store.Get(ctx, t)
}

// Update saves new settings. Only admins may.
func (s *Service) Update(ctx context.Context, t tenant.ID, m auth.Membership, by uuid.UUID, next settings.Settings) (settings.Settings, error) {
	if !m.Can(auth.ManageSettings) {
		return settings.Settings{}, settings.ErrNotAllowed
	}
	if err := next.Validate(); err != nil {
		return settings.Settings{}, err
	}
	before, err := s.store.Get(ctx, t)
	if err != nil {
		return settings.Settings{}, err
	}
	saved, err := s.store.Save(ctx, t, next, by)
	if err != nil {
		return settings.Settings{}, err
	}
	s.audit.Record(ctx, t, by, "settings.updated", "settings", t.String(), map[string]any{"before": audited(before), "after": audited(saved)})
	return saved, nil
}

// audited is what the audit log keeps of the settings: every value a change can touch.
func audited(st settings.Settings) map[string]any {
	return map[string]any{
		"languages": st.Languages, "fallback_language": st.Fallback, "timezone": st.Timezone,
		"quiet_hours_start": st.QuietStart, "quiet_hours_end": st.QuietEnd,
	}
}
