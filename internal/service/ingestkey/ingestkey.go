// Package ingestkey manages the secret keys tenants use to send events and consent changes
// (DECISIONS.md, 34). Keys are shown once and stored as a hash.
package ingestkey

import (
	"context"
	"errors"
	"time"

	"github.com/google/uuid"

	"github.com/ahmethakanbesel/smart-campaign-composer/internal/domain/auth"
	"github.com/ahmethakanbesel/smart-campaign-composer/internal/domain/ingestkey"
	"github.com/ahmethakanbesel/smart-campaign-composer/internal/platform/tenant"
)

// KeyStore keeps keys. Lookup and Touch work across tenants: a key identifies its tenant.
type KeyStore interface {
	List(ctx context.Context, t tenant.ID) ([]ingestkey.Key, error)
	Create(ctx context.Context, t tenant.ID, id, name, hash string) (ingestkey.Key, error)
	Revoke(ctx context.Context, t tenant.ID, id string) error
	Lookup(ctx context.Context, id string) (ingestkey.Stored, error)
	Touch(ctx context.Context, id string, at time.Time) error
}

// KeyService manages and checks keys.
type KeyService struct {
	store KeyStore
	now   func() time.Time
}

// NewKeyService returns the service.
func NewKeyService(store KeyStore, now func() time.Time) *KeyService {
	return &KeyService{store: store, now: now}
}

// List returns the tenant's keys.
func (s *KeyService) List(ctx context.Context, t tenant.ID, m auth.Membership) ([]ingestkey.Key, error) {
	if !m.Can(auth.ManageSettings) {
		return nil, ingestkey.ErrNotAllowed
	}
	return s.store.List(ctx, t)
}

// Create makes a key and returns it with the full secret, which is not stored.
func (s *KeyService) Create(ctx context.Context, t tenant.ID, m auth.Membership, name string) (ingestkey.Key, string, error) {
	if !m.Can(auth.ManageSettings) {
		return ingestkey.Key{}, "", ingestkey.ErrNotAllowed
	}
	id, full, hash := ingestkey.New()
	k, err := s.store.Create(ctx, t, id, name, hash)
	return k, full, err
}

// Revoke stops a key from working.
func (s *KeyService) Revoke(ctx context.Context, t tenant.ID, m auth.Membership, id string) error {
	if !m.Can(auth.ManageSettings) {
		return ingestkey.ErrNotAllowed
	}
	return s.store.Revoke(ctx, t, id)
}

// Verify checks a full key and returns its tenant.
func (s *KeyService) Verify(ctx context.Context, key string) (uuid.UUID, string, error) {
	id, secret, err := ingestkey.Parse(key)
	if err != nil {
		return uuid.Nil, "", ingestkey.ErrInvalidKey
	}
	st, err := s.store.Lookup(ctx, id)
	if errors.Is(err, ingestkey.ErrNotFound) || (err == nil && (st.Revoked || !ingestkey.Matches(secret, st.Hash))) {
		return uuid.Nil, "", ingestkey.ErrInvalidKey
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
