package auth_test

import (
	"context"
	"errors"
	"testing"

	"github.com/ahmethakanbesel/smart-campaign-composer/internal/domain/auth"
	repository "github.com/ahmethakanbesel/smart-campaign-composer/internal/repository/auth"
	"github.com/ahmethakanbesel/smart-campaign-composer/internal/repository/schema/api/apitest"
)

// TestMemberStoreDoesntLeakAcrossTenants: tenant B can't list, change or remove tenant A's members
// (DECISIONS.md, 32).
func TestMemberStoreDoesntLeakAcrossTenants(t *testing.T) {
	ctx := context.Background()
	env := apitest.TwoTenants(t)
	members := repository.NewMemberStore(env.DB)
	tests := []struct {
		name string
		run  func() error
	}{
		{"members list", func() error {
			l, _ := members.List(ctx, env.B)
			for _, m := range l {
				if m.UserID == env.UserA {
					return errors.New("B listed A's member")
				}
			}
			return nil
		}},
		{"member update", func() error {
			if err := members.Update(ctx, env.B, auth.Member{UserID: env.UserA, Role: auth.Viewer}); !errors.Is(err, auth.ErrNotFound) {
				return errors.New("B changed A's member")
			}
			return nil
		}},
		{"member remove", func() error {
			if err := members.Remove(ctx, env.B, env.UserA); !errors.Is(err, auth.ErrNotFound) {
				return errors.New("B removed A's member")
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
