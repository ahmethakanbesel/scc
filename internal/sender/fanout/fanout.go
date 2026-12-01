// Package fanout freezes a dispatch's segment and turns its members into message rows, page by page
// (DECISIONS.md, 12). Messages are not jobs yet: the feeder admits them round robin across tenants
// (DECISIONS.md, 36).
package fanout

import (
	"context"
	"encoding/json"
	"errors"
	"net/mail"
	"regexp"
	"strconv"
	"time"

	"github.com/google/uuid"

	"github.com/ahmethakanbesel/smart-campaign-composer/internal/platform/tenant"
	"github.com/ahmethakanbesel/smart-campaign-composer/internal/sender/delivery"
	"github.com/ahmethakanbesel/smart-campaign-composer/internal/sender/dispatch"
	"github.com/ahmethakanbesel/smart-campaign-composer/internal/unsubscribe"
)

// FreezeJob freezes a dispatch at its start time.
type FreezeJob struct {
	Tenant   uuid.UUID `json:"tenant"`
	Dispatch uuid.UUID `json:"dispatch"`
}

// Kind names the job.
func (FreezeJob) Kind() string { return "freeze" }

// PageJob reads the next page of one channel's members.
type PageJob struct {
	Tenant   uuid.UUID `json:"tenant"`
	Dispatch uuid.UUID `json:"dispatch"`
	Channel  string    `json:"channel"`
}

// Kind names the job.
func (PageJob) Kind() string { return "fanout_page" }

// Snapshot status from segmentation.
const (
	SnapshotRunning = "running"
	SnapshotReady   = "ready"
	SnapshotFailed  = "failed"
)

// Member is one recipient from the frozen segment.
type Member struct {
	CustomerID uint64
	Contact    string
	Language   string
	Timezone   string
	Consent    bool
	Variables  map[string]string
}

// Page is a page of members.
type Page struct {
	Members []Member
	Next    uint64
	Done    bool
}

// Members reads frozen segments from segmentation.
type Members interface {
	// Snapshot requests (or re-requests) the snapshot; it is idempotent by id.
	Snapshot(ctx context.Context, t tenant.ID, id uuid.UUID, segment json.RawMessage, asOf time.Time) (status string, members map[string]int64, err error)
	Page(ctx context.Context, t tenant.ID, id uuid.UUID, channel string, after uint64, limit int) (Page, error)
}

// NewMessage is a message row to create.
type NewMessage struct {
	ID         uuid.UUID
	CustomerID uint64
	Channel    string
	Language   string
	Variant    string
	Contact    string
	Timezone   string
	Rendered   dispatch.Rendered
	Status     string
	SkipReason string
}

// Store keeps dispatches and messages.
type Store interface {
	Get(ctx context.Context, t tenant.ID, id uuid.UUID) (*dispatch.Dispatch, error)
	// SaveFrozen saves a dispatch that started sending and enqueues the first page of each channel.
	SaveFrozen(ctx context.Context, t tenant.ID, d *dispatch.Dispatch, pages []PageJob) error
	Save(ctx context.Context, t tenant.ID, d *dispatch.Dispatch) error
	// WritePage inserts messages (repeats are ignored), marks the tenant as having work for the feeder,
	// saves the cursor and enqueues next (when not nil), in one transaction.
	WritePage(ctx context.Context, t tenant.ID, d *dispatch.Dispatch, msgs []NewMessage, next *PageJob) error
	CompleteIfDone(ctx context.Context, t tenant.ID, dispatchID uuid.UUID, now time.Time) error
}

// Options bound fan-out.
type Options struct {
	PageSize      int
	PollBase      time.Duration
	PollMax       time.Duration
	FreezeTimeout time.Duration
	LinkBase      string // short-link domain, e.g. https://s.demo
	// Email unsubscribe links: <UnsubscribeBase>/u/<signed token>.
	UnsubscribeBase string
	UnsubscribeKey  []byte
	// OnMessage is told about every message written (for metrics); may be nil.
	OnMessage func(channel, status, reason string)
}

// Service runs freezing and fan-out.
type Service struct {
	store   Store
	members Members
	opts    Options
	now     func() time.Time
}

// NewService returns the service.
func NewService(store Store, members Members, opts Options, now func() time.Time) *Service {
	return &Service{store: store, members: members, opts: opts, now: now}
}

// ErrSnapshotFailed is returned while segmentation reports a failed snapshot; the job retries, and a
// new request rebuilds it.
var ErrSnapshotFailed = errors.New("snapshot failed")

