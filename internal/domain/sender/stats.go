package sender

import (
	"time"

	"github.com/google/uuid"
)

// Count is the number of messages in one group.
type Count struct {
	Channel, Variant, Language, Status, SkipReason string
	Count                                          int64
}

// Engagement is delivery and engagement per channel and variant.
type Engagement struct {
	Channel, Variant           string
	Delivered, Opened, Clicked int64
}

// Point is how many messages were sent in one second.
type Point struct {
	At      time.Time
	Channel string
	Sent    int64
}

// Stats are a dispatch's live numbers.
type Stats struct {
	Counts     []Count
	Engagement []Engagement
	Throughput []Point
	Waiting    map[string]int64
}

// MessageRow is a message for listing.
type MessageRow struct {
	ID                            uuid.UUID
	CustomerID                    uint64
	Channel, Language, Variant    string
	Status, SkipReason, LastError string
	Attempts                      int
	UpdatedAt                     time.Time
}

// Callback is one delivery event.
type Callback struct {
	EventID   string
	MessageID uuid.UUID
	Status    string // delivered, undelivered, opened, clicked
	At        time.Time
}
