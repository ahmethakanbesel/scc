// Package campaign holds the campaign aggregate: brief → plan → content → approval →
// launch (docs/architecture.md, Campaign state machine).
package campaign

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"slices"
	"sort"
	"time"

	"github.com/google/uuid"

	"github.com/ahmethakanbesel/smart-campaign-composer/internal/domain/composer"
)

// Status of a campaign.
type Status string

// Statuses.
const (
	Draft     Status = "draft"
	Ready     Status = "ready"
	Approved  Status = "approved"
	Launched  Status = "launched"
	Cancelled Status = "cancelled"
)

// PieceStatus of one piece of content.
type PieceStatus string

// Piece statuses.
const (
	Pending    PieceStatus = "pending"
	Generating PieceStatus = "generating"
	Valid      PieceStatus = "valid"
	Invalid    PieceStatus = "invalid"
	Failed     PieceStatus = "failed"
	Stale      PieceStatus = "stale" // written for an earlier plan
)

// Sources of content.
const (
	FromLLM    = "llm"
	FromManual = "manual"
)

// Errors.
var (
	ErrNotFound      = errors.New("campaign not found")
	ErrVersion       = errors.New("campaign was changed by someone else")
	ErrUnknownPiece  = errors.New("no such piece in the content grid")
	ErrNoPlan        = errors.New("campaign has no plan")
	ErrNotAllowed    = errors.New("not allowed for this user")
	ErrNotGenerating = errors.New("piece is not being generated")
)

// StatusError is returned when an action doesn't fit the current status.
type StatusError struct {
	Action string
	Status Status
}

func (e *StatusError) Error() string {
	return fmt.Sprintf("cannot %s a campaign that is %s", e.Action, e.Status)
}

// Key identifies a piece: one channel, language and variant.
type Key struct {
	Channel  string
	Language string
	Variant  string
}

// Piece is the content for one key.
type Piece struct {
	Key
	Fields    map[string]string
	Status    PieceStatus
	Source    string
	Problems  []composer.Problem
	Version   int
	UpdatedAt time.Time
}

// Approval records who approved which exact content.
type Approval struct {
	By          uuid.UUID
	At          time.Time
	ContentHash string
}

// Campaign is the aggregate.
type Campaign struct {
	id         uuid.UUID
	name       string
	brief      string
	status     Status
	plan       *composer.Plan
	languages  []string
	pieces     map[Key]*Piece
	approval   *Approval
	dispatchID *uuid.UUID
	launchedAt *time.Time
	// handoverError is set when the sender refused the campaign or never accepted it (DECISIONS.md, 39).
	handoverError string
	createdBy     uuid.UUID
	createdAt     time.Time
	updatedAt     time.Time
	version       int
}

// New starts a draft from a brief. Content is written in languages.
func New(id uuid.UUID, brief string, languages []string, createdBy uuid.UUID, now time.Time) *Campaign {
	return &Campaign{
		id: id, name: "", brief: brief, status: Draft, languages: slices.Clone(languages), pieces: map[Key]*Piece{},
		createdBy: createdBy, createdAt: now, updatedAt: now,
	}
}

// ID returns the campaign id.
func (c *Campaign) ID() uuid.UUID { return c.id }

// Status returns the status.
func (c *Campaign) Status() Status { return c.status }

// Version returns the version for optimistic locking.
func (c *Campaign) Version() int { return c.version }

// Plan returns the plan, or nil.
func (c *Campaign) Plan() *composer.Plan { return c.plan }

// Brief returns the marketer's brief.
func (c *Campaign) Brief() string { return c.brief }

// Languages returns the content languages.
func (c *Campaign) Languages() []string { return slices.Clone(c.languages) }

// Editable reports whether plan and content may change.
func (c *Campaign) Editable(action string) error {
	switch c.status {
	case Draft, Ready, Approved:
		return nil
	case Launched, Cancelled:
	}
	return &StatusError{Action: action, Status: c.status}
}

// SetPlan replaces the plan. Content follows only where it has to: a new segment or schedule keeps
// it; a new tone or new campaign values make every piece out of date; a variant whose angle changed
// goes out of date; new keys start pending. Any approval is withdrawn.
func (c *Campaign) SetPlan(p composer.Plan, now time.Time) error {
	if err := c.Editable("change the plan of"); err != nil {
		return err
	}
	old := c.plan
	c.plan = &p
	if p.Name != "" {
		c.name = p.Name
	}
	toneOrValues := old == nil || old.Tone != p.Tone || !sameVars(old.CampaignVars, p.CampaignVars)
	angles := map[string]string{}
	if old != nil {
		for _, v := range old.Variants {
			angles[v.Key] = v.Angle
		}
	}
	grid := map[Key]*Piece{}
	for _, k := range c.grid() {
		prev, ok := c.pieces[k]
		switch {
		case ok && len(prev.Fields) > 0 && !toneOrValues && angles[k.Variant] == angleOf(p, k.Variant):
			grid[k] = prev // still fits the plan
		case ok && len(prev.Fields) > 0:
			prev.Status, prev.Problems, prev.UpdatedAt = Stale, nil, now
			grid[k] = prev
		default:
			grid[k] = &Piece{Key: k, Fields: map[string]string{}, Status: Pending, Source: FromLLM, UpdatedAt: now}
		}
	}
	c.pieces = grid
	c.approval = nil
	c.status = Draft
	c.recompute()
	c.touch(now)
	return nil
}

