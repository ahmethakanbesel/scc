// Package ingest accepts customer profiles, events and consent changes from outside (DECISIONS.md, 3
// and 34). Every event gets its own result: ok, drop (with a reason) or retry.
package ingest

import (
	"context"
	"time"

	"github.com/google/uuid"

	"github.com/ahmethakanbesel/smart-campaign-composer/internal/platform/tenant"
)

// Event is something a customer did.
type Event struct {
	ID         uuid.UUID
	CustomerID uint64
	Type       string
	OccurredAt time.Time
	Product    string
	Price      float64
	Quantity   int
	Properties map[string]string
}

// ConsentChange grants or withdraws consent for one channel.
type ConsentChange struct {
	ID         uuid.UUID
	CustomerID uint64
	Channel    string
	Granted    bool
	Source     string
	ChangedAt  time.Time
}

// Customer is a customer profile.
type Customer struct {
	ID          uint64
	FirstName   string
	LastName    string
	Email       string
	Phone       string
	City        string
	Language    string
	Timezone    string
	LoyaltyTier string
	SignupAt    time.Time
}

// Results.
const (
	OK    = "ok"
	Drop  = "drop"
	Retry = "retry"
)

// Drop and adjustment reasons.
const (
	ReasonTooOld             = "too_old"
	ReasonTooManyProperties  = "too_many_properties"
	ReasonDuplicateInBatch   = "duplicate_in_batch"
	ReasonStorageUnavailable = "storage_unavailable"
)

// Result is the outcome for one event or change.
type Result struct {
	ID     string
	Result string
	Reason string
}

// Summary counts results and lists them in request order.
type Summary struct {
	Results []Result
	Stored  int
	Dropped int
	Retry   int
	Clamped int // future timestamps moved to now
}

// Lane separates live traffic from bulk loads, so a backfill can't delay live events
// (DECISIONS.md, 37).
type Lane int

// Lanes.
const (
	Live Lane = iota
	Historical
)

type laneKey struct{}

// WithLane marks a request's lane; httpapi sets it from how the caller authenticated.
func WithLane(ctx context.Context, l Lane) context.Context {
	return context.WithValue(ctx, laneKey{}, l)
}

// LaneFrom returns the request's lane (Live when unset).
func LaneFrom(ctx context.Context) Lane {
	l, _ := ctx.Value(laneKey{}).(Lane)
	return l
}

// Writer stores accepted data. token deduplicates a retried request.
type Writer interface {
	WriteEvents(ctx context.Context, t tenant.ID, events []Event, token string) error
	WriteConsent(ctx context.Context, t tenant.ID, changes []ConsentChange, token string) error
	UpsertCustomers(ctx context.Context, t tenant.ID, customers []Customer, now time.Time) error
}

// Limits bound what intake accepts.
type Limits struct {
	MaxProperties int
	FutureClamp   time.Duration
	MaxEventAge   time.Duration
}

// Service checks and stores intake data.
type Service struct {
	writer Writer
	limits Limits
	now    func() time.Time
}

// NewService returns an intake service.
func NewService(w Writer, limits Limits, now func() time.Time) *Service {
	return &Service{writer: w, limits: limits, now: now}
}

// Events checks each event and stores the accepted ones. When storage fails, accepted events get
// "retry" so the caller resends them with the same idempotency key.
func (s *Service) Events(ctx context.Context, t tenant.ID, events []Event, idempotencyKey string) (Summary, error) {
	now := s.now().UTC()
	var sum Summary
	accepted := make([]Event, 0, len(events))
	seen := make(map[uuid.UUID]bool, len(events))
	for _, e := range events {
		r := Result{ID: e.ID.String(), Result: OK}
		switch {
		case seen[e.ID]:
			r.Result, r.Reason = Drop, ReasonDuplicateInBatch
		case now.Sub(e.OccurredAt) > s.limits.MaxEventAge:
			r.Result, r.Reason = Drop, ReasonTooOld
		case len(e.Properties) > s.limits.MaxProperties:
			r.Result, r.Reason = Drop, ReasonTooManyProperties
		default:
			if e.OccurredAt.Sub(now) > s.limits.FutureClamp {
				e.OccurredAt = now
				sum.Clamped++
			}
			accepted = append(accepted, e)
		}
		seen[e.ID] = true
		sum.Results = append(sum.Results, r)
	}
	if len(accepted) > 0 {
		if err := s.writer.WriteEvents(ctx, t, accepted, idempotencyKey); err != nil {
			markRetry(&sum)
			return sum, err
		}
	}
	tally(&sum)
	return sum, nil
}

// Consent stores consent changes.
func (s *Service) Consent(ctx context.Context, t tenant.ID, changes []ConsentChange, idempotencyKey string) (Summary, error) {
	now := s.now().UTC()
	var sum Summary
	accepted := make([]ConsentChange, 0, len(changes))
	seen := make(map[uuid.UUID]bool, len(changes))
	for _, c := range changes {
		r := Result{ID: c.ID.String(), Result: OK}
		if seen[c.ID] {
			r.Result, r.Reason = Drop, ReasonDuplicateInBatch
		} else {
			if c.ChangedAt.Sub(now) > s.limits.FutureClamp {
				c.ChangedAt = now
				sum.Clamped++
			}
			accepted = append(accepted, c)
		}
		seen[c.ID] = true
		sum.Results = append(sum.Results, r)
	}
	if len(accepted) > 0 {
		if err := s.writer.WriteConsent(ctx, t, accepted, idempotencyKey); err != nil {
			markRetry(&sum)
			return sum, err
		}
	}
	tally(&sum)
	return sum, nil
}

// Customers stores customer profiles.
func (s *Service) Customers(ctx context.Context, t tenant.ID, customers []Customer) error {
	return s.writer.UpsertCustomers(ctx, t, customers, s.now().UTC())
}

func markRetry(sum *Summary) {
	for i := range sum.Results {
		if sum.Results[i].Result == OK {
			sum.Results[i].Result, sum.Results[i].Reason = Retry, ReasonStorageUnavailable
		}
	}
	tally(sum)
}

func tally(sum *Summary) {
	sum.Stored, sum.Dropped, sum.Retry = 0, 0, 0
	for _, r := range sum.Results {
		switch r.Result {
		case OK:
			sum.Stored++
		case Drop:
			sum.Dropped++
		case Retry:
			sum.Retry++
		}
	}
}
