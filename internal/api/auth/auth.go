// Package auth signs users in with a password and keeps server-side sessions. The browser holds a
// random token in the scc_session cookie; only its SHA-256 is stored.
package auth

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/base64"
	"encoding/hex"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/google/uuid"
	"golang.org/x/crypto/argon2"

	"github.com/ahmethakanbesel/smart-campaign-composer/internal/api/access"
)

// User is a person who can sign in.
type User struct {
	ID     uuid.UUID
	Email  string
	Name   string
	Locale string
}

// Errors.
var (
	ErrBadCredentials = errors.New("wrong email or password")
	ErrNoSession      = errors.New("no valid session")
	ErrNoMembership   = errors.New("no membership in this tenant")
)

// Store keeps users and sessions. It works on global tables.
type Store interface {
	UserByEmail(ctx context.Context, email string) (User, string, error) // user, password hash
	CreateSession(ctx context.Context, tokenHash string, userID uuid.UUID, expires time.Time) error
	SessionUser(ctx context.Context, tokenHash string, now time.Time) (User, error)
	TouchSession(ctx context.Context, tokenHash string, expires, now time.Time) error
	DeleteSession(ctx context.Context, tokenHash string) error
	Memberships(ctx context.Context, userID uuid.UUID) ([]access.Membership, error)
	SetLocale(ctx context.Context, userID uuid.UUID, locale string) error
}

// Service signs users in and out.
type Service struct {
	store Store
	ttl   time.Duration
	now   func() time.Time
}

// NewService returns the auth service.
func NewService(store Store, ttl time.Duration, now func() time.Time) *Service {
	return &Service{store: store, ttl: ttl, now: now}
}

// Login checks the password and starts a session. It returns the session token.
func (s *Service) Login(ctx context.Context, email, password string) (User, string, error) {
	u, hash, err := s.store.UserByEmail(ctx, strings.TrimSpace(email))
	if errors.Is(err, ErrBadCredentials) {
		_ = CheckPassword(dummyHash, password) // same work as a real check, so timing doesn't reveal users
		return User{}, "", ErrBadCredentials
	}
	if err != nil {
		return User{}, "", err
	}
	if !CheckPassword(hash, password) {
		return User{}, "", ErrBadCredentials
	}
	token := newToken()
	if err := s.store.CreateSession(ctx, HashToken(token), u.ID, s.now().Add(s.ttl)); err != nil {
		return User{}, "", err
	}
	return u, token, nil
}

// Authenticate returns the user of a session token and extends the session.
func (s *Service) Authenticate(ctx context.Context, token string) (User, error) {
	if token == "" {
		return User{}, ErrNoSession
	}
	now := s.now()
	u, err := s.store.SessionUser(ctx, HashToken(token), now)
	if err != nil {
		return User{}, err
	}
	if err := s.store.TouchSession(ctx, HashToken(token), now.Add(s.ttl), now); err != nil {
		return User{}, err
	}
	return u, nil
}

// Logout ends a session.
func (s *Service) Logout(ctx context.Context, token string) error {
	return s.store.DeleteSession(ctx, HashToken(token))
}

// Memberships lists the user's tenants.
func (s *Service) Memberships(ctx context.Context, userID uuid.UUID) ([]access.Membership, error) {
	return s.store.Memberships(ctx, userID)
}

// Membership returns the user's membership in the tenant with slug, or ErrNoMembership.
func (s *Service) Membership(ctx context.Context, userID uuid.UUID, slug string) (access.Membership, error) {
	ms, err := s.store.Memberships(ctx, userID)
	if err != nil {
		return access.Membership{}, err
	}
	for _, m := range ms {
		if m.TenantSlug == slug {
			return m, nil
		}
	}
	return access.Membership{}, ErrNoMembership
}

// SetLocale changes the user's UI language.
func (s *Service) SetLocale(ctx context.Context, userID uuid.UUID, locale string) error {
	return s.store.SetLocale(ctx, userID, locale)
}

// TTL is how long a session lasts without use.
func (s *Service) TTL() time.Duration { return s.ttl }

func newToken() string {
	b := make([]byte, 32)
	_, _ = rand.Read(b) // crypto/rand never fails
	return base64.RawURLEncoding.EncodeToString(b)
}

// HashToken is what the store keeps.
func HashToken(token string) string {
	sum := sha256.Sum256([]byte(token))
	return hex.EncodeToString(sum[:])
}

// Argon2id parameters (OWASP's minimum recommendation).
const (
	argonTime    = 2
	argonMemory  = 19 * 1024
	argonThreads = 1
	argonKeyLen  = 32
)

var dummyHash = HashPassword("not-a-real-password")

// HashPassword returns an encoded Argon2id hash.
func HashPassword(password string) string {
	salt := make([]byte, 16)
	_, _ = rand.Read(salt)
	key := argon2.IDKey([]byte(password), salt, argonTime, argonMemory, argonThreads, argonKeyLen)
	return fmt.Sprintf("$argon2id$v=19$m=%d,t=%d,p=%d$%s$%s", argonMemory, argonTime, argonThreads,
		base64.RawStdEncoding.EncodeToString(salt), base64.RawStdEncoding.EncodeToString(key))
}

// CheckPassword reports whether password matches an encoded hash.
func CheckPassword(encoded, password string) bool {
	parts := strings.Split(encoded, "$")
	if len(parts) != 6 || parts[1] != "argon2id" {
		return false
	}
	var m, t uint32
	var p uint8
	if _, err := fmt.Sscanf(parts[3], "m=%d,t=%d,p=%d", &m, &t, &p); err != nil {
		return false
	}
	salt, err1 := base64.RawStdEncoding.DecodeString(parts[4])
	want, err2 := base64.RawStdEncoding.DecodeString(parts[5])
	if err1 != nil || err2 != nil {
		return false
	}
	got := argon2.IDKey([]byte(password), salt, t, m, p, uint32(len(want))) //nolint:gosec // key length is 32
	return subtle.ConstantTimeCompare(got, want) == 1
}
