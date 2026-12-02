package retention

import (
	"context"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/ahmethakanbesel/smart-campaign-composer/internal/platform/pg"
	"github.com/ahmethakanbesel/smart-campaign-composer/internal/platform/tenant"
)

// Tenants lists every tenant id (a global table).
func Tenants(ctx context.Context, db *pg.DB) ([]uuid.UUID, error) {
	var out []uuid.UUID
	err := db.InGlobal(ctx, func(tx pg.Tx) error {
		rows, err := tx.Query(ctx, `SELECT id FROM tenants`)
		if err != nil {
			return err
		}
		out, err = pgx.CollectRows(rows, pgx.RowTo[uuid.UUID])
		return err
	})
	return out, err
}

// Purge deletes a tenant's LLM call log older than llmBefore and its expired idempotency records.
func Purge(ctx context.Context, db *pg.DB, t tenant.ID, llmBefore, now time.Time) (int64, error) {
	var n int64
	err := db.InTenant(ctx, t, func(tx pg.Tx) error {
		a, err := tx.Exec(ctx, `DELETE FROM llm_calls WHERE created_at < $1`, llmBefore)
		if err != nil {
			return err
		}
		b, err := tx.Exec(ctx, `DELETE FROM idempotency_keys WHERE expires_at < $1`, now)
		n = a.RowsAffected() + b.RowsAffected()
		return err
	})
	return n, err
}
