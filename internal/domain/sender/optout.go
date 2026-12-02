package sender

import (
	"time"

	"github.com/google/uuid"
)

// OptoutJob withdraws a customer's consent for a channel in segmentation.
type OptoutJob struct {
	Tenant   uuid.UUID `json:"tenant"`
	Customer uint64    `json:"customer"`
	Channel  string    `json:"channel"`
	Source   string    `json:"source"` // link, sms_keyword, simulator
	At       time.Time `json:"at"`
}

// Kind names the job.
func (OptoutJob) Kind() string { return "consent_withdrawal" }

// OptoutQueue is where the job runs.
const OptoutQueue = "callbacks"
