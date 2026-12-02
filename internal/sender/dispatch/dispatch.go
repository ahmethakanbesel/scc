// Package dispatch holds a launched campaign as the sender sees it: a frozen copy of the plan and
// content, its status, and how each recipient's message is built (variant, language, rendering).
package dispatch

import (
	"encoding/binary"
	"errors"
	"fmt"
	"hash/fnv"
	"html"
	"slices"
	"strings"
	"time"

	"github.com/google/uuid"

	"github.com/ahmethakanbesel/smart-campaign-composer/internal/domain/emailhtml"
	"github.com/ahmethakanbesel/smart-campaign-composer/internal/domain/personalize"
)

// Status of a dispatch (docs/architecture.md, Dispatch state machine).
type Status string

// Statuses.
const (
	Scheduled Status = "scheduled"
	Freezing  Status = "freezing"
	Sending   Status = "sending"
	Paused    Status = "paused"
	Completed Status = "completed"
	Cancelled Status = "cancelled"
	Failed    Status = "failed"
)

// Errors.
var (
	ErrNotFound = errors.New("dispatch not found")
	ErrVersion  = errors.New("dispatch changed concurrently")
)

// StatusError is returned when an action doesn't fit the status.
type StatusError struct {
	Action string
	Status Status
}

func (e *StatusError) Error() string {
	return fmt.Sprintf("cannot %s a dispatch that is %s", e.Action, e.Status)
}

// Variant is an A/B variant with its share of recipients.
type Variant struct {
	Key    string `json:"key"`
	Weight int    `json:"weight"`
}

// Channel modes (DECISIONS.md, 41).
const (
	// ModeAll sends on every channel, each on its own.
	ModeAll = "all"
	// ModeFirstAvailable sends each customer one message, on the first channel that can reach them.
	ModeFirstAvailable = "first_available"
)

// SkipFallbackNotNeeded is the skip reason of a channel after the one a customer was reached on.
const SkipFallbackNotNeeded = "fallback_not_needed"

// PieceKey identifies a piece of content.
func PieceKey(channel, language, variant string) string {
	return channel + "|" + language + "|" + variant
}

// Dispatch is the aggregate.
type Dispatch struct {
	State
}

// State is the stored form. The dispatch is mostly an immutable copy; only status, cursors and counts
// change.
type State struct {
	ID               uuid.UUID
	CampaignID       uuid.UUID
	Name             string
	Status           Status
	PauseReason      string
	Segment          []byte
	Channels         []string // in order of preference when ChannelMode is first_available
	ChannelMode      string   // ModeAll or ModeFirstAvailable; empty means ModeAll
	Variants         []Variant
	CampaignVars     map[string]string            // "<name>.<language>" → formatted value
	Pieces           map[string]map[string]string // PieceKey → fields
	Languages        []string
	FallbackLanguage string
	Timezone         string
	QuietStart       string // "HH:MM" in the recipient's time zone; empty for none
	QuietEnd         string
	SendAt           time.Time
	Members          map[string]int64
	Cursors          map[string]uint64 // channel → last customer id read
	FanoutDone       []string
	CreatedAt        time.Time
	UpdatedAt        time.Time
	CompletedAt      *time.Time
	Version          int
}

// FromState rebuilds a dispatch.
func FromState(s State) *Dispatch { return &Dispatch{State: s} }

// Start moves a scheduled dispatch to freezing when its time has come.
func (d *Dispatch) Start(now time.Time) error {
	if d.Status != Scheduled {
		return &StatusError{Action: "start", Status: d.Status}
	}
	d.Status, d.UpdatedAt = Freezing, now
	return nil
}

// Frozen records the snapshot's member counts and starts sending. members has the count reachable on
// each channel and "both" for those reachable on SMS and email; the dispatch keeps how many each
// channel is expected to reach, which with a fallback leaves out those an earlier channel reaches.
func (d *Dispatch) Frozen(members map[string]int64, now time.Time) error {
	if d.Status != Freezing {
		return &StatusError{Action: "send", Status: d.Status}
	}
	d.Members = map[string]int64{}
	for i, ch := range d.Channels {
		d.Members[ch] = members[ch]
		if i > 0 && d.FirstAvailable() {
			// Two channels exist, so "both" is exactly the overlap with the earlier one.
			d.Members[ch] = max(members[ch]-members["both"], 0)
		}
	}
	d.Status, d.UpdatedAt = Sending, now
	return nil
}

// FirstAvailable reports whether each customer gets at most one message, on the first channel in
// Channels that can reach them. With one channel it is the same as sending on all.
func (d *Dispatch) FirstAvailable() bool {
	return d.ChannelMode == ModeFirstAvailable && len(d.Channels) > 1
}

// PendingPages returns the page jobs fan-out still has to run, named by channel: one per unfinished
// channel, or with a fallback a single job named after the first channel that reads every channel.
func (d *Dispatch) PendingPages() []string {
	jobs := d.Channels
	if d.FirstAvailable() {
		jobs = d.Channels[:1]
	}
	var out []string
	for _, ch := range jobs {
		if !slices.Contains(d.FanoutDone, ch) {
			out = append(out, ch)
		}
	}
	return out
}

// PageChannels returns the channels a page job reads, in order.
func (d *Dispatch) PageChannels(job string) []string {
	if d.FirstAvailable() {
		return d.Channels
	}
	return []string{job}
}

// Choose decides one customer's messages. reasons has, for each of PageChannels in order, why the
// channel can't reach the customer ("" when it can). The result has the skip reason to record per
// channel, "" for the channel to send on. Without a fallback every reachable channel sends; with one,
// only the first reachable channel sends and the channels after it are skipped as not needed.
func (d *Dispatch) Choose(reasons []string) []string {
	out := slices.Clone(reasons)
	if !d.FirstAvailable() {
		return out
	}
	reached := false
	for i, r := range out {
		switch {
		case reached:
			out[i] = SkipFallbackNotNeeded
		case r == "":
			reached = true
		}
	}
	return out
}

