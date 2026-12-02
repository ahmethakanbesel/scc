// Delivery sends one message: suppression, deadline, quiet hours, breaker and rate limit
// first, then the provider call, then the outcome (DECISIONS.md, 15 to 18). Waits for quiet hours, a
// 429 or an open breaker don't use up attempts; only temporary errors do.

package sender

import (
	"context"
	"errors"
	"time"

	"github.com/google/uuid"

	"github.com/ahmethakanbesel/smart-campaign-composer/internal/domain/sender"
	"github.com/ahmethakanbesel/smart-campaign-composer/internal/platform/tenant"
)

// Provider sends messages. It classifies every outcome; it doesn't return errors.
type Provider interface {
	Send(ctx context.Context, req sender.Request) sender.Result
}

// Limiter is the per-channel rate limit shared by every worker.
type Limiter interface {
	// Take returns 0 when a message may go now, or how long to wait.
	Take(ctx context.Context, channel string) (time.Duration, error)
}

// Breaker guards the provider per channel.
type Breaker interface {
	// OpenFor returns how long the breaker stays open, or 0 when calls may go through.
	OpenFor(ctx context.Context, channel string) time.Duration
	// Call runs send through the breaker. open is true when the breaker refused the call.
	Call(ctx context.Context, channel string, send func() sender.Result) (res sender.Result, open bool)
}

// DeliveryStore reads and writes messages for delivery.
type DeliveryStore interface {
	LoadForDelivery(ctx context.Context, t tenant.ID, id uuid.UUID) (sender.Message, *sender.Dispatch, error)
	Suppressed(ctx context.Context, t tenant.ID, customerID uint64, channel string) (bool, error)
	Update(ctx context.Context, t tenant.ID, id uuid.UUID, c sender.Change, now time.Time) error
	RecordAttempt(ctx context.Context, t tenant.ID, a sender.Attempt, now time.Time) error
	PauseDispatch(ctx context.Context, t tenant.ID, id uuid.UUID, reason string, now time.Time) error
	CompleteIfDone(ctx context.Context, t tenant.ID, dispatchID uuid.UUID, now time.Time) error
}

// Outcome tells the job runner what to do with the job.
type Outcome struct {
	Snooze time.Duration // > 0: run again later without using an attempt
	Retry  error         // != nil: a temporary failure; retry with backoff (uses an attempt)
}

// ConsentChecker reads a customer's current consent for a channel.
type ConsentChecker interface {
	HasConsent(ctx context.Context, t tenant.ID, customer uint64, channel string) (bool, error)
}

// Observer is told about attempts, outcomes and waits (for metrics).
type Observer interface {
	Attempt(channel string, class sender.Class, httpStatus int, d time.Duration)
	Final(channel, status, reason string)
	Deferred(channel, reason string, wait time.Duration)
}

type noObserver struct{}

func (noObserver) Attempt(string, sender.Class, int, time.Duration) {}
func (noObserver) Final(string, string, string)                     {}
func (noObserver) Deferred(string, string, time.Duration)           {}

// DeliveryOptions bound delivery.
type DeliveryOptions struct {
	Deadline      time.Duration
	RetryAfterMax time.Duration
	MinSnooze     time.Duration
	// ConsentRecheckAfter: messages older than this check consent again before sending, since quiet
	// hours or an outage can hold them for hours.
	ConsentRecheckAfter time.Duration
	// Observer receives metrics events; nil means none.
	Observer Observer
}

// Deliverer runs the delivery of one message.
type Deliverer struct {
	store    DeliveryStore
	provider Provider
	limiter  Limiter
	breaker  Breaker
	consent  ConsentChecker
	refs     *sender.RefSigner
	opts     DeliveryOptions
	now      func() time.Time
}

// NewDeliverer returns a deliverer.
func NewDeliverer(store DeliveryStore, provider Provider, limiter Limiter, breaker Breaker, consent ConsentChecker, refs *sender.RefSigner, opts DeliveryOptions, now func() time.Time) *Deliverer {
	if opts.Observer == nil {
		opts.Observer = noObserver{}
	}
	return &Deliverer{store: store, provider: provider, limiter: limiter, breaker: breaker, consent: consent, refs: refs, opts: opts, now: now}
}

