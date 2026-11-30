// Package internaltoken signs and verifies the tokens our services send to each other. A token
// carries the tenant and the calling service and expires quickly; it is an HMAC-SHA256 over its
// claims with INTERNAL_AUTH_TOKEN as the key (DECISIONS.md, 32).
package internaltoken

import (
	"crypto/hmac"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"errors"
	"strings"
	"time"

	"github.com/google/uuid"

	"github.com/ahmethakanbesel/smart-campaign-composer/internal/platform/tenant"
)

// ErrInvalid is returned for a token that is malformed, badly signed or expired.
var ErrInvalid = errors.New("invalid internal token")

const prefix = "scc1."

type claims struct {
	Tenant  uuid.UUID `json:"t"`
	Issuer  string    `json:"iss"`
	Expires int64     `json:"exp"`
}

// Signer signs and verifies tokens.
type Signer struct {
	key []byte
	ttl time.Duration
	now func() time.Time
}

// New returns a signer using secret. Tokens live for ttl.
func New(secret string, ttl time.Duration, now func() time.Time) *Signer {
	return &Signer{key: []byte(secret), ttl: ttl, now: now}
}

// Sign returns a token for calls made on behalf of t by issuer.
func (s *Signer) Sign(t tenant.ID, issuer string) string {
	body, _ := json.Marshal(claims{Tenant: t.UUID(), Issuer: issuer, Expires: s.now().Add(s.ttl).Unix()}) // plain struct
	payload := base64.RawURLEncoding.EncodeToString(body)
	return prefix + payload + "." + s.mac(payload)
}

// Verify checks a token and returns its tenant and issuer.
func (s *Signer) Verify(token string) (tenant.ID, string, error) {
	rest, ok := strings.CutPrefix(token, prefix)
	if !ok {
		return tenant.ID{}, "", ErrInvalid
	}
	payload, sig, ok := strings.Cut(rest, ".")
	if !ok || !hmac.Equal([]byte(sig), []byte(s.mac(payload))) {
		return tenant.ID{}, "", ErrInvalid
	}
	body, err := base64.RawURLEncoding.DecodeString(payload)
	if err != nil {
		return tenant.ID{}, "", ErrInvalid
	}
	var c claims
	if err := json.Unmarshal(body, &c); err != nil || c.Tenant == uuid.Nil || s.now().Unix() > c.Expires {
		return tenant.ID{}, "", ErrInvalid
	}
	return tenant.Trusted(c.Tenant), c.Issuer, nil
}

func (s *Signer) mac(payload string) string {
	m := hmac.New(sha256.New, s.key)
	m.Write([]byte(payload))
	return base64.RawURLEncoding.EncodeToString(m.Sum(nil))
}
