package unsubscribe_test

import (
	"errors"
	"testing"

	"github.com/google/uuid"

	"github.com/ahmethakanbesel/smart-campaign-composer/internal/domain/unsubscribe"
)

var key = []byte("test-key")

func TestRoundTrip(t *testing.T) {
	want := unsubscribe.Token{Tenant: uuid.New(), Customer: 1004566, Channel: "email", Campaign: uuid.New()}
	got, err := unsubscribe.Parse(key, unsubscribe.Sign(key, want))
	if err != nil || got != want {
		t.Fatalf("Parse(Sign(t)) = %+v, %v; want %+v", got, err, want)
	}
}

func TestRejects(t *testing.T) {
	valid := unsubscribe.Sign(key, unsubscribe.Token{Tenant: uuid.New(), Customer: 7, Channel: "sms", Campaign: uuid.New()})
	flipped := []byte(valid)
	flipped[10] ^= 1 // another customer or tenant
	tests := []struct {
		name, token string
		key         []byte
	}{
		{"other key", valid, []byte("other")},
		{"changed payload", string(flipped), key},
		{"truncated", valid[:len(valid)-3], key},
		{"not base64", "%%%", key},
		{"empty", "", key},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if _, err := unsubscribe.Parse(tt.key, tt.token); !errors.Is(err, unsubscribe.ErrInvalid) {
				t.Errorf("Parse() error = %v, want ErrInvalid", err)
			}
		})
	}
}
