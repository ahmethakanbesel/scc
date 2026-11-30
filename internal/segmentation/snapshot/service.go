package snapshot

import (
	"context"
	"errors"
	"log/slog"
	"sync"
	"time"

	"github.com/google/uuid"

	"github.com/ahmethakanbesel/smart-campaign-composer/internal/platform/tenant"
	"github.com/ahmethakanbesel/smart-campaign-composer/internal/segmentation/rule"
)

// Store keeps snapshots. It is implemented by the ClickHouse store.
type Store interface {
	Get(ctx context.Context, t tenant.ID, id uuid.UUID) (*Snapshot, error)
	Save(ctx context.Context, t tenant.ID, s *Snapshot) error
	// Build replaces any earlier members of the snapshot with the rule's members at asOf and returns
	// the number of members per channel with consent and a contact.
	Build(ctx context.Context, t tenant.ID, id uuid.UUID, r rule.Rule, asOf time.Time) (map[string]int64, error)
	Members(ctx context.Context, t tenant.ID, id uuid.UUID, channel string, after uint64, limit int) (Page, error)
}

// Service creates snapshots and serves their members.
type Service struct {
	store      Store
	staleAfter time.Duration
	now        func() time.Time
	log        *slog.Logger

	slots  chan struct{}
	mu     sync.Mutex
	ctx    context.Context
	wg     sync.WaitGroup
	closed bool
}

// NewService returns a snapshot service. Builds run in the background, at most maxConcurrent at a
// time, and stop when Run's context ends.
func NewService(store Store, maxConcurrent int, staleAfter time.Duration, now func() time.Time, log *slog.Logger) *Service {
	return &Service{store: store, staleAfter: staleAfter, now: now, log: log, slots: make(chan struct{}, max(maxConcurrent, 1)), ctx: context.Background()}
}

// Run owns the background builds: it returns when ctx ends and every build has stopped.
func (s *Service) Run(ctx context.Context) error {
	s.mu.Lock()
	s.ctx = ctx
	s.mu.Unlock()
	<-ctx.Done()
	s.mu.Lock()
	s.closed = true
	s.mu.Unlock()
	s.wg.Wait()
	return nil
}

// Create starts building a snapshot, or returns the existing one. Repeating a request is harmless; a
// failed or stuck snapshot is built again.
func (s *Service) Create(ctx context.Context, t tenant.ID, id uuid.UUID, r rule.Rule, asOf time.Time) (*Snapshot, error) {
	ruleJSON, err := r.MarshalJSON()
	if err != nil {
		return nil, err
	}
	now := s.now()
	snap, err := s.store.Get(ctx, t, id)
	switch {
	case err == nil:
		if !snap.Matches(r.Hash(), asOf) {
			return nil, ErrRuleChanged
		}
		if !snap.NeedsBuild(now, s.staleAfter) {
			return snap, nil
		}
		snap.Restart(now)
	case errors.Is(err, ErrNotFound):
		snap = Start(id, string(ruleJSON), r.Hash(), asOf, now)
	default:
		return nil, err
	}
	if err := s.store.Save(ctx, t, snap); err != nil {
		return nil, err
	}
	s.build(t, snap, r) //nolint:contextcheck // a build outlives the request; Run owns it
	return snap, nil
}

func (s *Service) build(t tenant.ID, snap *Snapshot, r rule.Rule) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.closed {
		return // the sender asks again after a restart
	}
	ctx := s.ctx
	s.wg.Go(func() {
		select {
		case s.slots <- struct{}{}:
			defer func() { <-s.slots }()
		case <-ctx.Done():
			return
		}
		state := snap.State()
		b := FromState(state)
		members, err := s.store.Build(ctx, t, b.ID(), r, state.AsOf)
		if err != nil {
			s.log.ErrorContext(ctx, "snapshot build failed", "snapshot", b.ID(), "error", err)
			b.Fail("build_failed", s.now())
		} else {
			b.Finish(members, s.now())
		}
		if err := s.store.Save(context.WithoutCancel(ctx), t, b); err != nil {
			s.log.ErrorContext(ctx, "snapshot status not saved", "snapshot", b.ID(), "error", err)
		}
	})
}

// Get returns a snapshot.
func (s *Service) Get(ctx context.Context, t tenant.ID, id uuid.UUID) (*Snapshot, error) {
	return s.store.Get(ctx, t, id)
}

// Members returns one page of a ready snapshot's members for a channel, ordered by customer id.
func (s *Service) Members(ctx context.Context, t tenant.ID, id uuid.UUID, channel string, after uint64, limit int) (Page, error) {
	snap, err := s.store.Get(ctx, t, id)
	if err != nil {
		return Page{}, err
	}
	if snap.Status() != Ready {
		return Page{}, ErrNotReady
	}
	return s.store.Members(ctx, t, id, channel, after, limit)
}
