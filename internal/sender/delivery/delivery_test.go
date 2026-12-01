package delivery_test

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/ahmethakanbesel/smart-campaign-composer/internal/platform/tenant"
	"github.com/ahmethakanbesel/smart-campaign-composer/internal/sender/delivery"
	"github.com/ahmethakanbesel/smart-campaign-composer/internal/sender/dispatch"
)

// fakes for the failure paths (CLAUDE.md, Tests).
type memStore struct {
	msg     delivery.Message
	disp    *dispatch.Dispatch
	changes []delivery.Change
}

func (s *memStore) LoadForDelivery(context.Context, tenant.ID, uuid.UUID) (delivery.Message, *dispatch.Dispatch, error) {
	return s.msg, s.disp, nil
}
func (s *memStore) Suppressed(context.Context, tenant.ID, uint64, string) (bool, error) {
	return false, nil
}
func (s *memStore) Update(_ context.Context, _ tenant.ID, _ uuid.UUID, c delivery.Change, _ time.Time) error {
	s.changes = append(s.changes, c)
	return nil
}
func (s *memStore) RecordAttempt(context.Context, tenant.ID, delivery.Attempt, time.Time) error {
	return nil
}
func (s *memStore) PauseDispatch(context.Context, tenant.ID, uuid.UUID, string, time.Time) error {
	return nil
}
func (s *memStore) CompleteIfDone(context.Context, tenant.ID, uuid.UUID, time.Time) error { return nil }

type okProvider struct{ calls int }

func (p *okProvider) Send(context.Context, delivery.Request) delivery.Result {
	p.calls++
	return delivery.Result{Class: delivery.Success, HTTPStatus: 202}
}

type noLimit struct{}

func (noLimit) Take(context.Context, string) (time.Duration, error) { return 0, nil }

type closed struct{}

func (closed) OpenFor(context.Context, string) time.Duration { return 0 }
func (closed) Call(_ context.Context, _ string, send func() delivery.Result) (delivery.Result, bool) {
	return send(), false
}

type consent struct {
	ok  bool
	err error
}

func (c consent) HasConsent(context.Context, tenant.ID, uint64, string) (bool, error) {
	return c.ok, c.err
}

func TestConsentIsCheckedAgainAfterLongWaits(t *testing.T) {
	now := time.Date(2026, 12, 1, 12, 0, 0, 0, time.UTC)
	tests := []struct {
		name     string
		age      time.Duration
		consent  consent
		want     string // final status of the message
		sends    int
		snoozing bool
	}{
		{name: "fresh message: no check", age: time.Minute, consent: consent{ok: false}, want: delivery.Sent, sends: 1},
		{name: "old message, still consented", age: time.Hour, consent: consent{ok: true}, want: delivery.Sent, sends: 1},
		{name: "old message, consent withdrawn", age: time.Hour, consent: consent{ok: false}, want: delivery.Skipped},
		{name: "old message, segmentation down", age: time.Hour, consent: consent{err: errors.New("down")}, want: delivery.Queued, snoozing: true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			store := &memStore{
				msg:  delivery.Message{ID: uuid.New(), Channel: "sms", Contact: "+905550000000", Timezone: "UTC", Status: delivery.Queued, Generation: 1, CreatedAt: now.Add(-tt.age)},
				disp: dispatch.FromState(dispatch.State{Status: dispatch.Sending}),
			}
			provider := &okProvider{}
			d := delivery.NewDeliverer(store, provider, noLimit{}, closed{}, tt.consent, delivery.NewRefSigner("k"),
				delivery.Options{Deadline: 24 * time.Hour, RetryAfterMax: time.Minute, MinSnooze: time.Millisecond, ConsentRecheckAfter: 15 * time.Minute},
				func() time.Time { return now })
			out, err := d.Deliver(context.Background(), tenant.Trusted(uuid.New()), store.msg.ID, false)
			if err != nil {
				t.Fatal(err)
			}
			last := store.changes[len(store.changes)-1]
			if last.Status != tt.want || provider.calls != tt.sends || (out.Snooze > 0) != tt.snoozing {
				t.Errorf("status %s, sends %d, snooze %v", last.Status, provider.calls, out.Snooze)
			}
		})
	}
}
