package pgstore_test

import (
	"context"
	"encoding/json"
	"log/slog"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/prometheus/client_golang/prometheus"

	"github.com/ahmethakanbesel/smart-campaign-composer/internal/platform/jobs"
	"github.com/ahmethakanbesel/smart-campaign-composer/internal/platform/pg"
	"github.com/ahmethakanbesel/smart-campaign-composer/internal/platform/tenant"
	"github.com/ahmethakanbesel/smart-campaign-composer/internal/sender/delivery"
	"github.com/ahmethakanbesel/smart-campaign-composer/internal/sender/dispatch"
	"github.com/ahmethakanbesel/smart-campaign-composer/internal/sender/fanout"
	"github.com/ahmethakanbesel/smart-campaign-composer/internal/sender/feeder"
	"github.com/ahmethakanbesel/smart-campaign-composer/internal/sender/pgstore"
)

// TestFeederIsFairAcrossTenants checks DECISIONS.md, 36: tenant A has a large send queued before
// tenant B's small one; B's messages must be admitted within the first feeder rounds, interleaved with
// A's, not after all of A's.
func TestFeederIsFairAcrossTenants(t *testing.T) {
	p := migrated(t)
	ctx := context.Background()
	db, err := pg.Open(ctx, p.AppURL("sender"), 8, 0)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	runner, err := jobs.New(ctx, p.AppURL("sender"), 4, jobs.Config{Queues: map[string]int{"control": 1}, MaxAttempts: 3, Backoff: func(int) time.Duration { return time.Second }})
	if err != nil {
		t.Fatal(err)
	}
	// The runner isn't started: jobs stay in the queue where the test can count them.
	jobs.Register(runner, func(context.Context, jobs.Job[fanout.FreezeJob]) error { return nil })
	jobs.Register(runner, func(context.Context, jobs.Job[fanout.PageJob]) error { return nil })
	jobs.Register(runner, func(context.Context, jobs.Job[delivery.Job]) error { return nil })
	store := pgstore.New(db, runner)
	now := time.Now()
	a, b := tenant.Trusted(uuid.New()), tenant.Trusted(uuid.New())

	queue := func(tn tenant.ID, n int) {
		d, err := store.Create(ctx, tn, dispatch.FromState(dispatch.State{
			ID: uuid.New(), CampaignID: uuid.New(), Name: "c", Status: dispatch.Scheduled, Segment: json.RawMessage(`{}`),
			Channels: []string{"sms"}, Variants: []dispatch.Variant{{Key: "A", Weight: 100}}, Languages: []string{"tr"},
			FallbackLanguage: "tr", Timezone: "Europe/Istanbul", SendAt: now,
		}))
		if err != nil {
			t.Fatal(err)
		}
		if err := d.Start(now); err != nil {
			t.Fatal(err)
		}
		if err := store.Save(ctx, tn, d); err != nil {
			t.Fatal(err)
		}
		if err := d.Frozen(map[string]int64{"sms": int64(n)}, now); err != nil {
			t.Fatal(err)
		}
		msgs := make([]fanout.NewMessage, n)
		for i := range msgs {
			msgs[i] = fanout.NewMessage{ID: uuid.New(), CustomerID: uint64(i + 1), Channel: "sms", Language: "tr", Variant: "A", //nolint:gosec // small
				Contact: "+905550000000", Timezone: "Europe/Istanbul", Status: delivery.Queued}
		}
		if err := store.WritePage(ctx, tn, d, msgs, nil); err != nil {
			t.Fatal(err)
		}
	}
	queue(a, 300)
	queue(b, 10)

	f := feeder.New(store, feeder.Options{Channels: []string{"sms"}, Target: 40, Quantum: 10}, time.Now, slog.New(slog.DiscardHandler), prometheus.NewRegistry())
	if err := f.Tick(ctx, "sms"); err != nil {
		t.Fatal(err)
	}

	admitted := func(tn tenant.ID) int {
		var n int
		if err := db.InTenant(ctx, tn, func(tx pg.Tx) error {
			return tx.QueryRow(ctx, `SELECT count(*) FROM messages WHERE admitted_at IS NOT NULL`).Scan(&n)
		}); err != nil {
			t.Fatal(err)
		}
		return n
	}
	gotA, gotB := admitted(a), admitted(b)
	if gotB != 10 || gotA != 30 {
		t.Errorf("first tick admitted A=%d B=%d; want B's 10 messages in the first round and A capped at the rest (30)", gotA, gotB)
	}
	var jobsInQueue int
	if err := db.InGlobal(ctx, func(tx pg.Tx) error {
		return tx.QueryRow(ctx, `SELECT count(*) FROM river_job WHERE queue = 'delivery_sms'`).Scan(&jobsInQueue)
	}); err != nil {
		t.Fatal(err)
	}
	if jobsInQueue != 40 {
		t.Errorf("ready queue holds %d jobs, want the target of 40", jobsInQueue)
	}
}
