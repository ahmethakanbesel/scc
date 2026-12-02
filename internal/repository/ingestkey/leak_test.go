package ingestkey_test

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/ahmethakanbesel/smart-campaign-composer/internal/domain/auth"
	"github.com/ahmethakanbesel/smart-campaign-composer/internal/domain/ingestkey"
	repository "github.com/ahmethakanbesel/smart-campaign-composer/internal/repository/ingestkey"
	"github.com/ahmethakanbesel/smart-campaign-composer/internal/repository/schema/api/apitest"
	service "github.com/ahmethakanbesel/smart-campaign-composer/internal/service/ingestkey"
)

// TestIngestKeyStoreDoesntLeakAcrossTenants: tenant B can't list or revoke tenant A's ingest keys
// (DECISIONS.md, 32).
func TestIngestKeyStoreDoesntLeakAcrossTenants(t *testing.T) {
	ctx := context.Background()
	env := apitest.TwoTenants(t)
	keys := service.NewKeyService(repository.NewStore(env.DB), time.Now)
	admin := auth.Membership{Role: auth.Admin}
	keyA, _, err := keys.Create(ctx, env.A, admin, "A's key")
	if err != nil {
		t.Fatal(err)
	}
	tests := []struct {
		name string
		run  func() error
	}{
		{"ingest keys list", func() error {
			if l, _ := keys.List(ctx, env.B, admin); len(l) != 0 {
				return errors.New("B listed A's keys")
			}
			return nil
		}},
		{"ingest key revoke", func() error {
			if err := keys.Revoke(ctx, env.B, admin, keyA.ID); !errors.Is(err, ingestkey.ErrNotFound) {
				return errors.New("B revoked A's key")
			}
			return nil
		}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if err := tt.run(); err != nil {
				t.Error(err)
			}
		})
	}
}
