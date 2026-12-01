package internaltoken_test

import (
	"errors"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/ahmethakanbesel/smart-campaign-composer/internal/platform/internaltoken"
	"github.com/ahmethakanbesel/smart-campaign-composer/internal/platform/tenant"
)

func TestRoundTrip(t *testing.T) {
	now := time.Unix(1_800_000_000, 0)
	s := internaltoken.New("secret", time.Minute, func() time.Time { return now })
	want := tenant.Trusted(uuid.MustParse("0190f4a8-0000-7000-8000-000000000001"))
	got, issuer, err := s.Verify(s.Sign(want, "api"))
	if err != nil || got != want || issuer != "api" {
		t.Fatalf("Verify() = %v, %q, %v", got, issuer, err)
	}
}

func TestRejects(t *testing.T) {
	now := time.Unix(1_800_000_000, 0)
	clock := func() time.Time { return now }
	signer := internaltoken.New("secret", time.Minute, clock)
	valid := signer.Sign(tenant.Trusted(uuid.New()), "api")
	tests := []struct {
		name   string
		token  string
		signer *internaltoken.Signer
	}{
		{name: "other key", token: valid, signer: internaltoken.New("other", time.Minute, clock)},
		{name: "expired", token: valid, signer: internaltoken.New("secret", time.Minute, func() time.Time { return now.Add(2 * time.Minute) })},
		{name: "tampered", token: valid[:len(valid)-2] + "xx", signer: signer},
		{name: "not a token", token: "dev-internal-token", signer: signer},
		{name: "empty", token: "", signer: signer},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if _, _, err := tt.signer.Verify(tt.token); !errors.Is(err, internaltoken.ErrInvalid) {
				t.Errorf("Verify() error = %v, want ErrInvalid", err)
			}
		})
	}
}

func TestServiceTokensAreSeparate(t *testing.T) {
	now := time.Unix(1_800_000_000, 0)
	s := internaltoken.New("secret", time.Minute, func() time.Time { return now })
	if issuer, err := s.VerifyService(s.SignService("segmentation")); err != nil || issuer != "segmentation" {
		t.Errorf("VerifyService() = %q, %v", issuer, err)
	}
	if _, _, err := s.Verify(s.SignService("segmentation")); !errors.Is(err, internaltoken.ErrInvalid) {
		t.Error("a service token was accepted as a tenant token")
	}
	if _, err := s.VerifyService(s.Sign(tenant.Trusted(uuid.New()), "api")); !errors.Is(err, internaltoken.ErrInvalid) {
		t.Error("a tenant token was accepted as a service token")
	}
}
