package delivery_test

import (
	"testing"
	"time"

	"github.com/ahmethakanbesel/smart-campaign-composer/internal/sender/delivery"
)

func TestQuietWait(t *testing.T) {
	ist := time.FixedZone("TRT", 3*3600)
	tests := []struct {
		name       string
		start, end string
		now        time.Time
		want       time.Duration
	}{
		{name: "outside", start: "22:00", end: "09:00", now: time.Date(2026, 12, 1, 14, 0, 0, 0, ist), want: 0},
		{name: "late evening waits until morning", start: "22:00", end: "09:00", now: time.Date(2026, 12, 1, 23, 30, 0, 0, ist), want: 9*time.Hour + 30*time.Minute},
		{name: "early morning", start: "22:00", end: "09:00", now: time.Date(2026, 12, 1, 8, 59, 0, 0, ist), want: time.Minute},
		{name: "end is not inside", start: "22:00", end: "09:00", now: time.Date(2026, 12, 1, 9, 0, 0, 0, ist), want: 0},
		{name: "same-day window", start: "12:00", end: "13:00", now: time.Date(2026, 12, 1, 12, 15, 0, 0, ist), want: 45 * time.Minute},
		{name: "no quiet hours", start: "", end: "", now: time.Date(2026, 12, 1, 23, 0, 0, 0, ist), want: 0},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := delivery.QuietWait(tt.start, tt.end, "Europe/Istanbul", tt.now); got != tt.want {
				t.Errorf("QuietWait() = %v, want %v", got, tt.want)
			}
		})
	}
}

func TestQuietHoursUseTheRecipientsZone(t *testing.T) {
	now := time.Date(2026, 12, 1, 20, 30, 0, 0, time.UTC) // 23:30 in İstanbul, 20:30 in London
	if delivery.QuietWait("22:00", "09:00", "Europe/Istanbul", now) == 0 {
		t.Error("İstanbul recipient should wait")
	}
	if delivery.QuietWait("22:00", "09:00", "Europe/London", now) != 0 {
		t.Error("London recipient should not wait")
	}
}

func TestBackoffIsCappedAndSpread(t *testing.T) {
	top := func(n int64) int64 { return n - 1 } // the largest value the spread can pick
	tests := []struct {
		attempt int
		want    time.Duration
	}{{1, 2 * time.Second}, {2, 4 * time.Second}, {3, 8 * time.Second}, {12, time.Minute}}
	for _, tt := range tests {
		if got := delivery.Backoff(tt.attempt, 2*time.Second, time.Minute, top); got != tt.want {
			t.Errorf("Backoff(%d) = %v, want %v", tt.attempt, got, tt.want)
		}
	}
	if got := delivery.Backoff(5, 2*time.Second, time.Minute, func(int64) int64 { return 0 }); got <= 0 {
		t.Errorf("Backoff with zero spread = %v, want > 0", got)
	}
}
