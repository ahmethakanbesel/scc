package public

import (
	"context"
	"log/slog"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/ahmethakanbesel/smart-campaign-composer/internal/domain/auth"
	"github.com/ahmethakanbesel/smart-campaign-composer/internal/domain/campaign"
	api "github.com/ahmethakanbesel/smart-campaign-composer/internal/gen/publicapi"
	snd "github.com/ahmethakanbesel/smart-campaign-composer/internal/gen/senderapi"
	"github.com/ahmethakanbesel/smart-campaign-composer/internal/platform/pg"
	"github.com/ahmethakanbesel/smart-campaign-composer/internal/platform/tenant"
	repository "github.com/ahmethakanbesel/smart-campaign-composer/internal/repository/campaign"
	"github.com/ahmethakanbesel/smart-campaign-composer/internal/repository/schema/api/apitest"
	service "github.com/ahmethakanbesel/smart-campaign-composer/internal/service/campaign"
)

// failedMessages stands in for the sender service: it serves the failed messages of a dispatch.
type failedMessages struct {
	Sender
	msgs []snd.Message
}

func (f failedMessages) Messages(context.Context, uuid.UUID, []string, *uuid.UUID, int) ([]snd.Message, error) {
	return f.msgs, nil
}

// TestExportIsAudited: exporting failed recipients writes who exported which campaign, and how many
// rows, to the audit log (FEATURES.md, F11).
func TestExportIsAudited(t *testing.T) {
	ctx := context.Background()
	env := apitest.TwoTenants(t)
	now := time.Now()
	store := repository.NewStore(env.DB, nil)
	audit := repository.NewAuditStore(env.DB, slog.New(slog.DiscardHandler))

	// A launched campaign whose dispatch has two failed messages.
	c := campaign.New(uuid.New(), "brief", []string{"tr"}, env.UserA, now)
	if err := store.Save(ctx, env.A, c, 0); err != nil {
		t.Fatal(err)
	}
	st := c.State()
	dispatchID := uuid.New()
	st.Status, st.DispatchID = campaign.Launched, &dispatchID
	if err := store.Save(ctx, env.A, campaign.FromState(st), c.Version()); err != nil {
		t.Fatal(err)
	}
	msgs := []snd.Message{
		{Id: uuid.New(), CustomerId: 1, Channel: "sms", Language: "tr", Variant: "A", Status: "failed", Attempts: 1, UpdatedAt: now},
		{Id: uuid.New(), CustomerId: 2, Channel: "sms", Language: "tr", Variant: "A", Status: "dead", Attempts: 5, UpdatedAt: now},
	}
	svc := service.NewService(store, nil, nil, nil, audit, 1, time.Now)
	srv := New(Handlers{Campaigns: NewCampaignHandlers(svc, audit)}, nil, failedMessages{msgs: msgs}, nil, nil, Options{}, slog.New(slog.DiscardHandler))

	actor := campaign.Actor{UserID: env.UserA, Membership: auth.Membership{TenantID: env.A.UUID(), Role: auth.Viewer}}
	reqCtx := context.WithValue(tenant.With(ctx, env.A), actorKey, actor)
	resp, err := srv.ExportFailed(reqCtx, api.ExportFailedRequestObject{CampaignId: c.ID()})
	if err != nil {
		t.Fatal(err)
	}
	csv, ok := resp.(api.ExportFailed200TextcsvResponse)
	if !ok || !strings.Contains(csv.Body.(interface{ String() string }).String(), msgs[1].Id.String()) {
		t.Fatalf("response = %#v, want the CSV with both messages", resp)
	}

	var gotActor uuid.UUID
	var target, rows string
	if err := env.DB.InTenant(ctx, env.A, func(tx pg.Tx) error {
		return tx.QueryRow(ctx, `SELECT actor_id, target_id, details->>'rows' FROM audit_log WHERE action = 'messages.exported'`).Scan(&gotActor, &target, &rows)
	}); err != nil {
		t.Fatalf("no audit entry for the export: %v", err)
	}
	if gotActor != env.UserA || target != c.ID().String() || rows != "2" {
		t.Errorf("audit entry = actor %s, campaign %s, rows %s; want %s, %s, 2", gotActor, target, rows, env.UserA, c.ID())
	}
}
