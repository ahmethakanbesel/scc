// Package delivery sends one message: suppression, deadline, quiet hours, breaker and rate limit
// first, then the provider call, then the outcome (DECISIONS.md, 15 to 18). Waits for quiet hours, a
// 429 or an open breaker don't use up attempts; only temporary errors do.
package delivery

import (
	"context"
	"errors"
	"time"

	"github.com/google/uuid"

	"github.com/ahmethakanbesel/smart-campaign-composer/internal/platform/tenant"
	"github.com/ahmethakanbesel/smart-campaign-composer/internal/sender/dispatch"
)

// Job delivers one message; it runs in the delivery queue of its channel.
type Job struct {
	Tenant  uuid.UUID `json:"tenant"`
	Message uuid.UUID `json:"message"`
	Channel string    `json:"channel"`
}

// Kind names the job.
func (Job) Kind() string { return "deliver" }

// Queue is the delivery queue of a channel.
func Queue(channel string) string { return "delivery_" + channel }

// Class is an error class (DECISIONS.md, 15).
type Class string

// Classes.
const (
	Success   Class = "success"
	Retryable Class = "retryable" // 408, 429, 5xx, timeouts, connection errors
	Permanent Class = "permanent" // wrong for this recipient: invalid number, rejected mailbox
	Systemic  Class = "systemic"  // wrong for every recipient: bad credentials
)

// Result of one provider call.
type Result struct {
	Class             Class
	HTTPStatus        int
	RetryAfter        time.Duration // from a 429
	ProviderMessageID string
	Error             string
	Duration          time.Duration
}

// Request is what the provider receives.
type Request struct {
	Channel        string
	To             string
	Subject        string
	Preview        string
	Text           string
	HTML           string
	Unsubscribe    string
	Ref            string
	IdempotencyKey string
	Variant        string
}

// Provider sends messages. It classifies every outcome; it doesn't return errors.
type Provider interface {
	Send(ctx context.Context, req Request) Result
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
	Call(ctx context.Context, channel string, send func() Result) (res Result, open bool)
}

// Message statuses.
const (
	Queued      = "queued"
	Sending     = "sending"
	Sent        = "sent"
	Retrying    = "retrying"
	Failed      = "failed"
	Dead        = "dead"
	Skipped     = "skipped"
	Cancelled   = "cancelled"
	Delivered   = "delivered"
	Undelivered = "undelivered"
)

// Final reports whether a status can't change through sending any more.
func Final(status string) bool {
	switch status {
	case Sent, Failed, Dead, Skipped, Cancelled, Delivered, Undelivered:
		return true
	}
	return false
}

// Message is a message as delivery needs it.
type Message struct {
	ID         uuid.UUID
	DispatchID uuid.UUID
	CustomerID uint64
	Channel    string
	Language   string
	Variant    string
	Contact    string
	Timezone   string
	Rendered   dispatch.Rendered
	Status     string
	Attempts   int
	Generation int
	QueuedAt   time.Time // when it was created or last retried by hand
}

// Change is an update to a message.
type Change struct {
	Status            string
	SkipReason        string
	WaitReason        string
	CountAttempt      bool
	ProviderMessageID string
	LastError         string
	SentAt            *time.Time
	HandBack          bool // clear admitted_at so the feeder admits it again
}

// Attempt is one provider call.
type Attempt struct {
	MessageID  uuid.UUID
	Attempt    int
	Generation int
	Class      Class
	HTTPStatus int
	Error      string
	Duration   time.Duration
}

// Store reads and writes messages for delivery.
type Store interface {
	LoadForDelivery(ctx context.Context, t tenant.ID, id uuid.UUID) (Message, *dispatch.Dispatch, error)
	Suppressed(ctx context.Context, t tenant.ID, customerID uint64, channel string) (bool, error)
	Update(ctx context.Context, t tenant.ID, id uuid.UUID, c Change, now time.Time) error
	RecordAttempt(ctx context.Context, t tenant.ID, a Attempt, now time.Time) error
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
	Attempt(channel string, class Class, httpStatus int, d time.Duration)
	Final(channel, status, reason string)
	Deferred(channel, reason string, wait time.Duration)
}

type noObserver struct{}

func (noObserver) Attempt(string, Class, int, time.Duration) {}
func (noObserver) Final(string, string, string)              {}
func (noObserver) Deferred(string, string, time.Duration)    {}

// Options bound delivery.
type Options struct {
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
	store    Store
	provider Provider
	limiter  Limiter
	breaker  Breaker
	consent  ConsentChecker
	refs     *RefSigner
	opts     Options
	now      func() time.Time
}

