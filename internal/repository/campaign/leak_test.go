package campaign_test

import (
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/ahmethakanbesel/smart-campaign-composer/internal/domain/auth"
	"github.com/ahmethakanbesel/smart-campaign-composer/internal/domain/campaign"
	"github.com/ahmethakanbesel/smart-campaign-composer/internal/domain/composer"
	repository "github.com/ahmethakanbesel/smart-campaign-composer/internal/repository/campaign"
	"github.com/ahmethakanbesel/smart-campaign-composer/internal/repository/schema/api/apitest"
	service "github.com/ahmethakanbesel/smart-campaign-composer/internal/service/campaign"
)

// TestCampaignStoreDoesntLeakAcrossTenants: tenant B can't read, list, change or revise tenant A's
// campaigns (DECISIONS.md, 32).
func TestCampaignStoreDoesntLeakAcrossTenants(t *testing.T) {
	ctx := context.Background()
	env := apitest.TwoTenants(t)
	now := time.Now()
	campaigns := repository.NewStore(env.DB, failingEnqueuer{})
	c := campaign.New(uuid.New(), "brief", []string{"tr"}, env.UserA, now)
	if err := c.SetPlan(composer.Plan{Name: "A", Segment: json.RawMessage(`{}`), Channels: []string{"sms"}, Variants: []composer.Variant{{Key: "A", Weight: 100}}}, now); err != nil {
		t.Fatal(err)
	}
	if err := campaigns.Save(ctx, env.A, c, 0); err != nil {
		t.Fatal(err)
	}
	// The revision use cases load the campaign before any model call, so no composer is needed here.
	noComposer := func(context.Context) (service.Composer, error) { return nil, nil }
	svc := service.NewService(campaigns, noComposer, nil, nil, repository.NewAuditStore(env.DB, slog.New(slog.DiscardHandler)), 1, time.Now)
	actorB := campaign.Actor{UserID: env.UserB, Membership: auth.Membership{TenantID: env.B.UUID(), Role: auth.Admin, Channels: []string{"sms"}}}
	tb := env.B

	tests := []struct {
		name string
		run  func() error
	}{
		{"campaign get", func() error {
			if _, err := campaigns.Get(ctx, tb, c.ID()); !errors.Is(err, campaign.ErrNotFound) {
				return errors.New("B read A's campaign")
			}
			return nil
		}},
		{"campaign list", func() error {
			if l, _ := campaigns.List(ctx, tb, 10); len(l) != 0 {
				return errors.New("B listed A's campaign")
			}
			return nil
		}},
		{"campaign save", func() error {
			if err := campaigns.Save(ctx, tb, c, c.Version()); !errors.Is(err, campaign.ErrVersion) {
				return errors.New("B updated A's campaign")
			}
			return nil
		}},
		{"campaign launch", func() error {
			if err := campaigns.SaveLaunched(ctx, tb, c, c.Version()); !errors.Is(err, campaign.ErrVersion) {
				return errors.New("B launched A's campaign")
			}
			return nil
		}},
		{"campaign piece", func() error {
			if err := campaigns.SavePiece(ctx, tb, c.ID(), campaign.Piece{Key: campaign.Key{Channel: "sms", Language: "tr", Variant: "A"}}); err == nil {
				return errors.New("B wrote a piece into A's campaign")
			}
			return nil
		}},
		{"plan revision", func() error {
			if _, _, err := svc.ProposePlanRevision(ctx, tb, actorB, c.ID(), "add Ankara", ""); !errors.Is(err, campaign.ErrNotFound) {
				return errors.New("B revised A's plan")
			}
			return nil
		}},
		{"content revision", func() error {
			err := svc.ReviseContent(ctx, tb, actorB, c.ID(), nil, "shorter", "", func(service.Event, *service.Proposal) {})
			if !errors.Is(err, campaign.ErrNotFound) {
				return errors.New("B revised A's content")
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
	// And A still sees its own campaign.
	if _, err := campaigns.Get(ctx, env.A, c.ID()); err != nil {
		t.Errorf("A can't read its own campaign: %v", err)
	}
}