func angleOf(p composer.Plan, key string) string {
	for _, v := range p.Variants {
		if v.Key == key {
			return v.Angle
		}
	}
	return ""
}

func sameVars(a, b composer.CampaignVars) bool {
	same := a.CouponCode == b.CouponCode && a.ExpiryDate == b.ExpiryDate
	switch {
	case a.Discount == nil || b.Discount == nil:
		return same && a.Discount == b.Discount
	default:
		return same && *a.Discount == *b.Discount
	}
}

// grid lists every channel × language × variant of the plan.
func (c *Campaign) grid() []Key {
	if c.plan == nil {
		return nil
	}
	var keys []Key
	for _, ch := range c.plan.Channels {
		for _, lang := range c.languages {
			for _, v := range c.plan.Variants {
				keys = append(keys, Key{Channel: ch, Language: lang, Variant: v.Key})
			}
		}
	}
	return keys
}

// Pieces returns the content grid in a stable order.
func (c *Campaign) Pieces() []Piece {
	out := make([]Piece, 0, len(c.pieces))
	for _, p := range c.pieces {
		cp := *p
		cp.Fields = maps.Clone(p.Fields)
		out = append(out, cp)
	}
	sort.Slice(out, func(i, j int) bool {
		a, b := out[i].Key, out[j].Key
		if a.Channel != b.Channel {
			return a.Channel > b.Channel // sms before email
		}
		if a.Language != b.Language {
			return slices.Index(c.languages, a.Language) < slices.Index(c.languages, b.Language)
		}
		return a.Variant < b.Variant
	})
	return out
}

// Piece returns one piece.
func (c *Campaign) Piece(k Key) (Piece, bool) {
	p, ok := c.pieces[k]
	if !ok {
		return Piece{}, false
	}
	cp := *p
	cp.Fields = maps.Clone(p.Fields)
	return cp, true
}

// ContentStale reports whether any piece was written for an earlier plan.
func (c *Campaign) ContentStale() bool {
	for _, p := range c.pieces {
		if p.Status == Stale {
			return true
		}
	}
	return false
}

// StartGenerating marks pieces as being written.
func (c *Campaign) StartGenerating(keys []Key, now time.Time) error {
	if err := c.Editable("write content for"); err != nil {
		return err
	}
	for _, k := range keys {
		p, ok := c.pieces[k]
		if !ok {
			return ErrUnknownPiece
		}
		p.Status, p.UpdatedAt = Generating, now
	}
	c.recompute()
	c.touch(now)
	return nil
}

// SetPiece stores content for a key with its check results. Editing content withdraws an approval.
func (c *Campaign) SetPiece(k Key, fields map[string]string, problems []composer.Problem, source string, now time.Time) error {
	if err := c.Editable("edit content of"); err != nil {
		return err
	}
	p, ok := c.pieces[k]
	if !ok {
		return ErrUnknownPiece
	}
	p.Fields, p.Problems, p.Source, p.UpdatedAt = maps.Clone(fields), problems, source, now
	p.Status = Valid
	if len(problems) > 0 {
		p.Status = Invalid
	}
	p.Version++
	if c.status == Approved {
		c.status, c.approval = Ready, nil
	}
	c.recompute()
	c.touch(now)
	return nil
}

// FailPiece records that writing a piece failed (the model declined or the provider was down).
func (c *Campaign) FailPiece(k Key, problem composer.Problem, now time.Time) error {
	p, ok := c.pieces[k]
	if !ok {
		return ErrUnknownPiece
	}
	p.Status, p.Problems, p.UpdatedAt = Failed, []composer.Problem{problem}, now
	c.recompute()
	c.touch(now)
	return nil
}

// recompute derives draft/ready from the content: ready when every piece passed its checks.
func (c *Campaign) recompute() {
	if c.status != Draft && c.status != Ready && c.status != Approved {
		return
	}
	complete := c.plan != nil && len(c.pieces) > 0
	for _, p := range c.pieces {
		complete = complete && p.Status == Valid
	}
	switch {
	case !complete:
		c.status, c.approval = Draft, nil
	case c.status == Draft:
		c.status = Ready
	}
}

// Approve records an approval of the current content.
func (c *Campaign) Approve(by uuid.UUID, now time.Time) error {
	if c.status != Ready {
		return &StatusError{Action: "approve", Status: c.status}
	}
	c.approval = &Approval{By: by, At: now, ContentHash: c.ContentHash()}
	c.status = Approved
	c.touch(now)
	return nil
}

// Approval returns the approval, if any.
func (c *Campaign) Approval() *Approval { return c.approval }

