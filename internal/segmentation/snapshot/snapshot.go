// Package snapshot freezes a rule's members at a fixed time so a send reads a stable list
// (DECISIONS.md, 12 and 13). Building runs in ClickHouse; the sender polls the status and asks again
// when a snapshot is missing or stuck.
package snapshot

import (
	"errors"
	"time"

	"github.com/google/uuid"
)

// Status of a snapshot.
type Status string

// Statuses.
const (
	Running Status = "running"
	Ready   Status = "ready"
	Failed  Status = "failed"
)

// Errors.
var (
	ErrNotFound    = errors.New("snapshot not found")
	ErrNotReady    = errors.New("snapshot is not ready")
	ErrRuleChanged = errors.New("snapshot id was used with a different rule or time")
)

// Snapshot is the frozen membership of one rule at as_of.
type Snapshot struct {
	id        uuid.UUID
	rule      string
	ruleHash  string
	asOf      time.Time
	status    Status
	err       string
	members   map[string]int64
	updatedAt time.Time
}

// State is the stored form of a Snapshot.
type State struct {
	ID        uuid.UUID
	Rule      string // normalized rule JSON; its hash is stored with it
	RuleHash  string
	AsOf      time.Time
	Status    Status
	Error     string
	Members   map[string]int64
	UpdatedAt time.Time
}

// Start returns a new running snapshot.
func Start(id uuid.UUID, ruleJSON, ruleHash string, asOf, now time.Time) *Snapshot {
	return &Snapshot{id: id, rule: ruleJSON, ruleHash: ruleHash, asOf: storedTime(asOf), status: Running, updatedAt: now}
}

// FromState rebuilds a snapshot from storage.
func FromState(s State) *Snapshot {
	return &Snapshot{id: s.ID, rule: s.Rule, ruleHash: s.RuleHash, asOf: s.AsOf, status: s.Status, err: s.Error, members: s.Members, updatedAt: s.UpdatedAt}
}

// State returns the stored form.
func (s *Snapshot) State() State {
	return State{ID: s.id, Rule: s.rule, RuleHash: s.ruleHash, AsOf: s.asOf, Status: s.status, Error: s.err, Members: s.members, UpdatedAt: s.updatedAt}
}

// ID returns the snapshot id.
func (s *Snapshot) ID() uuid.UUID { return s.id }

// Status returns the current status.
func (s *Snapshot) Status() Status { return s.status }

// Matches reports whether a request for the same id asks for the same rule and time.
func (s *Snapshot) Matches(ruleHash string, asOf time.Time) bool {
	return s.ruleHash == ruleHash && s.asOf.Equal(storedTime(asOf))
}

// storedTime is a time at the precision ClickHouse keeps (milliseconds), so a repeated request matches
// the stored snapshot.
func storedTime(t time.Time) time.Time { return t.UTC().Truncate(time.Millisecond) }

// NeedsBuild reports whether the snapshot must be built (again): it failed, or it has been running
// longer than staleAfter (the process building it probably died).
func (s *Snapshot) NeedsBuild(now time.Time, staleAfter time.Duration) bool {
	switch s.status {
	case Failed:
		return true
	case Running:
		return now.Sub(s.updatedAt) > staleAfter
	case Ready:
	}
	return false
}

// Restart marks the snapshot as running again.
func (s *Snapshot) Restart(now time.Time) {
	s.status, s.err, s.members, s.updatedAt = Running, "", nil, now
}

// Finish records the member counts per channel.
func (s *Snapshot) Finish(members map[string]int64, now time.Time) {
	s.status, s.members, s.updatedAt = Ready, members, now
}

// Fail records why building failed.
func (s *Snapshot) Fail(reason string, now time.Time) {
	s.status, s.err, s.updatedAt = Failed, reason, now
}

// Member is one customer of a snapshot as the sender needs it.
type Member struct {
	CustomerID uint64
	Contact    string // phone or email for the requested channel; empty when missing
	Language   string
	Timezone   string
	Consent    bool // consent for the channel at read time
	Variables  map[string]string
}

// Page is one page of members. Next is the cursor for the following page; Done is set on the last.
type Page struct {
	Members []Member
	Next    uint64
	Done    bool
}
