// Package settings holds tenant settings that admins change at runtime: content languages, the
// fallback language, the time zone and quiet hours.
package settings

import (
	"context"
	"errors"
	"slices"
	"strings"
	"time"

	"github.com/google/uuid"

	"github.com/ahmethakanbesel/smart-campaign-composer/internal/api/access"
	"github.com/ahmethakanbesel/smart-campaign-composer/internal/platform/tenant"
)

// Supported content languages. Adding one needs prompts that speak it and catalog examples only.
var Supported = []string{"tr", "en"}

// Settings of one tenant.
type Settings struct {
	Languages  []string
	Fallback   string
	Timezone   string
	QuietStart string // "HH:MM" or empty
	QuietEnd   string
	Version    int
}

// Default settings for a new tenant.
func Default() Settings {
	return Settings{Languages: []string{"tr", "en"}, Fallback: "tr", Timezone: "Europe/Istanbul"}
}

// Errors.
var (
	ErrVersion    = errors.New("settings were changed by someone else")
	ErrNotAllowed = errors.New("only admins can change settings")
)

// InvalidError lists what is wrong, as codes for the UI.
type InvalidError struct{ Codes []string }

func (e *InvalidError) Error() string { return "invalid settings: " + strings.Join(e.Codes, ", ") }

// Validate checks the settings.
func (s Settings) Validate() error {
	var codes []string
	if len(s.Languages) == 0 {
		codes = append(codes, "languages_required")
	}
	for _, l := range s.Languages {
		if !slices.Contains(Supported, l) {
			codes = append(codes, "language_unsupported")
		}
	}
	if !slices.Contains(s.Languages, s.Fallback) {
		codes = append(codes, "fallback_not_enabled")
	}
	if _, err := time.LoadLocation(s.Timezone); err != nil || s.Timezone == "" {
		codes = append(codes, "timezone_unknown")
	}
	if (s.QuietStart == "") != (s.QuietEnd == "") {
		codes = append(codes, "quiet_hours_incomplete")
	}
	if len(codes) > 0 {
		return &InvalidError{Codes: codes}
	}
	return nil
}

// Store keeps settings.
type Store interface {
	Get(ctx context.Context, t tenant.ID) (Settings, error)
	Save(ctx context.Context, t tenant.ID, s Settings, by uuid.UUID) (Settings, error) // checks s.Version
}

// Service reads and changes settings.
type Service struct {
	store Store
}

// NewService returns the service.
func NewService(store Store) *Service { return &Service{store: store} }

// Get returns the tenant's settings.
func (s *Service) Get(ctx context.Context, t tenant.ID) (Settings, error) { return s.store.Get(ctx, t) }

// Update saves new settings. Only admins may.
func (s *Service) Update(ctx context.Context, t tenant.ID, m access.Membership, by uuid.UUID, next Settings) (Settings, error) {
	if !m.Can(access.ManageSettings) {
		return Settings{}, ErrNotAllowed
	}
	if err := next.Validate(); err != nil {
		return Settings{}, err
	}
	return s.store.Save(ctx, t, next, by)
}
