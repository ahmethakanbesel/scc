package provider_test

import (
	"testing"
	"time"

	"github.com/ahmethakanbesel/smart-campaign-composer/internal/client/provider"
	"github.com/ahmethakanbesel/smart-campaign-composer/internal/domain/sender"
)

func TestClassify(t *testing.T) {
	tests := []struct {
		status int
		code   string
		want   sender.Class
	}{
		{202, "", sender.Success},
		{429, "", sender.Retryable},
		{503, "", sender.Retryable},
		{408, "", sender.Retryable},
		{401, "", sender.Systemic},
		{403, "", sender.Systemic},
		{400, "invalid_recipient", sender.Permanent},
		{422, "", sender.Permanent},
	}
	for _, tt := range tests {
		if got := provider.Classify(tt.status, tt.code); got != tt.want {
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
		if got := provider.RetryAfter(tt.header, now); got != tt.want {
			t.Errorf("RetryAfter(%q) = %v, want %v", tt.header, got, tt.want)
		}
	}
}
