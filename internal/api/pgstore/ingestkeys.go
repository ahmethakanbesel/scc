package pgstore

import (
	"context"
	"errors"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/ahmethakanbesel/smart-campaign-composer/internal/api/ingestkeys"
	"github.com/ahmethakanbesel/smart-campaign-composer/internal/platform/pg"
	"github.com/ahmethakanbesel/smart-campaign-composer/internal/platform/tenant"
)

var _ ingestkeys.Store = (*IngestKeyStore)(nil)

// IngestKeyStore keeps ingest keys (a global table; queries name the tenant explicitly).
type IngestKeyStore struct{ db *pg.DB }

// NewIngestKeyStore returns the store.
func NewIngestKeyStore(db *pg.DB) *IngestKeyStore { return &IngestKeyStore{db: db} }

// List returns a tenant's keys.
func (s *IngestKeyStore) List(ctx context.Context, t tenant.ID) ([]ingestkeys.Key, error) {
	var out []ingestkeys.Key
	err := s.db.InGlobal(ctx, func(tx pg.Tx) error {
		rows, err := tx.Query(ctx, `SELECT id, name, created_at, last_used_at, revoked_at FROM ingest_keys WHERE tenant_id = $1 ORDER BY created_at`, t.UUID())
		if err != nil {
			return err
		}
		out, err = pgx.CollectRows(rows, func(r pgx.CollectableRow) (ingestkeys.Key, error) {
			var k ingestkeys.Key
			return k, r.Scan(&k.ID, &k.Name, &k.CreatedAt, &k.LastUsedAt, &k.RevokedAt)
		})
		return err
	})
	return out, err
}

// Create stores a key's hash.
func (s *IngestKeyStore) Create(ctx context.Context, t tenant.ID, id, name, hash string) (ingestkeys.Key, error) {
	k := ingestkeys.Key{ID: id, Name: name}
	err := s.db.InGlobal(ctx, func(tx pg.Tx) error {
		return tx.QueryRow(ctx, `INSERT INTO ingest_keys (id, tenant_id, name, secret_hash) VALUES ($1, $2, $3, $4) RETURNING created_at`,
			id, t.UUID(), name, hash).Scan(&k.CreatedAt)
	})
	return k, err
}

// Revoke marks a tenant's key revoked.
func (s *IngestKeyStore) Revoke(ctx context.Context, t tenant.ID, id string) error {
	return s.db.InGlobal(ctx, func(tx pg.Tx) error {
		tag, err := tx.Exec(ctx, `UPDATE ingest_keys SET revoked_at = now() WHERE id = $1 AND tenant_id = $2 AND revoked_at IS NULL`, id, t.UUID())
		if err == nil && tag.RowsAffected() == 0 {
			return ingestkeys.ErrNotFound
		}
		return err
	})
}

// Lookup finds a key by id.
func (s *IngestKeyStore) Lookup(ctx context.Context, id string) (ingestkeys.Stored, error) {
	var st ingestkeys.Stored
	var revoked *time.Time
	err := s.db.InGlobal(ctx, func(tx pg.Tx) error {
		return tx.QueryRow(ctx, `SELECT tenant_id, secret_hash, revoked_at, last_used_at FROM ingest_keys WHERE id = $1`, id).
			Scan(&st.Tenant, &st.Hash, &revoked, &st.LastUsedAt)
	})
	if errors.Is(err, pgx.ErrNoRows) {
		return st, ingestkeys.ErrNotFound
	}
	st.Revoked = revoked != nil
	return st, err
}

// Touch records when a key was last used.
func (s *IngestKeyStore) Touch(ctx context.Context, id string, at time.Time) error {
	return s.db.InGlobal(ctx, func(tx pg.Tx) error {
		_, err := tx.Exec(ctx, `UPDATE ingest_keys SET last_used_at = $2 WHERE id = $1`, id, at)
		return err
	})
}
