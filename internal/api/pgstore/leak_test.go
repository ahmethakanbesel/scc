package pgstore_test

import (
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/ahmethakanbesel/smart-campaign-composer/internal/api/access"
	"github.com/ahmethakanbesel/smart-campaign-composer/internal/api/campaign"
	"github.com/ahmethakanbesel/smart-campaign-composer/internal/api/composer"
	"github.com/ahmethakanbesel/smart-campaign-composer/internal/api/ingestkeys"
	"github.com/ahmethakanbesel/smart-campaign-composer/internal/api/members"
	"github.com/ahmethakanbesel/smart-campaign-composer/internal/api/pgstore"
	"github.com/ahmethakanbesel/smart-campaign-composer/internal/api/settings"
	"github.com/ahmethakanbesel/smart-campaign-composer/internal/platform/migrate"
	"github.com/ahmethakanbesel/smart-campaign-composer/internal/platform/pg"
	"github.com/ahmethakanbesel/smart-campaign-composer/internal/platform/tenant"
	"github.com/ahmethakanbesel/smart-campaign-composer/internal/platform/testinfra"
)

// TestStoresDontLeakAcrossTenants: tenant B can't read, list, change or delete tenant A's data
// through any api store (DECISIONS.md, 32).
func TestStoresDontLeakAcrossTenants(t *testing.T) {
	ctx := context.Background()
	p := testinfra.StartPostgres(t)
	if err := migrate.Postgres(ctx, p.OwnerURL("api"), pgstore.Migrations(), slog.New(slog.DiscardHandler)); err != nil {
		t.Fatal(err)
	}
	a, b, userA, userB := uuid.New(), uuid.New(), uuid.New(), uuid.New()
	owner, err := pgx.Connect(ctx, p.OwnerURL("api"))
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = owner.Close(ctx) }()
	for _, q := range []struct {
		sql  string
		args []any
	}{
		{`INSERT INTO tenants (id, slug, name) VALUES ($1, 'tenant-a', 'A'), ($2, 'tenant-b', 'B')`, []any{a, b}},
		{`INSERT INTO users (id, email, name, password_hash) VALUES ($1, 'a@example.com', 'A', 'x'), ($2, 'b@example.com', 'B', 'x')`, []any{userA, userB}},
		{`INSERT INTO memberships (tenant_id, user_id, role, channels) VALUES ($1, $2, 'admin', '{sms}'), ($3, $4, 'admin', '{sms}')`, []any{a, userA, b, userB}},
	} {
		if _, err := owner.Exec(ctx, q.sql, q.args...); err != nil {
			t.Fatal(err)
		}
	}
	db, err := pg.Open(ctx, p.AppURL("api"), 4, 0)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	ta, tb := tenant.Trusted(a), tenant.Trusted(b)
	now := time.Now()

	// Tenant A's data.
	campaigns := pgstore.NewCampaignStore(db, failingEnqueuer{})
	c := campaign.New(uuid.New(), "brief", []string{"tr"}, userA, now)
	if err := c.SetPlan(composer.Plan{Name: "A", Segment: json.RawMessage(`{}`), Channels: []string{"sms"}, Variants: []composer.Variant{{Key: "A", Weight: 100}}}, now); err != nil {
		t.Fatal(err)
	}
	if err := campaigns.Save(ctx, ta, c, 0); err != nil {
		t.Fatal(err)
	}
	settingsStore := pgstore.NewSettingsStore(db)
	if _, err := settingsStore.Save(ctx, ta, settings.Settings{Languages: []string{"tr"}, Fallback: "tr", Timezone: "UTC"}, userA); err != nil {
		t.Fatal(err)
	}
	keys := ingestkeys.NewService(pgstore.NewIngestKeyStore(db), time.Now)
	keyA, _, err := keys.Create(ctx, ta, access.Membership{Role: access.Admin}, "A's key")
	if err != nil {
		t.Fatal(err)
	}
	memberStore := pgstore.NewMemberStore(db)
	// The revision use cases load the campaign before any model call, so no composer is needed here.
	noComposer := func(context.Context) (campaign.Composer, error) { return nil, nil }
	svc := campaign.NewService(campaigns, noComposer, nil, nil, pgstore.NewAuditStore(db, slog.New(slog.DiscardHandler)), 1, time.Now)
	actorB := campaign.Actor{UserID: userB, Membership: access.Membership{TenantID: b, Role: access.Admin, Channels: []string{"sms"}}}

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
			err := svc.ReviseContent(ctx, tb, actorB, c.ID(), nil, "shorter", "", func(campaign.Event, *campaign.Proposal) {})
			if !errors.Is(err, campaign.ErrNotFound) {
				return errors.New("B revised A's content")
			}
			return nil
		}},
		{"settings", func() error {
			if s, _ := settingsStore.Get(ctx, tb); s.Timezone == "UTC" {
				return errors.New("B read A's settings")
			}
			return nil
		}},
		{"ingest keys list", func() error {
			if l, _ := keys.List(ctx, tb, access.Membership{Role: access.Admin}); len(l) != 0 {
				return errors.New("B listed A's keys")
			}
			return nil
		}},
		{"ingest key revoke", func() error {
			if err := keys.Revoke(ctx, tb, access.Membership{Role: access.Admin}, keyA.ID); !errors.Is(err, ingestkeys.ErrNotFound) {
				return errors.New("B revoked A's key")
			}
			return nil
		}},
		{"members list", func() error {
			l, _ := memberStore.List(ctx, tb)
			for _, m := range l {
				if m.UserID == userA {
					return errors.New("B listed A's member")
				}
			}
			return nil
		}},
		{"member update", func() error {
			if err := memberStore.Update(ctx, tb, members.Member{UserID: userA, Role: access.Viewer}); !errors.Is(err, members.ErrNotFound) {
				return errors.New("B changed A's member")
			}
			return nil
		}},
		{"member remove", func() error {
			if err := memberStore.Remove(ctx, tb, userA); !errors.Is(err, members.ErrNotFound) {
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
	// And A still sees its own data.
	if _, err := campaigns.Get(ctx, ta, c.ID()); err != nil {
		t.Errorf("A can't read its own campaign: %v", err)
	}
}
