package sender_test

import (
	"context"
	"errors"
	"testing"
	"time"

	service "github.com/ahmethakanbesel/smart-campaign-composer/internal/service/sender"

	"github.com/google/uuid"

	"github.com/ahmethakanbesel/smart-campaign-composer/internal/domain/sender"
	"github.com/ahmethakanbesel/smart-campaign-composer/internal/platform/tenant"
)

// fakes for the failure paths (CLAUDE.md, Tests).
type memStore struct {
	msg     sender.Message
	disp    *sender.Dispatch
	changes []sender.Change
}

func (s *memStore) LoadForDelivery(context.Context, tenant.ID, uuid.UUID) (sender.Message, *sender.Dispatch, error) {
	return s.msg, s.disp, nil
}
func (s *memStore) Suppressed(context.Context, tenant.ID, uint64, string) (bool, error) {
	return false, nil
}
func (s *memStore) Update(_ context.Context, _ tenant.ID, _ uuid.UUID, c sender.Change, _ time.Time) error {
	s.changes = append(s.changes, c)
	return nil
}
func (s *memStore) RecordAttempt(context.Context, tenant.ID, sender.Attempt, time.Time) error {
	return nil
}
func (s *memStore) PauseDispatch(context.Context, tenant.ID, uuid.UUID, string, time.Time) error {
	return nil
}
func (s *memStore) CompleteIfDone(context.Context, tenant.ID, uuid.UUID, time.Time) error { return nil }

type okProvider struct{ calls int }

func (p *okProvider) Send(context.Context, sender.Request) sender.Result {
	p.calls++
	return sender.Result{Class: sender.Success, HTTPStatus: 202}
}

type noLimit struct{}

func (noLimit) Take(context.Context, string) (time.Duration, error) { return 0, nil }

type closed struct{}

func (closed) OpenFor(context.Context, string) time.Duration { return 0 }
func (closed) Call(_ context.Context, _ string, send func() sender.Result) (sender.Result, bool) {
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
		{name: "fresh message: no check", age: time.Minute, consent: consent{ok: false}, want: sender.MessageSent, sends: 1},
		{name: "old message, still consented", age: time.Hour, consent: consent{ok: true}, want: sender.MessageSent, sends: 1},
		{name: "old message, consent withdrawn", age: time.Hour, consent: consent{ok: false}, want: sender.MessageSkipped},
		{name: "old message, segmentation down", age: time.Hour, consent: consent{err: errors.New("down")}, want: sender.MessageQueued, snoozing: true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			store := &memStore{
				msg:  sender.Message{ID: uuid.New(), Channel: "sms", Contact: "+905550000000", Timezone: "UTC", Status: sender.MessageQueued, Generation: 1, QueuedAt: now.Add(-tt.age)},
				disp: sender.FromState(sender.State{Status: sender.Sending}),
			}
			provider := &okProvider{}
			d := service.NewDeliverer(store, provider, noLimit{}, closed{}, tt.consent, sender.NewRefSigner("k"),
				service.DeliveryOptions{Deadline: 24 * time.Hour, RetryAfterMax: time.Minute, MinSnooze: time.Millisecond, ConsentRecheckAfter: 15 * time.Minute},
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
