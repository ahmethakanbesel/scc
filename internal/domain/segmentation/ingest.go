// Intake data: customer profiles, events and consent changes from outside (DECISIONS.md, 3 and 34).
// Every event gets its own result: ok, drop (with a reason) or retry.

package segmentation

import (
	"context"
	"time"

	"github.com/google/uuid"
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