// Freeze requests the snapshot and, once it is ready, starts fan-out. It returns how long to wait
// before polling again (0 when done).
func (s *Service) Freeze(ctx context.Context, t tenant.ID, id uuid.UUID, attempt int) (time.Duration, error) {
	d, err := s.store.Get(ctx, t, id)
	if err != nil {
		return 0, err
	}
	now := s.now()
	if d.Status == dispatch.Scheduled {
		if err := d.Start(now); err != nil {
			return 0, err
		}
		if err := s.store.Save(ctx, t, d); err != nil {
			return 0, err
		}
	}
	if d.Status != dispatch.Freezing {
		return 0, nil // cancelled or already sending
	}
	if now.Sub(d.SendAt) > s.opts.FreezeTimeout {
		d.Fail("snapshot_timeout", now)
		return 0, s.store.Save(ctx, t, d)
	}
	status, members, err := s.members.Snapshot(ctx, t, d.ID, d.Segment, d.SendAt)
	if err != nil {
		return 0, err
	}
	switch status {
	case SnapshotReady:
		if err := d.Frozen(members, now); err != nil {
			return 0, err
		}
		pages := make([]PageJob, len(d.Channels))
		for i, ch := range d.Channels {
			pages[i] = PageJob{Tenant: t.UUID(), Dispatch: d.ID, Channel: ch}
		}
		return 0, s.store.SaveFrozen(ctx, t, d, pages)
	case SnapshotFailed:
		return 0, ErrSnapshotFailed
	}
	wait := s.opts.PollBase << min(attempt, 6)
	return min(wait, s.opts.PollMax), nil
}

// Page reads one page of a channel's members and writes their messages.
func (s *Service) Page(ctx context.Context, t tenant.ID, id uuid.UUID, channel string) error {
	d, err := s.store.Get(ctx, t, id)
	if err != nil {
		return err
	}
	if !d.Accepting() {
		return nil // paused: resume enqueues the page again; cancelled: nothing to do
	}
	for _, done := range d.FanoutDone {
		if done == channel {
			return nil
		}
	}
	page, err := s.members.Page(ctx, t, d.ID, channel, d.Cursors[channel], s.opts.PageSize)
	if err != nil {
		return err
	}
	msgs := make([]NewMessage, 0, len(page.Members))
	for _, m := range page.Members {
		nm, err := s.message(t.UUID(), d, channel, m)
		if err != nil {
			return err
		}
		msgs = append(msgs, nm)
	}
	now := s.now()
	d.PageRead(channel, page.Next, page.Done, now)
	var next *PageJob
	if !page.Done {
		next = &PageJob{Tenant: t.UUID(), Dispatch: d.ID, Channel: channel}
	}
	if err := s.store.WritePage(ctx, t, d, msgs, next); err != nil {
		return err
	}
	if s.opts.OnMessage != nil {
		for _, m := range msgs {
			s.opts.OnMessage(m.Channel, m.Status, m.SkipReason)
		}
	}
	return s.store.CompleteIfDone(ctx, t, d.ID, now)
}

var phoneRe = regexp.MustCompile(`^\+[1-9][0-9]{7,14}$`)

func (s *Service) message(tenantID uuid.UUID, d *dispatch.Dispatch, channel string, m Member) (NewMessage, error) {
	// The id is derived from the dispatch, customer and channel, so a repeated page writes the same row.
	id := derivedID(d.ID, m.CustomerID, channel)
	lang := d.LanguageFor(m.Language)
	nm := NewMessage{
		ID: id, CustomerID: m.CustomerID, Channel: channel, Language: lang, Variant: d.VariantFor(m.CustomerID),
		Contact: m.Contact, Timezone: m.Timezone, Status: delivery.Queued,
	}
	if nm.Timezone == "" {
		nm.Timezone = d.Timezone
	}
	switch {
	case !m.Consent:
		nm.Status, nm.SkipReason = delivery.Skipped, "no_consent"
	case m.Contact == "":
		nm.Status, nm.SkipReason = delivery.Skipped, "missing_contact"
	case channel == "sms" && !phoneRe.MatchString(m.Contact), channel == "email" && !validEmail(m.Contact):
		nm.Status, nm.SkipReason = delivery.Skipped, "invalid_contact"
	}
	if nm.Status == delivery.Skipped {
		return nm, nil
	}
	unsub := ""
	if channel == "email" {
		unsub = s.opts.UnsubscribeBase + "/u/" + unsubscribe.Sign(s.opts.UnsubscribeKey,
			unsubscribe.Token{Tenant: tenantID, Customer: m.CustomerID, Channel: channel, Campaign: d.CampaignID})
	}
	r, err := d.Render(channel, lang, nm.Variant, dispatch.FormatVars(lang, m.Variables), s.opts.LinkBase+"/"+shortCode(id), unsub)
	nm.Rendered = r
	return nm, err
}

func validEmail(s string) bool {
	a, err := mail.ParseAddress(s)
	return err == nil && a.Address == s
}

func derivedID(dispatchID uuid.UUID, customer uint64, channel string) uuid.UUID {
	return uuid.NewSHA1(dispatchID, []byte(strconv.FormatUint(customer, 10)+"|"+channel))
}

const alphabet = "ABCDEFGHIJKLMNOPQRSTUVWXYZabcdefghijklmnopqrstuvwxyz0123456789"

// shortCode is the 6-character code in a message's links.
func shortCode(id uuid.UUID) string {
	b := make([]byte, 6)
	for i := range b {
		b[i] = alphabet[int(id[10+i])%len(alphabet)]
	}
	return string(b)
}
