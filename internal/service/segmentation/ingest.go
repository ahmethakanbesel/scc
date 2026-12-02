// Intake: checks customer profiles, events and consent changes and stores the accepted ones
// (DECISIONS.md, 3 and 34). Every event gets its own result: ok, drop (with a reason) or retry.

package segmentation

import (
	"context"
	"time"

	"github.com/ahmethakanbesel/smart-campaign-composer/internal/domain/segmentation"

	"github.com/google/uuid"

	"github.com/ahmethakanbesel/smart-campaign-composer/internal/platform/tenant"
)

// Writer stores accepted data. token deduplicates a retried request.
type Writer interface {
	WriteEvents(ctx context.Context, t tenant.ID, events []segmentation.Event, token string) error
	WriteConsent(ctx context.Context, t tenant.ID, changes []segmentation.ConsentChange, token string) error
	UpsertCustomers(ctx context.Context, t tenant.ID, customers []segmentation.Customer, now time.Time) error
}

// IngestLimits bound what intake accepts.
type IngestLimits struct {
	MaxProperties int
	FutureClamp   time.Duration
	MaxEventAge   time.Duration
}

// IngestService checks and stores intake data.
type IngestService struct {
	writer Writer
	limits IngestLimits
	now    func() time.Time
}

// NewIngestService returns an intake service.
func NewIngestService(w Writer, limits IngestLimits, now func() time.Time) *IngestService {
	return &IngestService{writer: w, limits: limits, now: now}
}

// Events checks each event and stores the accepted ones. When storage fails, accepted events get
// "retry" so the caller resends them with the same idempotency key.
func (s *IngestService) Events(ctx context.Context, t tenant.ID, events []segmentation.Event, idempotencyKey string) (segmentation.Summary, error) {
	now := s.now().UTC()
	var sum segmentation.Summary
	accepted := make([]segmentation.Event, 0, len(events))
	seen := make(map[uuid.UUID]bool, len(events))
	for _, e := range events {
		r := segmentation.Result{ID: e.ID.String(), Result: segmentation.OK}
		switch {
		case seen[e.ID]:
			r.Result, r.Reason = segmentation.Drop, segmentation.ReasonDuplicateInBatch
		case now.Sub(e.OccurredAt) > s.limits.MaxEventAge:
			r.Result, r.Reason = segmentation.Drop, segmentation.ReasonTooOld
		case len(e.Properties) > s.limits.MaxProperties:
			r.Result, r.Reason = segmentation.Drop, segmentation.ReasonTooManyProperties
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
func (s *IngestService) Consent(ctx context.Context, t tenant.ID, changes []segmentation.ConsentChange, idempotencyKey string) (segmentation.Summary, error) {
	now := s.now().UTC()
	var sum segmentation.Summary
	accepted := make([]segmentation.ConsentChange, 0, len(changes))
	seen := make(map[uuid.UUID]bool, len(changes))
	for _, c := range changes {
		r := segmentation.Result{ID: c.ID.String(), Result: segmentation.OK}
		if seen[c.ID] {
			r.Result, r.Reason = segmentation.Drop, segmentation.ReasonDuplicateInBatch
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
func (s *IngestService) Customers(ctx context.Context, t tenant.ID, customers []segmentation.Customer) error {
	return s.writer.UpsertCustomers(ctx, t, customers, s.now().UTC())
}

func markRetry(sum *segmentation.Summary) {
	for i := range sum.Results {
		if sum.Results[i].Result == segmentation.OK {
			sum.Results[i].Result, sum.Results[i].Reason = segmentation.Retry, segmentation.ReasonStorageUnavailable
		}
	}
	tally(sum)
}

func tally(sum *segmentation.Summary) {
	sum.Stored, sum.Dropped, sum.Retry = 0, 0, 0
	for _, r := range sum.Results {
		switch r.Result {
		case segmentation.OK:
			sum.Stored++
		case segmentation.Drop:
			sum.Dropped++
		case segmentation.Retry:
			sum.Retry++
		}
	}
}
