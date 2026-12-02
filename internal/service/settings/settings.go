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
}

// NewService returns the service.
func NewService(store Store) *Service { return &Service{store: store} }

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
	return s.store.Save(ctx, t, next, by)
}
