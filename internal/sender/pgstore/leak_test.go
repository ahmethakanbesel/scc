package pgstore_test

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/ahmethakanbesel/smart-campaign-composer/internal/platform/jobs"
	"github.com/ahmethakanbesel/smart-campaign-composer/internal/platform/pg"
	"github.com/ahmethakanbesel/smart-campaign-composer/internal/platform/tenant"
	"github.com/ahmethakanbesel/smart-campaign-composer/internal/sender/delivery"
	"github.com/ahmethakanbesel/smart-campaign-composer/internal/sender/dispatch"
	"github.com/ahmethakanbesel/smart-campaign-composer/internal/sender/fanout"
	"github.com/ahmethakanbesel/smart-campaign-composer/internal/sender/optout"
	"github.com/ahmethakanbesel/smart-campaign-composer/internal/sender/pgstore"
)

// TestStoreDoesntLeakAcrossTenants: tenant B can't read, list, change or control tenant A's sends,
// messages or suppressions through the sender store (DECISIONS.md, 32).
func TestStoreDoesntLeakAcrossTenants(t *testing.T) {
	p := migrated(t)
	ctx := context.Background()
	db, err := pg.Open(ctx, p.AppURL("sender"), 4, 0)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	runner, err := jobs.New(ctx, p.AppURL("sender"), 2, jobs.Config{Queues: map[string]int{"control": 1}, MaxAttempts: 3, Backoff: func(int) time.Duration { return time.Second }})
	if err != nil {
		t.Fatal(err)
	}
	jobs.Register(runner, func(context.Context, jobs.Job[fanout.FreezeJob]) error { return nil })
	jobs.Register(runner, func(context.Context, jobs.Job[fanout.PageJob]) error { return nil })
	jobs.Register(runner, func(context.Context, jobs.Job[delivery.Job]) error { return nil })
	jobs.Register(runner, func(context.Context, jobs.Job[optout.Job]) error { return nil })
	store := pgstore.New(db, runner)
	a, b := tenant.Trusted(uuid.New()), tenant.Trusted(uuid.New())
	now := time.Now()

	// Tenant A: a send with one sent message, and an opt-out of customer 1 on SMS.
	campaignID := uuid.New()
	d, err := store.Create(ctx, a, dispatch.FromState(dispatch.State{
		ID: uuid.New(), CampaignID: campaignID, Name: "c", Status: dispatch.Scheduled, Segment: json.RawMessage(`{}`),
		Channels: []string{"sms"}, Variants: []dispatch.Variant{{Key: "A", Weight: 100}}, Languages: []string{"tr"},
		FallbackLanguage: "tr", Timezone: "Europe/Istanbul", SendAt: now,
	}))
	if err != nil {
		t.Fatal(err)
	}
	if err := d.Start(now); err != nil {
		t.Fatal(err)
	}
	if err := d.Frozen(map[string]int64{"sms": 1}, now); err != nil {
		t.Fatal(err)
	}
	d.PageRead("sms", 1, true, now)
	messageID := uuid.New()
	if err := store.WritePage(ctx, a, d, []fanout.NewMessage{{ID: messageID, CustomerID: 1, Channel: "sms", Language: "tr", Variant: "A",
		Contact: "+905550000000", Timezone: "Europe/Istanbul", Status: delivery.Queued}}, nil); err != nil {
		t.Fatal(err)
	}
	if err := store.Update(ctx, a, messageID, delivery.Change{Status: delivery.Sent, ProviderMessageID: "p1"}, now); err != nil {
		t.Fatal(err)
	}
	if _, err := store.Suppress(ctx, a, 1, "sms", "unsubscribe_link"); err != nil {
		t.Fatal(err)
	}

	// Each case is one thing tenant B tries; it returns what leaked, or nil.
	tests := []struct {
		name string
		try  func() error
	}{
		{"get the send", func() error {
			_, err := store.Get(ctx, b, d.ID)
			return wantNotFound(err)
		}},
		{"find the send by campaign", func() error {
			_, err := store.ByCampaign(ctx, b, campaignID)
			return wantNotFound(err)
		}},
		{"read the send's numbers", func() error {
			st, err := store.Stats(ctx, b, d.ID, time.Minute)
			if err != nil || len(st.Counts) > 0 || len(st.Engagement) > 0 {
				return fmt.Errorf("stats %+v: %w", st.Counts, err)
			}
			return nil
		}},
		{"list the messages", func() error {
			rows, err := store.Messages(ctx, b, d.ID, nil, uuid.Nil, 10)
			if err != nil || len(rows) > 0 {
				return fmt.Errorf("listed %d messages: %w", len(rows), err)
			}
			return nil
		}},
		{"load a message for delivery", func() error {
			_, _, err := store.LoadForDelivery(ctx, b, messageID)
			if !errors.Is(err, pgstore.ErrMessageNotFound) {
				return fmt.Errorf("want ErrMessageNotFound: %w", err)
			}
			return nil
		}},
		{"change a message", func() error {
			return store.Update(ctx, b, messageID, delivery.Change{Status: delivery.Failed, LastError: "b"}, now)
		}},
		{"report a delivery", func() error {
			applied, err := store.ApplyCallback(ctx, b, pgstore.Callback{EventID: "b-1", MessageID: messageID, Status: "undelivered", At: now})
			if applied {
				return fmt.Errorf("callback applied: %w", err)
			}
			return nil
		}},
		{"pause the send", func() error {
			return store.PauseDispatch(ctx, b, d.ID, "b", now)
		}},
		{"cancel the send", func() error {
			_, err := store.Control(ctx, b, d.ID, func(d *dispatch.Dispatch) error { return d.Cancel(now) }, "cancel")
			return wantNotFound(err)
		}},
		{"see the opt-out", func() error {
			if found, err := store.Suppressed(ctx, b, 1, "sms"); found || err != nil {
				return fmt.Errorf("suppressed %v: %w", found, err)
			}
			return nil
		}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if err := tt.try(); err != nil {
				t.Error(err)
			}
		})
	}

	// Nothing tenant B did changed tenant A's data.
	got, err := store.Get(ctx, a, d.ID)
	if err != nil || got.Status != dispatch.Sending {
		t.Errorf("tenant A's send: %v, %v; want sending", got, err)
	}
	m, _, err := store.LoadForDelivery(ctx, a, messageID)
	if err != nil || m.Status != delivery.Sent {
		t.Errorf("tenant A's message: %q, %v; want sent", m.Status, err)
	}
	if found, err := store.Suppressed(ctx, a, 1, "sms"); !found || err != nil {
		t.Errorf("tenant A's opt-out: %v, %v; want it kept", found, err)
	}
}

func wantNotFound(err error) error {
	if !errors.Is(err, dispatch.ErrNotFound) {
		return fmt.Errorf("want dispatch.ErrNotFound: %w", err)
	}
	return nil
}
