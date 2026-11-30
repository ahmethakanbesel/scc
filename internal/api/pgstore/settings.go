package pgstore

import (
	"context"
	"errors"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/ahmethakanbesel/smart-campaign-composer/internal/api/campaign"
	"github.com/ahmethakanbesel/smart-campaign-composer/internal/api/settings"
	"github.com/ahmethakanbesel/smart-campaign-composer/internal/platform/pg"
	"github.com/ahmethakanbesel/smart-campaign-composer/internal/platform/tenant"
)

var (
	_ settings.Store          = (*SettingsStore)(nil)
	_ campaign.SettingsSource = (*SettingsStore)(nil)
)

// SettingsStore keeps tenant settings.
type SettingsStore struct{ db *pg.DB }

// NewSettingsStore returns the store.
func NewSettingsStore(db *pg.DB) *SettingsStore { return &SettingsStore{db: db} }

// Get returns the settings, or the defaults when none were saved.
func (s *SettingsStore) Get(ctx context.Context, t tenant.ID) (settings.Settings, error) {
	st := settings.Default()
	err := s.db.InTenant(ctx, t, func(tx pg.Tx) error {
		return tx.QueryRow(ctx, `SELECT enabled_languages, fallback_language, timezone,
			COALESCE(to_char(quiet_hours_start, 'HH24:MI'), ''), COALESCE(to_char(quiet_hours_end, 'HH24:MI'), ''), version FROM settings`).
			Scan(&st.Languages, &st.Fallback, &st.Timezone, &st.QuietStart, &st.QuietEnd, &st.Version)
	})
	if errors.Is(err, pgx.ErrNoRows) {
		return settings.Default(), nil
	}
	return st, err
}

// Save writes settings when st.Version is the stored version (0 when none were saved).
func (s *SettingsStore) Save(ctx context.Context, t tenant.ID, st settings.Settings, by uuid.UUID) (settings.Settings, error) {
	quiet := func(v string) any {
		if v == "" {
			return nil
		}
		return v
	}
	err := s.db.InTenant(ctx, t, func(tx pg.Tx) error {
		tag, err := tx.Exec(ctx, `INSERT INTO settings (enabled_languages, fallback_language, timezone, quiet_hours_start, quiet_hours_end, version, updated_by, updated_at)
			VALUES ($1, $2, $3, $4, $5, 1, $6, now())
			ON CONFLICT (tenant_id) DO UPDATE SET enabled_languages = EXCLUDED.enabled_languages, fallback_language = EXCLUDED.fallback_language,
			  timezone = EXCLUDED.timezone, quiet_hours_start = EXCLUDED.quiet_hours_start, quiet_hours_end = EXCLUDED.quiet_hours_end,
			  version = settings.version + 1, updated_by = EXCLUDED.updated_by, updated_at = now()
			WHERE settings.version = $7`,
			st.Languages, st.Fallback, st.Timezone, quiet(st.QuietStart), quiet(st.QuietEnd), by, st.Version)
		if err != nil {
			return err
		}
		if tag.RowsAffected() == 0 {
			return settings.ErrVersion
		}
		return nil
	})
	if err != nil {
		return settings.Settings{}, err
	}
	return s.Get(ctx, t)
}

// ForCampaigns returns what a campaign needs.
func (s *SettingsStore) ForCampaigns(ctx context.Context, t tenant.ID) (campaign.Settings, error) {
	st, err := s.Get(ctx, t)
	return campaign.Settings{Languages: st.Languages, Timezone: st.Timezone}, err
}