// Fail marks a dispatch that couldn't be frozen.
func (d *Dispatch) Fail(reason string, now time.Time) {
	d.Status, d.PauseReason, d.UpdatedAt = Failed, reason, now
}

// Pause stops admitting and sending messages. reason is "user" or a systemic error code.
func (d *Dispatch) Pause(reason string, now time.Time) error {
	if d.Status != Sending {
		return &StatusError{Action: "pause", Status: d.Status}
	}
	d.Status, d.PauseReason, d.UpdatedAt = Paused, reason, now
	return nil
}

// Resume continues a paused dispatch.
func (d *Dispatch) Resume(now time.Time) error {
	if d.Status != Paused {
		return &StatusError{Action: "resume", Status: d.Status}
	}
	d.Status, d.PauseReason, d.UpdatedAt = Sending, "", now
	return nil
}

// Cancel stops a dispatch for good.
func (d *Dispatch) Cancel(now time.Time) error {
	switch d.Status {
	case Scheduled, Freezing, Sending, Paused:
		d.Status, d.UpdatedAt = Cancelled, now
		return nil
	case Completed, Cancelled, Failed:
	}
	return &StatusError{Action: "cancel", Status: d.Status}
}

// PageRead moves a channel's fan-out cursor; done marks the channel's members all read.
func (d *Dispatch) PageRead(channel string, next uint64, done bool, now time.Time) {
	if d.Cursors == nil {
		d.Cursors = map[string]uint64{}
	}
	d.Cursors[channel] = next
	if done && !slices.Contains(d.FanoutDone, channel) {
		d.FanoutDone = append(d.FanoutDone, channel)
	}
	d.UpdatedAt = now
}

// FanoutComplete reports whether every channel's members were read.
func (d *Dispatch) FanoutComplete() bool {
	for _, ch := range d.Channels {
		if !slices.Contains(d.FanoutDone, ch) {
			return false
		}
	}
	return true
}

// Accepting reports whether messages may be admitted and sent.
func (d *Dispatch) Accepting() bool { return d.Status == Sending }

// VariantFor picks a customer's variant from the weights. The choice depends only on the dispatch and
// the customer, so it is the same on every channel and on every retry.
func (d *Dispatch) VariantFor(customerID uint64) string {
	h := fnv.New64a()
	_, _ = h.Write(d.ID[:])
	var b [8]byte
	binary.BigEndian.PutUint64(b[:], customerID)
	_, _ = h.Write(b[:])
	n := int(h.Sum64() % 100) //nolint:gosec // below 100
	total := 0
	for _, v := range d.Variants {
		total += v.Weight
		if n < total {
			return v.Key
		}
	}
	return d.Variants[len(d.Variants)-1].Key
}

// LanguageFor picks the content language: the customer's when enabled, otherwise the fallback.
func (d *Dispatch) LanguageFor(customerLanguage string) string {
	if slices.Contains(d.Languages, customerLanguage) {
		return customerLanguage
	}
	return d.FallbackLanguage
}

// Rendered is a message ready for the provider.
type Rendered struct {
	Text            string `json:"text,omitempty"`
	Subject         string `json:"subject,omitempty"`
	Preview         string `json:"preview,omitempty"`
	HTML            string `json:"html,omitempty"`
	Link            string `json:"link"`
	UnsubscribeLink string `json:"unsubscribe_link"`
}

// Render fills a piece with the customer's values. The tracked link is per message and has a fixed
// length, which the length checks counted; unsubscribe is the email's signed unsubscribe link (SMS
// ends with an opt-out keyword instead).
func (d *Dispatch) Render(channel, language, variant string, vars map[string]string, link, unsubscribe string) (Rendered, error) {
	fields, ok := d.Pieces[PieceKey(channel, language, variant)]
	if !ok {
		return Rendered{}, fmt.Errorf("no content for %s/%s/%s", channel, language, variant)
	}
	all := map[string]string{"link": link}
	for k, v := range vars {
		all[k] = v
	}
	for k, v := range d.CampaignVars {
		if name, lang, ok := strings.Cut(k, "."); ok && lang == language {
			all[name] = v
		}
	}
	render := func(text string) (string, error) {
		t, err := personalize.Parse(text)
		if err != nil {
			return "", err
		}
		if emailhtml.IsHTML(text) {
			return t.RenderEscaped(all, MaxLens, html.EscapeString), nil
		}
		return t.Render(all, MaxLens), nil
	}
	out := Rendered{Link: link, UnsubscribeLink: unsubscribe}
	var err error
	switch channel {
	case "sms":
		body, e := render(fields["text"])
		out.Text, err = body+"\n"+personalize.SMSOptOut(language), e
	case "email":
		var parts [5]string
		var errs []error
		for i, f := range []string{"subject", "preview", "headline", "body", "button"} {
			v, e := render(fields[f])
			parts[i] = v
			errs = append(errs, e)
		}
		out.Subject, out.Preview = parts[0], parts[1]
		out.HTML = emailHTML(language, parts[2], parts[3], parts[4], parts[1], link, unsubscribe)
		err = errors.Join(errs...)
	}
	return out, err
}

// MaxLens are the catalog's maximum lengths; values are cut to them when rendering.
var MaxLens = map[string]int{
	"first_name": 20, "last_name": 20, "city": 20, "last_cart_product": 30, "last_cart_price": 16,
	"cart_item_count": 3, "loyalty_tier": 10, "discount": 4, "coupon_code": 16, "expiry_date": 12,
	"link": 21,
}
