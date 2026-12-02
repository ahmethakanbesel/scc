// Package ingestkeys manages the secret keys tenants use to send events and consent changes
// (DECISIONS.md, 34). Keys are shown once and stored as a hash.
package ingestkeys

import (
	"context"
	"errors"
	"time"

	"github.com/google/uuid"

	"github.com/ahmethakanbesel/smart-campaign-composer/internal/api/access"
	"github.com/ahmethakanbesel/smart-campaign-composer/internal/domain/ingestkey"
	"github.com/ahmethakanbesel/smart-campaign-composer/internal/platform/tenant"
)

// Key is a stored key, without its secret.
type Key struct {
	ID         string
	Name       string
	CreatedAt  time.Time
	LastUsedAt *time.Time
	RevokedAt  *time.Time
}

// Stored is a key as needed to check it.
type Stored struct {
	Tenant     uuid.UUID
	Hash       string
	Revoked    bool
	LastUsedAt *time.Time
}

// Errors.
var (
	ErrNotAllowed = errors.New("only admins manage ingest keys")
	ErrInvalidKey = errors.New("invalid ingest key")
	ErrNotFound   = errors.New("ingest key not found")
)

// Store keeps keys. Lookup and Touch work across tenants: a key identifies its tenant.
type Store interface {
	List(ctx context.Context, t tenant.ID) ([]Key, error)
	Create(ctx context.Context, t tenant.ID, id, name, hash string) (Key, error)
	Revoke(ctx context.Context, t tenant.ID, id string) error
	Lookup(ctx context.Context, id string) (Stored, error)
	Touch(ctx context.Context, id string, at time.Time) error
}

// Service manages and checks keys.
type Service struct {
	store Store
	now   func() time.Time
}

// NewService returns the service.
func NewService(store Store, now func() time.Time) *Service { return &Service{store: store, now: now} }

// List returns the tenant's keys.
func (s *Service) List(ctx context.Context, t tenant.ID, m access.Membership) ([]Key, error) {
	if !m.Can(access.ManageSettings) {
		return nil, ErrNotAllowed
	}
	return s.store.List(ctx, t)
}

// Create makes a key and returns it with the full secret, which is not stored.
func (s *Service) Create(ctx context.Context, t tenant.ID, m access.Membership, name string) (Key, string, error) {
	if !m.Can(access.ManageSettings) {
		return Key{}, "", ErrNotAllowed
	}
	id, full, hash := ingestkey.New()
	k, err := s.store.Create(ctx, t, id, name, hash)
	return k, full, err
}

// Revoke stops a key from working.
func (s *Service) Revoke(ctx context.Context, t tenant.ID, m access.Membership, id string) error {
	if !m.Can(access.ManageSettings) {
		return ErrNotAllowed
	}
	return s.store.Revoke(ctx, t, id)
}

// Verify checks a full key and returns its tenant.
func (s *Service) Verify(ctx context.Context, key string) (uuid.UUID, string, error) {
	id, secret, err := ingestkey.Parse(key)
	if err != nil {
		return uuid.Nil, "", ErrInvalidKey
	}
	st, err := s.store.Lookup(ctx, id)
	if errors.Is(err, ErrNotFound) || (err == nil && (st.Revoked || !ingestkey.Matches(secret, st.Hash))) {
		return uuid.Nil, "", ErrInvalidKey
	}
	if err != nil {
		return uuid.Nil, "", err
	}
	now := s.now()
	if st.LastUsedAt == nil || now.Sub(*st.LastUsedAt) > time.Minute {
		if err := s.store.Touch(ctx, id, now); err != nil {
			return uuid.Nil, "", err
		}
	}
	return st.Tenant, id, nil
}
