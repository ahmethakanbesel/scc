package pgstore_test

import (
	"context"
	"encoding/json"
	"maps"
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

// frozenSegment serves a ready snapshot from fixed members, as segmentation would: every channel's page
// covers the same customers, each with that channel's contact and consent.
type frozenSegment struct {
	counts  map[string]int64
	members map[string][]fanout.Member // channel → members, ordered by customer id
}

func (f frozenSegment) Snapshot(context.Context, tenant.ID, uuid.UUID, json.RawMessage, time.Time) (string, map[string]int64, error) {
	return fanout.SnapshotReady, f.counts, nil
}

func (f frozenSegment) Page(_ context.Context, _ tenant.ID, _ uuid.UUID, channel string, after uint64, limit int) (fanout.Page, error) {
	var page fanout.Page
	for _, m := range f.members[channel] {
		if m.CustomerID > after && len(page.Members) < limit {
			page.Members = append(page.Members, m)
			page.Next = m.CustomerID
		}
	}
	page.Done = len(page.Members) < limit
	return page, nil
}

// TestFanoutChannelFallback freezes a first_available dispatch over SMS then email and checks that each
// customer gets at most one message, on the first channel that reaches them (DECISIONS.md, 41).
func TestFanoutChannelFallback(t *testing.T) {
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

	profile := func(id uint64, contact string, consent bool) fanout.Member {
		return fanout.Member{CustomerID: id, Contact: contact, Consent: consent, Language: "tr", Timezone: "Europe/Istanbul",
			Variables: map[string]string{"first_name": "Ayşe"}}
	}
	segment := frozenSegment{
		counts: map[string]int64{"sms": 1, "email": 3, "both": 1},
		members: map[string][]fanout.Member{
			"sms": {
				profile(1, "+905550000001", true),  // phone and email: SMS only
				profile(2, "", true),               // no phone: email
				profile(3, "", false),              // nothing reaches: no message
				profile(4, "0555", true),           // invalid phone: email
				profile(5, "+905550000005", false), // no SMS consent: email
			},
			"email": {
				profile(1, "a@example.com", true),
				profile(2, "b@example.com", true),
				profile(3, "", false),
				profile(4, "d@example.com", true),
				profile(5, "e@example.com", true),
			},
		},
	}
	svc := fanout.NewService(store, segment, fanout.Options{PageSize: 2, PollBase: time.Second, PollMax: time.Second, FreezeTimeout: time.Hour,
		LinkBase: "https://s.demo", UnsubscribeBase: "https://u.demo", UnsubscribeKey: []byte("key")}, time.Now)

	tn := tenant.Trusted(uuid.New())
	d, err := store.Create(ctx, tn, dispatch.FromState(dispatch.State{
		ID: uuid.New(), CampaignID: uuid.New(), Name: "c", Status: dispatch.Scheduled, Segment: json.RawMessage(`{}`),
		Channels: []string{"sms", "email"}, ChannelMode: dispatch.ModeFirstAvailable, Variants: []dispatch.Variant{{Key: "A", Weight: 100}},
		Pieces: map[string]map[string]string{
			dispatch.PieceKey("sms", "tr", "A"):   {"text": "Merhaba {{ first_name }}: {{ link }}"},
			dispatch.PieceKey("email", "tr", "A"): {"subject": "Merhaba", "preview": "p", "headline": "h", "body": "b", "button": "Git"},
		},
		Languages: []string{"tr"}, FallbackLanguage: "tr", Timezone: "Europe/Istanbul", SendAt: time.Now().Add(-time.Minute),
	}))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := svc.Freeze(ctx, tn, d.ID, 0); err != nil {
		t.Fatal(err)
	}
	// One page job reads both channels; three pages of two customers each, the last one short.
	for range 3 {
		if err := svc.Page(ctx, tn, d.ID, "sms"); err != nil {
			t.Fatal(err)
		}
	}
	// A repeated job after the end changes nothing.
	if err := svc.Page(ctx, tn, d.ID, "sms"); err != nil {
		t.Fatal(err)
	}

	type key struct {
		customer uint64
		channel  string
	}
	got := map[key]string{}
	if err := db.InTenant(ctx, tn, func(tx pg.Tx) error {
		rows, err := tx.Query(ctx, `SELECT customer_id, channel, status, skip_reason FROM messages WHERE dispatch_id = $1`, d.ID)
		if err != nil {
			return err
		}
		defer rows.Close()
		for rows.Next() {
			var c int64
			var ch, status, reason string
			if err := rows.Scan(&c, &ch, &status, &reason); err != nil {
				return err
			}
			got[key{uint64(c), ch}] = status + " " + reason //nolint:gosec // test ids are small
		}
		return rows.Err()
	}); err != nil {
		t.Fatal(err)
	}
	want := map[key]string{
		{1, "sms"}: "queued ", {1, "email"}: "skipped fallback_not_needed",
		{2, "sms"}: "skipped missing_contact", {2, "email"}: "queued ",
		{3, "sms"}: "skipped no_consent", {3, "email"}: "skipped no_consent",
		{4, "sms"}: "skipped invalid_contact", {4, "email"}: "queued ",
		{5, "sms"}: "skipped no_consent", {5, "email"}: "queued ",
	}
	if !maps.Equal(got, want) {
		t.Errorf("messages = %v\nwant %v", got, want)
	}

	d, err = store.Get(ctx, tn, d.ID)
	if err != nil {
		t.Fatal(err)
	}
	if !d.FanoutComplete() || !maps.Equal(d.Members, map[string]int64{"sms": 1, "email": 2}) {
		t.Errorf("fan-out complete = %v, members = %v; want complete with the expected audience per channel", d.FanoutComplete(), d.Members)
	}
}
