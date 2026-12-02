package segmentation_test

import (
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/ahmethakanbesel/smart-campaign-composer/internal/domain/segmentation"
)

// A repeated request carries the as_of with nanoseconds; the stored one has milliseconds.
func TestMatchesIgnoresPrecisionBelowMilliseconds(t *testing.T) {
	asOf := time.Date(2026, 11, 30, 18, 57, 1, 123456789, time.UTC)
	stored := segmentation.FromState(segmentation.Start(uuid.New(), "{}", "h", asOf, asOf).State())
	st := stored.State()
	st.AsOf = asOf.Truncate(time.Millisecond) // as read back from ClickHouse
	if !segmentation.FromState(st).Matches("h", asOf) {
		t.Error("the same request was treated as a different snapshot")
	}
	if segmentation.FromState(st).Matches("h", asOf.Add(time.Second)) {
		t.Error("a different time matched")
	}
}
