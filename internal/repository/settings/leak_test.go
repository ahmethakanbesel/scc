package settings_test

import (
	"context"
	"testing"

	"github.com/ahmethakanbesel/smart-campaign-composer/internal/domain/settings"
	"github.com/ahmethakanbesel/smart-campaign-composer/internal/repository/schema/api/apitest"
	repository "github.com/ahmethakanbesel/smart-campaign-composer/internal/repository/settings"
)

// TestSettingsStoreDoesntLeakAcrossTenants: tenant B doesn't read tenant A's settings
// (DECISIONS.md, 32).
func TestSettingsStoreDoesntLeakAcrossTenants(t *testing.T) {
	ctx := context.Background()
	env := apitest.TwoTenants(t)
	store := repository.NewStore(env.DB)
	if _, err := store.Save(ctx, env.A, settings.Settings{Languages: []string{"tr"}, Fallback: "tr", Timezone: "UTC"}, env.UserA); err != nil {
		t.Fatal(err)
	}
	if s, _ := store.Get(ctx, env.B); s.Timezone == "UTC" {
		t.Error("B read A's settings")
	}
	if s, err := store.Get(ctx, env.A); err != nil || s.Timezone != "UTC" {
		t.Errorf("A can't read its own settings: %v, %v", s, err)
	}
}
