// Package auth signs users in with a password and keeps server-side sessions. The browser holds a
// random token in the scc_session cookie; only its SHA-256 is stored.
package auth

import (
	"context"
	"crypto/rand"
	"encoding/base64"
	"errors"
	"strings"
	"time"

	"github.com/google/uuid"

	"github.com/ahmethakanbesel/smart-campaign-composer/internal/domain/auth"
)

// SessionStore keeps users and sessions. It works on global tables.
type SessionStore interface {
	UserByEmail(ctx context.Context, email string) (auth.User, string, error) // user, password hash
	CreateSession(ctx context.Context, tokenHash string, userID uuid.UUID, expires time.Time) error
	SessionUser(ctx context.Context, tokenHash string, now time.Time) (auth.User, error)
	TouchSession(ctx context.Context, tokenHash string, expires, now time.Time) error
	DeleteSession(ctx context.Context, tokenHash string) error
	Memberships(ctx context.Context, userID uuid.UUID) ([]auth.Membership, error)
	SetLocale(ctx context.Context, userID uuid.UUID, locale string) error
}

// Sessions signs users in and out.
type Sessions struct {
	store SessionStore
	ttl   time.Duration
	now   func() time.Time
}

// NewSessions returns the auth service.
func NewSessions(store SessionStore, ttl time.Duration, now func() time.Time) *Sessions {
	return &Sessions{store: store, ttl: ttl, now: now}
}

// Login checks the password and starts a session. It returns the session token.
func (s *Sessions) Login(ctx context.Context, email, password string) (auth.User, string, error) {
	u, hash, err := s.store.UserByEmail(ctx, strings.TrimSpace(email))
	if errors.Is(err, auth.ErrBadCredentials) {
		_ = auth.CheckPassword(dummyHash, password) // same work as a real check, so timing doesn't reveal users
		return auth.User{}, "", auth.ErrBadCredentials
	}
	if err != nil {
		return auth.User{}, "", err
	}
	if !auth.CheckPassword(hash, password) {
		return auth.User{}, "", auth.ErrBadCredentials
	}
	token := newToken()
	if err := s.store.CreateSession(ctx, auth.HashToken(token), u.ID, s.now().Add(s.ttl)); err != nil {
		return auth.User{}, "", err
	}
	return u, token, nil
}

// Authenticate returns the user of a session token and extends the session.
func (s *Sessions) Authenticate(ctx context.Context, token string) (auth.User, error) {
	if token == "" {
		return auth.User{}, auth.ErrNoSession
	}
	now := s.now()
	u, err := s.store.SessionUser(ctx, auth.HashToken(token), now)
	if err != nil {
		return auth.User{}, err
	}
	if err := s.store.TouchSession(ctx, auth.HashToken(token), now.Add(s.ttl), now); err != nil {
		return auth.User{}, err
	}
	return u, nil
}

// Logout ends a session.
func (s *Sessions) Logout(ctx context.Context, token string) error {
	return s.store.DeleteSession(ctx, auth.HashToken(token))
}

// Memberships lists the user's tenants.
func (s *Sessions) Memberships(ctx context.Context, userID uuid.UUID) ([]auth.Membership, error) {
	return s.store.Memberships(ctx, userID)
}

// Membership returns the user's membership in the tenant with slug, or ErrNoMembership.
func (s *Sessions) Membership(ctx context.Context, userID uuid.UUID, slug string) (auth.Membership, error) {
	ms, err := s.store.Memberships(ctx, userID)
	if err != nil {
		return auth.Membership{}, err
	}
	for _, m := range ms {
		if m.TenantSlug == slug {
			return m, nil
		}
	}
	return auth.Membership{}, auth.ErrNoMembership
}

// SetLocale changes the user's UI language.
func (s *Sessions) SetLocale(ctx context.Context, userID uuid.UUID, locale string) error {
	return s.store.SetLocale(ctx, userID, locale)
}

// TTL is how long a session lasts without use.
func (s *Sessions) TTL() time.Duration { return s.ttl }

func newToken() string {
	b := make([]byte, 32)
	_, _ = rand.Read(b) // crypto/rand never fails
	return base64.RawURLEncoding.EncodeToString(b)
}

var dummyHash = auth.HashPassword("not-a-real-password")
