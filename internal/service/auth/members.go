// Members: who has access to a tenant, with which role and channels (RBAC,
// DECISIONS.md 21).

package auth

import (
	"context"
	"crypto/rand"
	"encoding/base64"
	"net/mail"
	"slices"
	"strings"

	"github.com/google/uuid"

	"github.com/ahmethakanbesel/smart-campaign-composer/internal/domain/auth"
	"github.com/ahmethakanbesel/smart-campaign-composer/internal/platform/tenant"
)

// MemberStore keeps users and memberships.
type MemberStore interface {
	List(ctx context.Context, t tenant.ID) ([]auth.Member, error)
	UserByEmail(ctx context.Context, email string) (uuid.UUID, bool, error)
	CreateUser(ctx context.Context, id uuid.UUID, email, name, passwordHash string) error
	Add(ctx context.Context, t tenant.ID, m auth.Member) error
	Update(ctx context.Context, t tenant.ID, m auth.Member) error
	Remove(ctx context.Context, t tenant.ID, userID uuid.UUID) error
}

// MemberService runs the use cases.
type MemberService struct{ store MemberStore }

// NewMemberService returns the service.
func NewMemberService(store MemberStore) *MemberService { return &MemberService{store: store} }

func validate(m auth.Member) error {
	if !m.Role.Valid() {
		return auth.ErrInvalid
	}
	for _, ch := range m.Channels {
		if ch != "sms" && ch != "email" {
			return auth.ErrInvalid
		}
	}
	return nil
}

// List returns the members.
func (s *MemberService) List(ctx context.Context, t tenant.ID, actor auth.Membership) ([]auth.Member, error) {
	if !actor.Can(auth.ManageUsers) {
		return nil, auth.ErrNotAllowed
	}
	return s.store.List(ctx, t)
}

// Add gives a person access. A new user gets a generated password, returned once.
func (s *MemberService) Add(ctx context.Context, t tenant.ID, actor auth.Membership, m auth.Member) (auth.Member, string, error) {
	if !actor.Can(auth.ManageUsers) {
		return auth.Member{}, "", auth.ErrNotAllowed
	}
	m.Email = strings.TrimSpace(strings.ToLower(m.Email))
	if a, err := mail.ParseAddress(m.Email); err != nil || a.Address != m.Email || strings.TrimSpace(m.Name) == "" {
		return auth.Member{}, "", auth.ErrInvalid
	}
	if err := validate(m); err != nil {
		return auth.Member{}, "", err
	}
	id, found, err := s.store.UserByEmail(ctx, m.Email)
	if err != nil {
		return auth.Member{}, "", err
	}
	password := ""
	if !found {
		if id, err = uuid.NewV7(); err != nil {
			return auth.Member{}, "", err
		}
		b := make([]byte, 12)
		_, _ = rand.Read(b)
		password = base64.RawURLEncoding.EncodeToString(b)
		if err := s.store.CreateUser(ctx, id, m.Email, strings.TrimSpace(m.Name), auth.HashPassword(password)); err != nil {
			return auth.Member{}, "", err
		}
	}
	m.UserID = id
	return m, password, s.store.Add(ctx, t, m)
}

// Update changes a member's role and channels.
func (s *MemberService) Update(ctx context.Context, t tenant.ID, actor auth.Membership, actorID uuid.UUID, m auth.Member) error {
	if !actor.Can(auth.ManageUsers) {
		return auth.ErrNotAllowed
	}
	if err := validate(m); err != nil {
		return err
	}
	if m.UserID == actorID && m.Role != auth.Admin {
		return auth.ErrSelf
	}
	if err := s.keepAnAdmin(ctx, t, m.UserID, m.Role); err != nil {
		return err
	}
	return s.store.Update(ctx, t, m)
}

// Remove takes a person's access away.
func (s *MemberService) Remove(ctx context.Context, t tenant.ID, actor auth.Membership, actorID, userID uuid.UUID) error {
	if !actor.Can(auth.ManageUsers) {
		return auth.ErrNotAllowed
	}
	if userID == actorID {
		return auth.ErrSelf
	}
	if err := s.keepAnAdmin(ctx, t, userID, ""); err != nil {
		return err
	}
	return s.store.Remove(ctx, t, userID)
}

func (s *MemberService) keepAnAdmin(ctx context.Context, t tenant.ID, userID uuid.UUID, newRole auth.Role) error {
	ms, err := s.store.List(ctx, t)
	if err != nil {
		return err
	}
	admins := slices.IndexFunc(ms, func(m auth.Member) bool { return m.Role == auth.Admin && m.UserID != userID })
	if newRole != auth.Admin && admins < 0 {
		return auth.ErrLastAdmin
	}
	return nil
}
