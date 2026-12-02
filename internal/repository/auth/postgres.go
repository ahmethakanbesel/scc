package auth

import (
	"context"
	"errors"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/ahmethakanbesel/smart-campaign-composer/internal/domain/auth"
	"github.com/ahmethakanbesel/smart-campaign-composer/internal/platform/pg"
)

// SessionStore keeps users, sessions and memberships (global tables).
type SessionStore struct{ db *pg.DB }

// NewSessionStore returns the store.
func NewSessionStore(db *pg.DB) *SessionStore { return &SessionStore{db: db} }

// UserByEmail finds a user; ErrBadCredentials when there is none.
func (s *SessionStore) UserByEmail(ctx context.Context, email string) (auth.User, string, error) {
	var u auth.User
	var hash string
	err := s.db.InGlobal(ctx, func(tx pg.Tx) error {
		return tx.QueryRow(ctx, `SELECT id, email, name, locale, password_hash FROM users WHERE lower(email) = lower($1)`, email).
			Scan(&u.ID, &u.Email, &u.Name, &u.Locale, &hash)
	})
	if errors.Is(err, pgx.ErrNoRows) {
		return auth.User{}, "", auth.ErrBadCredentials
	}
	return u, hash, err
}

// CreateSession stores a session.
func (s *SessionStore) CreateSession(ctx context.Context, tokenHash string, userID uuid.UUID, expires time.Time) error {
	return s.db.InGlobal(ctx, func(tx pg.Tx) error {
		_, err := tx.Exec(ctx, `INSERT INTO sessions (token_hash, user_id, expires_at) VALUES ($1, $2, $3)`, tokenHash, userID, expires)
		return err
	})
}

// SessionUser returns the user of a live session.
func (s *SessionStore) SessionUser(ctx context.Context, tokenHash string, now time.Time) (auth.User, error) {
	var u auth.User
	err := s.db.InGlobal(ctx, func(tx pg.Tx) error {
		return tx.QueryRow(ctx, `SELECT u.id, u.email, u.name, u.locale FROM sessions s JOIN users u ON u.id = s.user_id
			WHERE s.token_hash = $1 AND s.expires_at > $2`, tokenHash, now).Scan(&u.ID, &u.Email, &u.Name, &u.Locale)
	})
	if errors.Is(err, pgx.ErrNoRows) {
		return auth.User{}, auth.ErrNoSession
	}
	return u, err
}

// TouchSession extends a session.
func (s *SessionStore) TouchSession(ctx context.Context, tokenHash string, expires, now time.Time) error {
	return s.db.InGlobal(ctx, func(tx pg.Tx) error {
		_, err := tx.Exec(ctx, `UPDATE sessions SET expires_at = $2, last_seen_at = $3 WHERE token_hash = $1`, tokenHash, expires, now)
		return err
	})
}

// DeleteSession ends a session.
func (s *SessionStore) DeleteSession(ctx context.Context, tokenHash string) error {
	return s.db.InGlobal(ctx, func(tx pg.Tx) error {
		_, err := tx.Exec(ctx, `DELETE FROM sessions WHERE token_hash = $1`, tokenHash)
		return err
	})
}

// Memberships lists a user's active tenants.
func (s *SessionStore) Memberships(ctx context.Context, userID uuid.UUID) ([]auth.Membership, error) {
	var out []auth.Membership
	err := s.db.InGlobal(ctx, func(tx pg.Tx) error {
		rows, err := tx.Query(ctx, `SELECT t.id, t.slug, t.name, m.role, m.channels FROM memberships m JOIN tenants t ON t.id = m.tenant_id
			WHERE m.user_id = $1 AND t.status = 'active' ORDER BY t.name`, userID)
		if err != nil {
			return err
		}
		out, err = pgx.CollectRows(rows, func(r pgx.CollectableRow) (auth.Membership, error) {
			var m auth.Membership
			var role string
			err := r.Scan(&m.TenantID, &m.TenantSlug, &m.TenantName, &role, &m.Channels)
			m.Role = auth.Role(role)
			return m, err
		})
		return err
	})
	return out, err
}

// SetLocale changes a user's UI language.
func (s *SessionStore) SetLocale(ctx context.Context, userID uuid.UUID, locale string) error {
	return s.db.InGlobal(ctx, func(tx pg.Tx) error {
		_, err := tx.Exec(ctx, `UPDATE users SET locale = $2 WHERE id = $1`, userID, locale)
		return err
	})
}
