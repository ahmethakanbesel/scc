package sender

import "github.com/google/uuid"

// FreezeJob freezes a dispatch at its start time.
type FreezeJob struct {
	Tenant   uuid.UUID `json:"tenant"`
	Dispatch uuid.UUID `json:"dispatch"`
}

// Kind names the job.
func (FreezeJob) Kind() string { return "freeze" }

// PageJob reads the next page of one channel's members, or with a channel fallback of every channel's
// (Channel is then the first channel).
type PageJob struct {
	Tenant   uuid.UUID `json:"tenant"`
	Dispatch uuid.UUID `json:"dispatch"`
	Channel  string    `json:"channel"`
}

// Kind names the job.
func (PageJob) Kind() string { return "fanout_page" }

// Snapshot status from segmentation.
const (
	SnapshotRunning = "running"
	SnapshotReady   = "ready"
	SnapshotFailed  = "failed"
)

// Member is one recipient from the frozen segment.
type Member struct {
	CustomerID uint64
	Contact    string
	Language   string
	Timezone   string
	Consent    bool
	Variables  map[string]string
}

// Page is a page of members.
type Page struct {
	Members []Member
	Next    uint64
	Done    bool
}

// NewMessage is a message row to create.
type NewMessage struct {
	ID         uuid.UUID
	CustomerID uint64
	Channel    string
	Language   string
	Variant    string
	Contact    string
	Timezone   string
	Rendered   Rendered
	Status     string
	SkipReason string
}
