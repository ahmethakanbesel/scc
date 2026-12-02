package sender

import (
	"context"
	"time"

	"github.com/google/uuid"

	"github.com/ahmethakanbesel/smart-campaign-composer/internal/domain/sender"
	"github.com/ahmethakanbesel/smart-campaign-composer/internal/platform/tenant"
)

// Control actions on a running dispatch.
const (
	ActionPause  = "pause"
	ActionResume = "resume"
	ActionCancel = "cancel"
)

// DispatchStore keeps dispatches and their messages for the dispatch use cases.
type DispatchStore interface {
	// Create stores a new dispatch and schedules its freeze; a repeat for the same campaign returns
	// the first one.
	Create(ctx context.Context, t tenant.ID, d *sender.Dispatch) (*sender.Dispatch, error)
	Get(ctx context.Context, t tenant.ID, id uuid.UUID) (*sender.Dispatch, error)
	// Control loads the dispatch locked, applies the change and saves it with the side effects of
	// action (resume enqueues unfinished pages, cancel cancels unsent messages) in one transaction.
	Control(ctx context.Context, t tenant.ID, id uuid.UUID, apply func(d *sender.Dispatch) error, action string) (*sender.Dispatch, error)
	Messages(ctx context.Context, t tenant.ID, dispatchID uuid.UUID, statuses []string, after uuid.UUID, limit int) ([]sender.MessageRow, error)
	Retry(ctx context.Context, t tenant.ID, dispatchID uuid.UUID, ids []uuid.UUID) (int, error)
	Suppress(ctx context.Context, t tenant.ID, customerID uint64, channel, reason string) (bool, error)
	ApplyCallback(ctx context.Context, t tenant.ID, c sender.Callback) (bool, error)
	Stats(ctx context.Context, t tenant.ID, id uuid.UUID, window time.Duration) (sender.Stats, error)
}

// DispatchService runs the dispatch use cases: accepting a campaign, pausing, resuming and
// cancelling it, retrying failed messages, opt-outs and provider callbacks, and its live numbers.
type DispatchService struct {
	store DispatchStore
	now   func() time.Time
}

// NewDispatchService returns the dispatch use cases.
func NewDispatchService(store DispatchStore, now func() time.Time) *DispatchService {
	return &DispatchService{store: store, now: now}
}

// Create accepts a launched campaign. A send time in the past means now. Repeating the request for the
// same campaign returns the first dispatch.
func (s *DispatchService) Create(ctx context.Context, t tenant.ID, st sender.State) (*sender.Dispatch, error) {
	if now := s.now().UTC(); st.SendAt.Before(now) {
		st.SendAt = now
	}
	return s.store.Create(ctx, t, sender.FromState(st))
}

// Get returns a dispatch.
func (s *DispatchService) Get(ctx context.Context, t tenant.ID, id uuid.UUID) (*sender.Dispatch, error) {
	return s.store.Get(ctx, t, id)
}

// Control pauses, resumes or cancels a dispatch. The dispatch decides whether its status allows it.
func (s *DispatchService) Control(ctx context.Context, t tenant.ID, id uuid.UUID, action string) (*sender.Dispatch, error) {
	now := s.now()
	return s.store.Control(ctx, t, id, func(d *sender.Dispatch) error {
		switch action {
		case ActionPause:
			return d.Pause("user", now)
		case ActionResume:
			return d.Resume(now)
		default:
			return d.Cancel(now)
		}
	}, action)
}

// Messages lists a dispatch's messages with the given statuses, ordered by id.
func (s *DispatchService) Messages(ctx context.Context, t tenant.ID, id uuid.UUID, statuses []string, after uuid.UUID, limit int) ([]sender.MessageRow, error) {
	return s.store.Messages(ctx, t, id, statuses, after, limit)
}

// Retry queues failed and dead messages again and returns how many were queued.
func (s *DispatchService) Retry(ctx context.Context, t tenant.ID, id uuid.UUID, ids []uuid.UUID) (int, error) {
	return s.store.Retry(ctx, t, id, ids)
}

// Suppress records an opt-out; it reports whether it was new.
func (s *DispatchService) Suppress(ctx context.Context, t tenant.ID, customerID uint64, channel, reason string) (bool, error) {
	return s.store.Suppress(ctx, t, customerID, channel, reason)
}

// ApplyCallback records a provider's delivery event; it reports whether the event was new.
func (s *DispatchService) ApplyCallback(ctx context.Context, t tenant.ID, c sender.Callback) (bool, error) {
	return s.store.ApplyCallback(ctx, t, c)
}

// Stats returns a dispatch's live numbers over the last window.
func (s *DispatchService) Stats(ctx context.Context, t tenant.ID, id uuid.UUID, window time.Duration) (sender.Stats, error) {
	return s.store.Stats(ctx, t, id, window)
}