// Launch freezes the approved campaign for sending. The sender gets it afterwards through the
// handover job (DECISIONS.md, 39).
func (c *Campaign) Launch(now time.Time) error {
	if c.status != Approved {
		return &StatusError{Action: "launch", Status: c.status}
	}
	if c.approval == nil || c.approval.ContentHash != c.ContentHash() {
		return &StatusError{Action: "launch", Status: Ready}
	}
	c.launchedAt = &now
	c.status = Launched
	c.touch(now)
	return nil
}

// HandingOver reports whether the campaign was launched but the sender hasn't accepted it yet.
func (c *Campaign) HandingOver() bool {
	return c.status == Launched && c.dispatchID == nil && c.handoverError == ""
}

// HandedOver records the sender's dispatch. Recording the same dispatch again changes nothing.
func (c *Campaign) HandedOver(dispatchID uuid.UUID, now time.Time) error {
	if c.status != Launched || c.handoverError != "" {
		return &StatusError{Action: "hand over", Status: c.status}
	}
	if c.dispatchID != nil {
		if *c.dispatchID == dispatchID {
			return nil
		}
		return &StatusError{Action: "hand over", Status: c.status}
	}
	c.dispatchID = &dispatchID
	c.touch(now)
	return nil
}

// HandoverFailed records that the sender refused the campaign or never accepted it; nothing is sent.
func (c *Campaign) HandoverFailed(code string, now time.Time) error {
	if !c.HandingOver() {
		return &StatusError{Action: "fail the handover of", Status: c.status}
	}
	c.handoverError = code
	c.touch(now)
	return nil
}

// HandoverError is the reason the handover failed, or empty.
func (c *Campaign) HandoverError() string { return c.handoverError }

// HandoverQueue is the api's outbox queue.
const HandoverQueue = "outbox"

// HandoverJob gives a launched campaign to the sender. It is inserted in the launch transaction.
type HandoverJob struct {
	Tenant   uuid.UUID `json:"tenant"`
	Campaign uuid.UUID `json:"campaign"`
}

// Kind names the job.
func (HandoverJob) Kind() string { return "campaign_handover" }

// RejectedError is the sender refusing a campaign; trying again won't help.
type RejectedError struct{ Code string }

func (e *RejectedError) Error() string { return "sender rejected the campaign: " + e.Code }

// Cancel stops a campaign that hasn't been launched. A launched send is cancelled in the sender.
func (c *Campaign) Cancel(now time.Time) error {
	if err := c.Editable("cancel"); err != nil {
		return err
	}
	c.status = Cancelled
	c.touch(now)
	return nil
}

// DispatchID returns the sender's dispatch id after launch.
func (c *Campaign) DispatchID() *uuid.UUID { return c.dispatchID }

// ContentHash identifies the exact content that would be sent.
func (c *Campaign) ContentHash() string {
	type entry struct {
		Key    Key
		Fields map[string]string
	}
	var entries []entry
	for _, p := range c.Pieces() {
		entries = append(entries, entry{p.Key, p.Fields})
	}
	planJSON, _ := json.Marshal(c.plan) // plain struct
	b, _ := json.Marshal(struct {
		Plan    json.RawMessage
		Entries []entry
	}{planJSON, entries})
	sum := sha256.Sum256(b)
	return hex.EncodeToString(sum[:])
}

func (c *Campaign) touch(now time.Time) { c.updatedAt = now }

// ContentWritten records that a round of content generation finished: the status follows the pieces
// (ready when every piece passed its checks).
func (c *Campaign) ContentWritten(now time.Time) {
	c.recompute()
	c.touch(now)
}

// Saved records the version a store wrote.
func (c *Campaign) Saved(version int) { c.version = version }

// State is the stored form of a campaign.
type State struct {
	ID            uuid.UUID
	Name          string
	Brief         string
	Status        Status
	Plan          *composer.Plan
	Languages     []string
	Pieces        []Piece
	Approval      *Approval
	DispatchID    *uuid.UUID
	LaunchedAt    *time.Time
	HandoverError string
	CreatedBy     uuid.UUID
	CreatedAt     time.Time
	UpdatedAt     time.Time
	Version       int
}

// FromState rebuilds a campaign from storage.
func FromState(s State) *Campaign {
	c := &Campaign{
		id: s.ID, name: s.Name, brief: s.Brief, status: s.Status, plan: s.Plan, languages: s.Languages,
		pieces: map[Key]*Piece{}, approval: s.Approval, dispatchID: s.DispatchID, launchedAt: s.LaunchedAt,
		handoverError: s.HandoverError, createdBy: s.CreatedBy, createdAt: s.CreatedAt, updatedAt: s.UpdatedAt, version: s.Version,
	}
	for _, p := range s.Pieces {
		cp := p
		c.pieces[p.Key] = &cp
	}
	return c
}

// State returns the stored form.
func (c *Campaign) State() State {
	return State{
		ID: c.id, Name: c.name, Brief: c.brief, Status: c.status, Plan: c.plan, Languages: c.languages,
		Pieces: c.Pieces(), Approval: c.approval, DispatchID: c.dispatchID, LaunchedAt: c.launchedAt,
		HandoverError: c.handoverError, CreatedBy: c.createdBy, CreatedAt: c.createdAt, UpdatedAt: c.updatedAt, Version: c.version,
	}
}
