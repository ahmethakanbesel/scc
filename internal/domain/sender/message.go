package sender

import (
	"time"

	"github.com/google/uuid"
)

// DeliveryJob delivers one message; it runs in the delivery queue of its channel.
type DeliveryJob struct {
	Tenant  uuid.UUID `json:"tenant"`
	Message uuid.UUID `json:"message"`
	Channel string    `json:"channel"`
}

// Kind names the job.
func (DeliveryJob) Kind() string { return "deliver" }

// DeliveryQueue is the delivery queue of a channel.
func DeliveryQueue(channel string) string { return "delivery_" + channel }

// Class is an error class (DECISIONS.md, 15).
type Class string

// Classes.
const (
	Success   Class = "success"
	Retryable Class = "retryable" // 408, 429, 5xx, timeouts, connection errors
	Permanent Class = "permanent" // wrong for this recipient: invalid number, rejected mailbox
	Systemic  Class = "systemic"  // wrong for every recipient: bad credentials
)

// Result of one provider call.
type Result struct {
	Class             Class
	HTTPStatus        int
	RetryAfter        time.Duration // from a 429
	ProviderMessageID string
	Error             string
	Duration          time.Duration
}

// Request is what the provider receives.
type Request struct {
	Channel        string
	To             string
	Subject        string
	Preview        string
	Text           string
	HTML           string
	Unsubscribe    string
	Ref            string
	IdempotencyKey string
	Variant        string
}

// Message statuses.
const (
	MessageQueued      = "queued"
	MessageSending     = "sending"
	MessageSent        = "sent"
	MessageRetrying    = "retrying"
	MessageFailed      = "failed"
	MessageDead        = "dead"
	MessageSkipped     = "skipped"
	MessageCancelled   = "cancelled"
	MessageDelivered   = "delivered"
	MessageUndelivered = "undelivered"
)

// Final reports whether a status can't change through sending any more.
func Final(status string) bool {
	switch status {
	case MessageSent, MessageFailed, MessageDead, MessageSkipped, MessageCancelled, MessageDelivered, MessageUndelivered:
		return true
	}
	return false
}

// Message is a message as delivery needs it.
type Message struct {
	ID         uuid.UUID
	DispatchID uuid.UUID
	CustomerID uint64
	Channel    string
	Language   string
	Variant    string
	Contact    string
	Timezone   string
	Rendered   Rendered
	Status     string
	Attempts   int
	Generation int
	QueuedAt   time.Time // when it was created or last retried by hand
}

// Change is an update to a message.
type Change struct {
	Status            string
	SkipReason        string
	WaitReason        string
	CountAttempt      bool
	ProviderMessageID string
	LastError         string
	SentAt            *time.Time
	HandBack          bool // clear admitted_at so the feeder admits it again
}

// Attempt is one provider call.
type Attempt struct {
	MessageID  uuid.UUID
	Attempt    int
	Generation int
	Class      Class
	HTTPStatus int
	Error      string
	Duration   time.Duration
}

// IdempotencyKey is what the provider deduplicates on. Unknown outcomes keep the key; a manual retry
// of a clearly rejected message gets a new generation and so a new key (docs/architecture.md, 5).
func IdempotencyKey(id uuid.UUID, generation int) string {
	return id.String() + ":" + itoa(generation)
}

func itoa(n int) string {
	if n == 0 {
		return "0"
	}
	var b [20]byte
	i := len(b)
	for n > 0 {
		i--
		b[i] = byte('0' + n%10)
		n /= 10
	}
	return string(b[i:])
}
