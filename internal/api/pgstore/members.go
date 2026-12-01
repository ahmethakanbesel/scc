package pgstore

import (
	"context"
	"errors"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/ahmethakanbesel/smart-campaign-composer/internal/api/access"
	"github.com/ahmethakanbesel/smart-campaign-composer/internal/api/members"
	"github.com/ahmethakanbesel/smart-campaign-composer/internal/platform/pg"
	"github.com/ahmethakanbesel/smart-campaign-composer/internal/platform/tenant"
)

var _ members.Store = (*MemberStore)(nil)

// MemberStore keeps memberships and users (global tables; queries name the tenant).
type MemberStore struct{ db *pg.DB }

// NewMemberStore returns the store.
func NewMemberStore(db *pg.DB) *MemberStore { return &MemberStore{db: db} }

// List returns a tenant's members.
func (s *MemberStore) List(ctx context.Context, t tenant.ID) ([]members.Member, error) {
	var out []members.Member
	err := s.db.InGlobal(ctx, func(tx pg.Tx) error {
		rows, err := tx.Query(ctx, `SELECT u.id, u.email, u.name, m.role, m.channels FROM memberships m JOIN users u ON u.id = m.user_id
			WHERE m.tenant_id = $1 ORDER BY u.name`, t.UUID())
		if err != nil {
			return err
		}
		out, err = pgx.CollectRows(rows, func(r pgx.CollectableRow) (members.Member, error) {
			var m members.Member
			var role string
			err := r.Scan(&m.UserID, &m.Email, &m.Name, &role, &m.Channels)
			m.Role = access.Role(role)
			return m, err
		})
		return err
	})
	return out, err
}

// UserByEmail finds a user.
func (s *MemberStore) UserByEmail(ctx context.Context, email string) (uuid.UUID, bool, error) {
	var id uuid.UUID
	err := s.db.InGlobal(ctx, func(tx pg.Tx) error {
		return tx.QueryRow(ctx, `SELECT id FROM users WHERE lower(email) = lower($1)`, email).Scan(&id)
	})
	if errors.Is(err, pgx.ErrNoRows) {
		return uuid.Nil, false, nil
	}
	return id, err == nil, err
}

// CreateUser stores a new user.
func (s *MemberStore) CreateUser(ctx context.Context, id uuid.UUID, email, name, hash string) error {
	return s.db.InGlobal(ctx, func(tx pg.Tx) error {
		_, err := tx.Exec(ctx, `INSERT INTO users (id, email, name, password_hash) VALUES ($1, $2, $3, $4)`, id, email, name, hash)
		return err
	})
}

// Add creates a membership.
func (s *MemberStore) Add(ctx context.Context, t tenant.ID, m members.Member) error {
	return s.db.InGlobal(ctx, func(tx pg.Tx) error {
		_, err := tx.Exec(ctx, `INSERT INTO memberships (tenant_id, user_id, role, channels) VALUES ($1, $2, $3, $4)`, t.UUID(), m.UserID, m.Role, nonNilSlice(m.Channels))
		if pg.HasCode(err, pg.CodeUniqueViolation) {
			return members.ErrExists
		}
		return err
	})
}

// Update changes a membership.
func (s *MemberStore) Update(ctx context.Context, t tenant.ID, m members.Member) error {
	return s.db.InGlobal(ctx, func(tx pg.Tx) error {
		tag, err := tx.Exec(ctx, `UPDATE memberships SET role = $3, channels = $4 WHERE tenant_id = $1 AND user_id = $2`, t.UUID(), m.UserID, m.Role, nonNilSlice(m.Channels))
		if err == nil && tag.RowsAffected() == 0 {
			return members.ErrNotFound
		}
		return err
	})
}

// Remove deletes a membership; sessions of the user stay, but the tenant is gone for them.
func (s *MemberStore) Remove(ctx context.Context, t tenant.ID, userID uuid.UUID) error {
	return s.db.InGlobal(ctx, func(tx pg.Tx) error {
		tag, err := tx.Exec(ctx, `DELETE FROM memberships WHERE tenant_id = $1 AND user_id = $2`, t.UUID(), userID)
		if err == nil && tag.RowsAffected() == 0 {
			return members.ErrNotFound
		}
		return err
	})
}

func nonNilSlice(s []string) []string {
	if s == nil {
		return []string{}
	}
	return s
}
