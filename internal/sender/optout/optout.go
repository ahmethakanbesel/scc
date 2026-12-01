// Package optout passes opt-outs on to segmentation. The suppression row stops sending at once; this
// job, queued in the same transaction, records the consent change so future segments leave the
// customer out (DECISIONS.md, 3).
package optout

import (
	"context"
	"time"

	"github.com/google/uuid"

	"github.com/ahmethakanbesel/smart-campaign-composer/internal/platform/tenant"
)

// Job withdraws a customer's consent for a channel in segmentation.
type Job struct {
	Tenant   uuid.UUID `json:"tenant"`
	Customer uint64    `json:"customer"`
	Channel  string    `json:"channel"`
	Source   string    `json:"source"` // link, sms_keyword, simulator
	At       time.Time `json:"at"`
}

// Kind names the job.
func (Job) Kind() string { return "consent_withdrawal" }

// Queue is where the job runs.
const Queue = "callbacks"

// Consent records consent changes in segmentation.
type Consent interface {
	Withdraw(ctx context.Context, t tenant.ID, customer uint64, channel, source string, at time.Time) error
}
