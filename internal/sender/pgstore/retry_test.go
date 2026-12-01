package pgstore_test

import (
	"context"
	"encoding/json"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/ahmethakanbesel/smart-campaign-composer/internal/platform/jobs"
	"github.com/ahmethakanbesel/smart-campaign-composer/internal/platform/pg"
	"github.com/ahmethakanbesel/smart-campaign-composer/internal/platform/tenant"
	"github.com/ahmethakanbesel/smart-campaign-composer/internal/sender/delivery"
	"github.com/ahmethakanbesel/smart-campaign-composer/internal/sender/dispatch"
	"github.com/ahmethakanbesel/smart-campaign-composer/internal/sender/fanout"
	"github.com/ahmethakanbesel/smart-campaign-composer/internal/sender/pgstore"
)

// TestRetry runs as the app role, whose column grants once made every manual retry fail.
func TestRetry(t *testing.T) {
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
	store := pgstore.New(db, runner)

	type row struct {
		status     string
		generation int
		created    time.Time
		queued     time.Time
	}
	load := func(tn tenant.ID, id uuid.UUID) row {
		var r row
		if err := db.InTenant(ctx, tn, func(tx pg.Tx) error {
			return tx.QueryRow(ctx, `SELECT status, generation, created_at, queued_at FROM messages WHERE id = $1`, id).
				Scan(&r.status, &r.generation, &r.created, &r.queued)
		}); err != nil {
			t.Fatal(err)
		}
		return r
	}
	dispatchStatus := func(tn tenant.ID, id uuid.UUID) string {
		d, err := store.Get(ctx, tn, id)
		if err != nil {
			t.Fatal(err)
		}
		return string(d.Status)
	}

	// One finished send per case, its only message ended with the given status.
	send := func(tn tenant.ID, final string) (dispatchID, messageID uuid.UUID) {
		earlier := time.Now().Add(-time.Hour)
		d, err := store.Create(ctx, tn, dispatch.FromState(dispatch.State{
			ID: uuid.New(), CampaignID: uuid.New(), Name: "c", Status: dispatch.Scheduled, Segment: json.RawMessage(`{}`),
			Channels: []string{"sms"}, Variants: []dispatch.Variant{{Key: "A", Weight: 100}}, Languages: []string{"tr"},
			FallbackLanguage: "tr", Timezone: "Europe/Istanbul", SendAt: earlier,
		}))
		if err != nil {
			t.Fatal(err)
		}
		if err := d.Start(earlier); err != nil {
			t.Fatal(err)
		}
		if err := store.Save(ctx, tn, d); err != nil {
			t.Fatal(err)
		}
		if err := d.Frozen(map[string]int64{"sms": 1}, earlier); err != nil {
			t.Fatal(err)
		}
		d.PageRead("sms", 1, true, earlier)
		messageID = uuid.New()
		if err := store.WritePage(ctx, tn, d, []fanout.NewMessage{{ID: messageID, CustomerID: 1, Channel: "sms", Language: "tr", Variant: "A",
			Contact: "+905550000000", Timezone: "Europe/Istanbul", Status: delivery.Queued}}, nil); err != nil {
			t.Fatal(err)
		}
		if err := store.Update(ctx, tn, messageID, delivery.Change{Status: final, LastError: "x"}, earlier); err != nil {
			t.Fatal(err)
		}
		if err := store.CompleteIfDone(ctx, tn, d.ID, earlier); err != nil {
			t.Fatal(err)
		}
		if got := dispatchStatus(tn, d.ID); got != "completed" {
			t.Fatalf("setup: dispatch is %s, want completed", got)
		}
		return d.ID, messageID
	}

	owner, other := tenant.Trusted(uuid.New()), tenant.Trusted(uuid.New())
	tests := []struct {
		name           string
		final          string
		caller         tenant.ID
		wantQueued     int
		wantStatus     string
		wantGeneration int
		wantDispatch   string
	}{
		{name: "rejected message gets a new generation", final: delivery.Failed, caller: owner, wantQueued: 1, wantStatus: "queued", wantGeneration: 1, wantDispatch: "sending"},
		{name: "unknown outcome keeps its generation", final: delivery.Dead, caller: owner, wantQueued: 1, wantStatus: "queued", wantGeneration: 0, wantDispatch: "sending"},
		{name: "undelivered message isn't retried", final: "undelivered", caller: owner, wantQueued: 0, wantStatus: "undelivered", wantGeneration: 0, wantDispatch: "completed"},
		{name: "another tenant can't retry", final: delivery.Failed, caller: other, wantQueued: 0, wantStatus: "failed", wantGeneration: 0, wantDispatch: "completed"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			dispatchID, messageID := send(owner, tt.final)
			before := load(owner, messageID)

			n, err := store.Retry(ctx, tt.caller, dispatchID, []uuid.UUID{messageID})
			if err != nil {
				t.Fatalf("Retry: %v", err)
			}

			after := load(owner, messageID)
			if n != tt.wantQueued || after.status != tt.wantStatus || after.generation-before.generation != tt.wantGeneration {
				t.Errorf("queued %d, status %s, generation +%d; want %d, %s, +%d",
					n, after.status, after.generation-before.generation, tt.wantQueued, tt.wantStatus, tt.wantGeneration)
			}
			if !after.created.Equal(before.created) {
				t.Errorf("created_at changed from %v to %v", before.created, after.created)
			}
			if restarted := after.queued.After(before.queued); restarted != (tt.wantQueued == 1) {
				t.Errorf("queued_at moved from %v to %v; want it moved only when retried", before.queued, after.queued)
			}
			if got := dispatchStatus(owner, dispatchID); got != tt.wantDispatch {
				t.Errorf("dispatch is %s, want %s", got, tt.wantDispatch)
			}
		})
	}
}