// NewDeliverer returns a deliverer.
func NewDeliverer(store Store, provider Provider, limiter Limiter, breaker Breaker, consent ConsentChecker, refs *RefSigner, opts Options, now func() time.Time) *Deliverer {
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
	if Final(m.Status) {
		return Outcome{}, nil
	}
	switch disp.Status {
	case dispatch.Cancelled:
		return Outcome{}, d.finish(ctx, t, m, Change{Status: Cancelled}, now)
	case dispatch.Paused, dispatch.Scheduled, dispatch.Freezing:
		return Outcome{}, d.store.Update(ctx, t, id, Change{Status: Queued, HandBack: true}, now)
	case dispatch.Completed, dispatch.Failed:
		return Outcome{}, d.finish(ctx, t, m, Change{Status: Cancelled}, now)
	case dispatch.Sending:
	}
	suppressed, err := d.store.Suppressed(ctx, t, m.CustomerID, m.Channel)
	if err != nil {
		return Outcome{}, err
	}
	if suppressed {
		return Outcome{}, d.finish(ctx, t, m, Change{Status: Skipped, SkipReason: "suppressed"}, now)
	}
	if now.Sub(m.QueuedAt) > d.opts.Deadline {
		return Outcome{}, d.finish(ctx, t, m, Change{Status: Dead, LastError: "deadline"}, now)
	}
	if wait := QuietWait(disp.QuietStart, disp.QuietEnd, m.Timezone, now); wait > 0 {
		return d.wait(ctx, t, m, "quiet_hours", wait, now)
	}
	if now.Sub(m.QueuedAt) > d.opts.ConsentRecheckAfter {
		ok, err := d.consent.HasConsent(ctx, t, m.CustomerID, m.Channel)
		if err != nil {
			// Never send on stale consent: wait until segmentation answers.
			return d.wait(ctx, t, m, "consent_check", 30*time.Second, now)
		}
		if !ok {
			return Outcome{}, d.finish(ctx, t, m, Change{Status: Skipped, SkipReason: "no_consent"}, now)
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
	if err := d.store.Update(ctx, t, id, Change{Status: Sending, CountAttempt: true}, now); err != nil {
		return Outcome{}, err
	}
	req := Request{
		Channel: m.Channel, To: m.Contact, Subject: m.Rendered.Subject, Preview: m.Rendered.Preview,
		Text: m.Rendered.Text, HTML: m.Rendered.HTML, Unsubscribe: m.Rendered.UnsubscribeLink, Variant: m.Variant,
		Ref: d.refs.Sign(t, m.ID, m.Generation), IdempotencyKey: IdempotencyKey(m.ID, m.Generation),
	}
	res, open := d.breaker.Call(ctx, m.Channel, func() Result { return d.provider.Send(ctx, req) })
	if open {
		return d.wait(ctx, t, m, "breaker_open", d.breaker.OpenFor(ctx, m.Channel), now)
	}
	after := d.now()
	d.opts.Observer.Attempt(m.Channel, res.Class, res.HTTPStatus, res.Duration)
	recordClass := res.Class
	if res.HTTPStatus == 429 {
		recordClass = "deferred"
	}
	if err := d.store.RecordAttempt(ctx, t, Attempt{
		MessageID: id, Attempt: attempt, Generation: m.Generation, Class: recordClass, HTTPStatus: res.HTTPStatus, Error: res.Error, Duration: res.Duration,
	}, after); err != nil {
		return Outcome{}, err
	}

	switch res.Class {
	case Success:
		return Outcome{}, d.finish(ctx, t, m, Change{Status: Sent, ProviderMessageID: res.ProviderMessageID, SentAt: &after}, after)
	case Permanent:
		return Outcome{}, d.finish(ctx, t, m, Change{Status: Failed, LastError: res.Error}, after)
	case Systemic:
		// Every recipient would fail: stop the dispatch and keep this message for when it resumes.
		if err := d.store.PauseDispatch(ctx, t, m.DispatchID, "provider_rejected_credentials", after); err != nil {
			return Outcome{}, err
		}
		return Outcome{}, d.store.Update(ctx, t, id, Change{Status: Queued, HandBack: true, LastError: res.Error}, after)
	case Retryable:
	}
	if res.HTTPStatus == 429 {
		wait := min(max(res.RetryAfter, d.opts.MinSnooze), d.opts.RetryAfterMax)
		return d.wait(ctx, t, m, "retry_after", wait, after)
	}
	if lastAttempt {
		return Outcome{}, d.finish(ctx, t, m, Change{Status: Dead, LastError: res.Error}, after)
	}
	if err := d.store.Update(ctx, t, id, Change{Status: Retrying, LastError: res.Error}, after); err != nil {
		return Outcome{}, err
	}
	return Outcome{Retry: errors.New(res.Error)}, nil
}

func (d *Deliverer) wait(ctx context.Context, t tenant.ID, m Message, reason string, wait time.Duration, now time.Time) (Outcome, error) {
	status := Queued
	if m.Attempts > 0 {
		status = Retrying
	}
	if err := d.store.Update(ctx, t, m.ID, Change{Status: status, WaitReason: reason}, now); err != nil {
		return Outcome{}, err
	}
	d.opts.Observer.Deferred(m.Channel, reason, wait)
	return Outcome{Snooze: max(wait, d.opts.MinSnooze)}, nil
}

func (d *Deliverer) finish(ctx context.Context, t tenant.ID, m Message, c Change, now time.Time) error {
	if err := d.store.Update(ctx, t, m.ID, c, now); err != nil {
		return err
	}
	d.opts.Observer.Final(m.Channel, c.Status, c.SkipReason)
	return d.store.CompleteIfDone(ctx, t, m.DispatchID, now)
}

// IdempotencyKey is what the provider deduplicates on. Unknown outcomes keep the key; a manual retry
// of a clearly rejected message gets a new generation and so a new key (docs/architecture.md, 5).
func IdempotencyKey(id uuid.UUID, generation int) string {
	return id.String() + ":" + itoa(generation)
}

func itoa(n int) string {
	if n == 0 {
		return "0"
	}
	var b [20]byte
	i := len(b)
	for n > 0 {
		i--
		b[i] = byte('0' + n%10)
		n /= 10
	}
	return string(b[i:])
}
