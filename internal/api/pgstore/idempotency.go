package pgstore

import (
	"context"
	"time"

	"github.com/google/uuid"

	"github.com/ahmethakanbesel/smart-campaign-composer/internal/platform/pg"
	"github.com/ahmethakanbesel/smart-campaign-composer/internal/platform/tenant"
)

// IdempotencyStore keeps Idempotency-Key records (tenant-owned).
type IdempotencyStore struct{ db *pg.DB }

// NewIdempotencyStore returns the store.
func NewIdempotencyStore(db *pg.DB) *IdempotencyStore { return &IdempotencyStore{db: db} }

// Recorded is a stored request.
type Recorded struct {
	RequestHash string
	Status      int // 0 while the first request is still running
	Response    []byte
}

// Begin claims key for a request. It returns nil when the claim is new; otherwise the earlier record.
// Expired records are replaced.
func (s *IdempotencyStore) Begin(ctx context.Context, t tenant.ID, key string, user uuid.UUID, route, hash string, now time.Time, ttl time.Duration) (*Recorded, error) {
	var rec *Recorded
	err := s.db.InTenant(ctx, t, func(tx pg.Tx) error {
		if _, err := tx.Exec(ctx, `DELETE FROM idempotency_keys WHERE key = $1 AND expires_at < $2`, key, now); err != nil {
			return err
		}
		tag, err := tx.Exec(ctx, `INSERT INTO idempotency_keys (key, user_id, route, request_hash, expires_at) VALUES ($1, $2, $3, $4, $5)
			ON CONFLICT DO NOTHING`, key, user, route, hash, now.Add(ttl))
		if err != nil || tag.RowsAffected() == 1 {
			return err
		}
		var r Recorded
		var status *int
		if err := tx.QueryRow(ctx, `SELECT request_hash, status_code, response FROM idempotency_keys WHERE key = $1`, key).
			Scan(&r.RequestHash, &status, &r.Response); err != nil {
			return err
		}
		if status != nil {
			r.Status = *status
		}
		rec = &r
		return nil
	})
	return rec, err
}

// Finish stores the response of a claimed key.
func (s *IdempotencyStore) Finish(ctx context.Context, t tenant.ID, key string, status int, body []byte) error {
	return s.db.InTenant(ctx, t, func(tx pg.Tx) error {
		_, err := tx.Exec(ctx, `UPDATE idempotency_keys SET status_code = $2, response = $3 WHERE key = $1`, key, status, body)
		return err
	})
}

// Release drops a claim so the request can be retried (after a server error).
func (s *IdempotencyStore) Release(ctx context.Context, t tenant.ID, key string) error {
	return s.db.InTenant(ctx, t, func(tx pg.Tx) error {
		_, err := tx.Exec(ctx, `DELETE FROM idempotency_keys WHERE key = $1`, key)
		return err
	})
}
