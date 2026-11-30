package providerclient_test

import (
	"testing"
	"time"

	"github.com/ahmethakanbesel/smart-campaign-composer/internal/sender/delivery"
	"github.com/ahmethakanbesel/smart-campaign-composer/internal/sender/providerclient"
)

func TestClassify(t *testing.T) {
	tests := []struct {
		status int
		code   string
		want   delivery.Class
	}{
		{202, "", delivery.Success},
		{429, "", delivery.Retryable},
		{503, "", delivery.Retryable},
		{408, "", delivery.Retryable},
		{401, "", delivery.Systemic},
		{403, "", delivery.Systemic},
		{400, "invalid_recipient", delivery.Permanent},
		{422, "", delivery.Permanent},
	}
	for _, tt := range tests {
		if got := providerclient.Classify(tt.status, tt.code); got != tt.want {
			t.Errorf("Classify(%d, %q) = %s, want %s", tt.status, tt.code, got, tt.want)
		}
	}
}

func TestRetryAfter(t *testing.T) {
	now := time.Date(2026, 12, 1, 10, 0, 0, 0, time.UTC)
	tests := []struct {
		header string
		want   time.Duration
	}{
		{"2", 2 * time.Second},
		{"0.5", 500 * time.Millisecond},
		{"Tue, 01 Dec 2026 10:00:30 GMT", 30 * time.Second},
		{"", 0},
		{"soon", 0},
	}
	for _, tt := range tests {
		if got := providerclient.RetryAfter(tt.header, now); got != tt.want {
			t.Errorf("RetryAfter(%q) = %v, want %v", tt.header, got, tt.want)
		}
	}
}