// Deliver sends message id. lastAttempt tells it that a temporary failure now is final.
func (d *Deliverer) Deliver(ctx context.Context, t tenant.ID, id uuid.UUID, lastAttempt bool) (Outcome, error) {
	m, disp, err := d.store.LoadForDelivery(ctx, t, id)
	if err != nil {
		return Outcome{}, err
	}
	now := d.now()
	if sender.Final(m.Status) {
		return Outcome{}, nil
	}
	switch disp.Status {
	case sender.Cancelled:
		return Outcome{}, d.finish(ctx, t, m, sender.Change{Status: sender.MessageCancelled}, now)
	case sender.Paused, sender.Scheduled, sender.Freezing:
		return Outcome{}, d.store.Update(ctx, t, id, sender.Change{Status: sender.MessageQueued, HandBack: true}, now)
	case sender.Completed, sender.Failed:
		return Outcome{}, d.finish(ctx, t, m, sender.Change{Status: sender.MessageCancelled}, now)
	case sender.Sending:
	}
	suppressed, err := d.store.Suppressed(ctx, t, m.CustomerID, m.Channel)
	if err != nil {
		return Outcome{}, err
	}
	if suppressed {
		return Outcome{}, d.finish(ctx, t, m, sender.Change{Status: sender.MessageSkipped, SkipReason: "suppressed"}, now)
	}
	if now.Sub(m.QueuedAt) > d.opts.Deadline {
		return Outcome{}, d.finish(ctx, t, m, sender.Change{Status: sender.MessageDead, LastError: "deadline"}, now)
	}
	if wait := sender.QuietWait(disp.QuietStart, disp.QuietEnd, m.Timezone, now); wait > 0 {
		return d.wait(ctx, t, m, "quiet_hours", wait, now)
	}
	if now.Sub(m.QueuedAt) > d.opts.ConsentRecheckAfter {
		ok, err := d.consent.HasConsent(ctx, t, m.CustomerID, m.Channel)
		if err != nil {
			// Never send on stale consent: wait until segmentation answers.
			return d.wait(ctx, t, m, "consent_check", 30*time.Second, now)
		}
		if !ok {
			return Outcome{}, d.finish(ctx, t, m, sender.Change{Status: sender.MessageSkipped, SkipReason: "no_consent"}, now)
		}
	}
	if wait := d.breaker.OpenFor(ctx, m.Channel); wait > 0 {
		return d.wait(ctx, t, m, "breaker_open", wait, now)
	}
	wait, err := d.limiter.Take(ctx, m.Channel)
	if err != nil {
		wait = time.Second // the limiter is unreachable: wait rather than send without a limit
	}
	if wait > 0 {
		return d.wait(ctx, t, m, "rate_limit", wait, now)
	}

	attempt := m.Attempts + 1
	if err := d.store.Update(ctx, t, id, sender.Change{Status: sender.MessageSending, CountAttempt: true}, now); err != nil {
		return Outcome{}, err
	}
	req := sender.Request{
		Channel: m.Channel, To: m.Contact, Subject: m.Rendered.Subject, Preview: m.Rendered.Preview,
		Text: m.Rendered.Text, HTML: m.Rendered.HTML, Unsubscribe: m.Rendered.UnsubscribeLink, Variant: m.Variant,
		Ref: d.refs.Sign(t, m.ID, m.Generation), IdempotencyKey: sender.IdempotencyKey(m.ID, m.Generation),
	}
	res, open := d.breaker.Call(ctx, m.Channel, func() sender.Result { return d.provider.Send(ctx, req) })
	if open {
		return d.wait(ctx, t, m, "breaker_open", d.breaker.OpenFor(ctx, m.Channel), now)
	}
	after := d.now()
	d.opts.Observer.Attempt(m.Channel, res.Class, res.HTTPStatus, res.Duration)
	recordClass := res.Class
	if res.HTTPStatus == 429 {
		recordClass = "deferred"
	}
	if err := d.store.RecordAttempt(ctx, t, sender.Attempt{
		MessageID: id, Attempt: attempt, Generation: m.Generation, Class: recordClass, HTTPStatus: res.HTTPStatus, Error: res.Error, Duration: res.Duration,
	}, after); err != nil {
		return Outcome{}, err
	}

	switch res.Class {
	case sender.Success:
		return Outcome{}, d.finish(ctx, t, m, sender.Change{Status: sender.MessageSent, ProviderMessageID: res.ProviderMessageID, SentAt: &after}, after)
	case sender.Permanent:
		return Outcome{}, d.finish(ctx, t, m, sender.Change{Status: sender.MessageFailed, LastError: res.Error}, after)
	case sender.Systemic:
		// Every recipient would fail: stop the dispatch and keep this message for when it resumes.
		if err := d.store.PauseDispatch(ctx, t, m.DispatchID, "provider_rejected_credentials", after); err != nil {
			return Outcome{}, err
		}
		return Outcome{}, d.store.Update(ctx, t, id, sender.Change{Status: sender.MessageQueued, HandBack: true, LastError: res.Error}, after)
	case sender.Retryable:
	}
	if res.HTTPStatus == 429 {
		wait := min(max(res.RetryAfter, d.opts.MinSnooze), d.opts.RetryAfterMax)
		return d.wait(ctx, t, m, "retry_after", wait, after)
	}
	if lastAttempt {
		return Outcome{}, d.finish(ctx, t, m, sender.Change{Status: sender.MessageDead, LastError: res.Error}, after)
	}
	if err := d.store.Update(ctx, t, id, sender.Change{Status: sender.MessageRetrying, LastError: res.Error}, after); err != nil {
		return Outcome{}, err
	}
	return Outcome{Retry: errors.New(res.Error)}, nil
}

func (d *Deliverer) wait(ctx context.Context, t tenant.ID, m sender.Message, reason string, wait time.Duration, now time.Time) (Outcome, error) {
	status := sender.MessageQueued
	if m.Attempts > 0 {
		status = sender.MessageRetrying
	}
	if err := d.store.Update(ctx, t, m.ID, sender.Change{Status: status, WaitReason: reason}, now); err != nil {
		return Outcome{}, err
	}
	d.opts.Observer.Deferred(m.Channel, reason, wait)
	return Outcome{Snooze: max(wait, d.opts.MinSnooze)}, nil
}

func (d *Deliverer) finish(ctx context.Context, t tenant.ID, m sender.Message, c sender.Change, now time.Time) error {
	if err := d.store.Update(ctx, t, m.ID, c, now); err != nil {
		return err
	}
	d.opts.Observer.Final(m.Channel, c.Status, c.SkipReason)
	return d.store.CompleteIfDone(ctx, t, m.DispatchID, now)
}
