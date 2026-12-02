// Fan-out freezes a dispatch's segment and turns its members into message rows, page by page
// (DECISIONS.md, 12). Messages are not jobs yet: the feeder admits them round robin across tenants
// (DECISIONS.md, 36).

package sender

import (
	"context"
	"encoding/json"
	"errors"
	"net/mail"
	"regexp"
	"slices"
	"strconv"
	"time"

	"github.com/google/uuid"

	"github.com/ahmethakanbesel/smart-campaign-composer/internal/domain/sender"
	"github.com/ahmethakanbesel/smart-campaign-composer/internal/domain/unsubscribe"
	"github.com/ahmethakanbesel/smart-campaign-composer/internal/platform/tenant"
)

// Members reads frozen segments from segmentation.
type Members interface {
	// Snapshot requests (or re-requests) the snapshot; it is idempotent by id.
	Snapshot(ctx context.Context, t tenant.ID, id uuid.UUID, segment json.RawMessage, asOf time.Time) (status string, members map[string]int64, err error)
	Page(ctx context.Context, t tenant.ID, id uuid.UUID, channel string, after uint64, limit int) (sender.Page, error)
}

// FanoutStore keeps dispatches and messages.
type FanoutStore interface {
	Get(ctx context.Context, t tenant.ID, id uuid.UUID) (*sender.Dispatch, error)
	// SaveFrozen saves a dispatch that started sending and enqueues the first page of each channel.
	SaveFrozen(ctx context.Context, t tenant.ID, d *sender.Dispatch, pages []sender.PageJob) error
	Save(ctx context.Context, t tenant.ID, d *sender.Dispatch) error
	// WritePage inserts messages (repeats are ignored), marks the tenant as having work for the feeder,
	// saves the cursor and enqueues next (when not nil), in one transaction.
	WritePage(ctx context.Context, t tenant.ID, d *sender.Dispatch, msgs []sender.NewMessage, next *sender.PageJob) error
	CompleteIfDone(ctx context.Context, t tenant.ID, dispatchID uuid.UUID, now time.Time) error
}

