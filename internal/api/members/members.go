// Package members manages who has access to a tenant, with which role and channels (RBAC,
// DECISIONS.md 21).
package members

import (
	"context"
	"crypto/rand"
	"encoding/base64"
	"errors"
	"net/mail"
	"slices"
	"strings"

	"github.com/google/uuid"

	"github.com/ahmethakanbesel/smart-campaign-composer/internal/api/access"
	"github.com/ahmethakanbesel/smart-campaign-composer/internal/api/auth"
	"github.com/ahmethakanbesel/smart-campaign-composer/internal/platform/tenant"
)

// Member is a person's access to a tenant.
type Member struct {
	UserID   uuid.UUID
	Email    string
	Name     string
	Role     access.Role
	Channels []string
}

// Errors.
var (
	ErrNotAllowed = errors.New("only admins manage members")
	ErrNotFound   = errors.New("member not found")
	ErrLastAdmin  = errors.New("a tenant needs at least one admin")
	ErrSelf       = errors.New("you can't take away your own admin rights")
	ErrInvalid    = errors.New("invalid member")
	ErrExists     = errors.New("already a member")
)

// Store keeps users and memberships.
type Store interface {
	List(ctx context.Context, t tenant.ID) ([]Member, error)
	UserByEmail(ctx context.Context, email string) (uuid.UUID, bool, error)
	CreateUser(ctx context.Context, id uuid.UUID, email, name, passwordHash string) error
	Add(ctx context.Context, t tenant.ID, m Member) error
	Update(ctx context.Context, t tenant.ID, m Member) error
	Remove(ctx context.Context, t tenant.ID, userID uuid.UUID) error
}

// Service runs the use cases.
type Service struct{ store Store }

// NewService returns the service.
func NewService(store Store) *Service { return &Service{store: store} }

func validate(m Member) error {
	if !m.Role.Valid() {
		return ErrInvalid
	}
	for _, ch := range m.Channels {
		if ch != "sms" && ch != "email" {
			return ErrInvalid
		}
	}
	return nil
}

// List returns the members.
func (s *Service) List(ctx context.Context, t tenant.ID, actor access.Membership) ([]Member, error) {
	if !actor.Can(access.ManageUsers) {
		return nil, ErrNotAllowed
	}
	return s.store.List(ctx, t)
}

// Add gives a person access. A new user gets a generated password, returned once.
func (s *Service) Add(ctx context.Context, t tenant.ID, actor access.Membership, m Member) (Member, string, error) {
	if !actor.Can(access.ManageUsers) {
		return Member{}, "", ErrNotAllowed
	}
	m.Email = strings.TrimSpace(strings.ToLower(m.Email))
	if a, err := mail.ParseAddress(m.Email); err != nil || a.Address != m.Email || strings.TrimSpace(m.Name) == "" {
		return Member{}, "", ErrInvalid
	}
	if err := validate(m); err != nil {
		return Member{}, "", err
	}
	id, found, err := s.store.UserByEmail(ctx, m.Email)
	if err != nil {
		return Member{}, "", err
	}
	password := ""
	if !found {
		if id, err = uuid.NewV7(); err != nil {
			return Member{}, "", err
		}
		b := make([]byte, 12)
		_, _ = rand.Read(b)
		password = base64.RawURLEncoding.EncodeToString(b)
		if err := s.store.CreateUser(ctx, id, m.Email, strings.TrimSpace(m.Name), auth.HashPassword(password)); err != nil {
			return Member{}, "", err
		}
	}
	m.UserID = id
	return m, password, s.store.Add(ctx, t, m)
}

// Update changes a member's role and channels.
func (s *Service) Update(ctx context.Context, t tenant.ID, actor access.Membership, actorID uuid.UUID, m Member) error {
	if !actor.Can(access.ManageUsers) {
		return ErrNotAllowed
	}
	if err := validate(m); err != nil {
		return err
	}
	if m.UserID == actorID && m.Role != access.Admin {
		return ErrSelf
	}
	if err := s.keepAnAdmin(ctx, t, m.UserID, m.Role); err != nil {
		return err
	}
	return s.store.Update(ctx, t, m)
}

// Remove takes a person's access away.
func (s *Service) Remove(ctx context.Context, t tenant.ID, actor access.Membership, actorID, userID uuid.UUID) error {
	if !actor.Can(access.ManageUsers) {
		return ErrNotAllowed
	}
	if userID == actorID {
		return ErrSelf
	}
	if err := s.keepAnAdmin(ctx, t, userID, ""); err != nil {
		return err
	}
	return s.store.Remove(ctx, t, userID)
}

func (s *Service) keepAnAdmin(ctx context.Context, t tenant.ID, userID uuid.UUID, newRole access.Role) error {
	ms, err := s.store.List(ctx, t)
	if err != nil {
		return err
	}
	admins := slices.IndexFunc(ms, func(m Member) bool { return m.Role == access.Admin && m.UserID != userID })
	if newRole != access.Admin && admins < 0 {
		return ErrLastAdmin
	}
	return nil
}