// FanoutOptions bound fan-out.
type FanoutOptions struct {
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

// FanoutService runs freezing and fan-out.
type FanoutService struct {
	store   FanoutStore
	members Members
	opts    FanoutOptions
	now     func() time.Time
}

// NewFanoutService returns the service.
func NewFanoutService(store FanoutStore, members Members, opts FanoutOptions, now func() time.Time) *FanoutService {
	return &FanoutService{store: store, members: members, opts: opts, now: now}
}

// ErrSnapshotFailed is returned while segmentation reports a failed snapshot; the job retries, and a
// new request rebuilds it.
var ErrSnapshotFailed = errors.New("snapshot failed")

// Freeze requests the snapshot and, once it is ready, starts fan-out. It returns how long to wait
// before polling again (0 when done).
func (s *FanoutService) Freeze(ctx context.Context, t tenant.ID, id uuid.UUID, attempt int) (time.Duration, error) {
	d, err := s.store.Get(ctx, t, id)
	if err != nil {
		return 0, err
	}
	now := s.now()
	if d.Status == sender.Scheduled {
		if err := d.Start(now); err != nil {
			return 0, err
		}
		if err := s.store.Save(ctx, t, d); err != nil {
			return 0, err
		}
	}
	if d.Status != sender.Freezing {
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
	case sender.SnapshotReady:
		if err := d.Frozen(members, now); err != nil {
			return 0, err
		}
		var pages []sender.PageJob
		for _, ch := range d.PendingPages() {
			pages = append(pages, sender.PageJob{Tenant: t.UUID(), Dispatch: d.ID, Channel: ch})
		}
		return 0, s.store.SaveFrozen(ctx, t, d, pages)
	case sender.SnapshotFailed:
		return 0, ErrSnapshotFailed
	}
	wait := s.opts.PollBase << min(attempt, 6)
	return min(wait, s.opts.PollMax), nil
}

// ErrPagesDiffer is returned when the channels of one fallback page don't cover the same customers;
// the job retries.
var ErrPagesDiffer = errors.New("channel pages differ")

// Page reads one page of members and writes their messages. Without a channel fallback a job reads one
// channel; with one it reads the same page of every channel, so each customer's channel is chosen with
// all their contacts in view (DECISIONS.md, 41).
func (s *FanoutService) Page(ctx context.Context, t tenant.ID, id uuid.UUID, channel string) error {
	d, err := s.store.Get(ctx, t, id)
	if err != nil {
		return err
	}
	if !d.Accepting() {
		return nil // paused: resume enqueues the page again; cancelled: nothing to do
	}
	if slices.Contains(d.FanoutDone, channel) {
		return nil
	}
	channels := d.PageChannels(channel)
	byChannel := make([]map[uint64]sender.Member, len(channels))
	seen := map[uint64]bool{}
	var ids []uint64
	var first sender.Page
	for i, ch := range channels {
		// The page's customers come from the snapshot, so every channel's page covers the same ids.
		page, err := s.members.Page(ctx, t, d.ID, ch, d.Cursors[channel], s.opts.PageSize)
		if err != nil {
			return err
		}
		if i == 0 {
			first = page
		} else if page.Next != first.Next || page.Done != first.Done {
			return ErrPagesDiffer
		}
		byChannel[i] = make(map[uint64]sender.Member, len(page.Members))
		for _, m := range page.Members {
			if !seen[m.CustomerID] {
				seen[m.CustomerID] = true
				ids = append(ids, m.CustomerID)
			}
			byChannel[i][m.CustomerID] = m
		}
	}
	slices.Sort(ids)
	msgs := make([]sender.NewMessage, 0, len(ids)*len(channels))
	members := make([]sender.Member, len(channels))
	reasons := make([]string, len(channels))
	for _, cid := range ids {
		for i, ch := range channels {
			m, ok := byChannel[i][cid]
			reasons[i] = skipReason(ch, m)
			if !ok {
				// Removed between the reads of this page: no contact on this channel.
				m, reasons[i] = profile(byChannel, cid), "missing_contact"
			}
			members[i] = m
		}
		for i, reason := range d.Choose(reasons) {
			nm, err := s.message(t.UUID(), d, channels[i], members[i], reason)
			if err != nil {
				return err
			}
			msgs = append(msgs, nm)
		}
	}
	now := s.now()
	for _, ch := range channels {
		d.PageRead(ch, first.Next, first.Done, now)
	}
	var next *sender.PageJob
	if !first.Done {
		next = &sender.PageJob{Tenant: t.UUID(), Dispatch: d.ID, Channel: channel}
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

// skipReason says why a channel can't reach a member, or "" when it can.
func skipReason(channel string, m sender.Member) string {
	switch {
	case !m.Consent:
		return "no_consent"
	case m.Contact == "":
		return "missing_contact"
	case channel == "sms" && !phoneRe.MatchString(m.Contact), channel == "email" && !validEmail(m.Contact):
		return "invalid_contact"
	}
	return ""
}

// profile returns a customer's language, time zone and variables from any channel's page, without a
// contact or consent.
func profile(byChannel []map[uint64]sender.Member, customerID uint64) sender.Member {
	for _, c := range byChannel {
		if m, ok := c[customerID]; ok {
			return sender.Member{CustomerID: m.CustomerID, Language: m.Language, Timezone: m.Timezone, Variables: m.Variables}
		}
	}
	return sender.Member{CustomerID: customerID}
}

// message builds a member's message on a channel: skipped with reason, or rendered when reason is "".
func (s *FanoutService) message(tenantID uuid.UUID, d *sender.Dispatch, channel string, m sender.Member, reason string) (sender.NewMessage, error) {
	// The id is derived from the dispatch, customer and channel, so a repeated page writes the same row.
	id := derivedID(d.ID, m.CustomerID, channel)
	lang := d.LanguageFor(m.Language)
	nm := sender.NewMessage{
		ID: id, CustomerID: m.CustomerID, Channel: channel, Language: lang, Variant: d.VariantFor(m.CustomerID),
		Contact: m.Contact, Timezone: m.Timezone, Status: sender.MessageQueued,
	}
	if nm.Timezone == "" {
		nm.Timezone = d.Timezone
	}
	if reason != "" {
		nm.Status, nm.SkipReason = sender.MessageSkipped, reason
		return nm, nil
	}
	unsub := ""
	if channel == "email" {
		unsub = s.opts.UnsubscribeBase + "/u/" + unsubscribe.Sign(s.opts.UnsubscribeKey,
			unsubscribe.Token{Tenant: tenantID, Customer: m.CustomerID, Channel: channel, Campaign: d.CampaignID})
	}
	r, err := d.Render(channel, lang, nm.Variant, sender.FormatVars(lang, m.Variables), s.opts.LinkBase+"/"+shortCode(id), unsub)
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
