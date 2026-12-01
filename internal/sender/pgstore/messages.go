package pgstore

import (
	"context"
	"encoding/json"
	"errors"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/ahmethakanbesel/smart-campaign-composer/internal/platform/jobs"
	"github.com/ahmethakanbesel/smart-campaign-composer/internal/platform/pg"
	"github.com/ahmethakanbesel/smart-campaign-composer/internal/platform/tenant"
	"github.com/ahmethakanbesel/smart-campaign-composer/internal/sender/delivery"
	"github.com/ahmethakanbesel/smart-campaign-composer/internal/sender/dispatch"
	"github.com/ahmethakanbesel/smart-campaign-composer/internal/sender/feeder"
)

var (
	_ delivery.Store = (*Store)(nil)
	_ feeder.Store   = (*Store)(nil)
)

// ErrMessageNotFound is returned for an unknown message.
var ErrMessageNotFound = errors.New("message not found")

// LoadForDelivery loads a message and its dispatch.
func (s *Store) LoadForDelivery(ctx context.Context, t tenant.ID, id uuid.UUID) (delivery.Message, *dispatch.Dispatch, error) {
	var m delivery.Message
	var d *dispatch.Dispatch
	err := s.db.InTenant(ctx, t, func(tx pg.Tx) error {
		var rendered []byte
		var customer int64
		err := tx.QueryRow(ctx, `SELECT id, dispatch_id, customer_id, channel, language, variant, contact, timezone, rendered, status,
			attempts, generation, created_at FROM messages WHERE id = $1`, id).
			Scan(&m.ID, &m.DispatchID, &customer, &m.Channel, &m.Language, &m.Variant, &m.Contact, &m.Timezone, &rendered, &m.Status,
				&m.Attempts, &m.Generation, &m.CreatedAt)
		if errors.Is(err, pgx.ErrNoRows) {
			return ErrMessageNotFound
		}
		if err != nil {
			return err
		}
		m.CustomerID = uint64(customer) //nolint:gosec // ids are positive
		if err := json.Unmarshal(rendered, &m.Rendered); err != nil {
			return err
		}
		d, err = scanDispatch(tx.QueryRow(ctx, `SELECT `+dispatchCols+` FROM dispatches WHERE id = $1`, m.DispatchID))
		return err
	})
	return m, d, err
}

// Suppressed reports whether the customer opted out of the channel.
func (s *Store) Suppressed(ctx context.Context, t tenant.ID, customerID uint64, channel string) (bool, error) {
	var found bool
	err := s.db.InTenant(ctx, t, func(tx pg.Tx) error {
		return tx.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM suppressions WHERE customer_id = $1 AND channel = $2)`, int64(customerID), channel).Scan(&found) //nolint:gosec // ids fit
	})
	return found, err
}

// Update changes a message.
func (s *Store) Update(ctx context.Context, t tenant.ID, id uuid.UUID, c delivery.Change, now time.Time) error {
	return s.db.InTenant(ctx, t, func(tx pg.Tx) error {
		_, err := tx.Exec(ctx, `UPDATE messages SET status = $2,
			skip_reason = CASE WHEN $3 <> '' THEN $3 ELSE skip_reason END,
			wait_reason = $4,
			attempts = attempts + CASE WHEN $5 THEN 1 ELSE 0 END,
			provider_message_id = CASE WHEN $6 <> '' THEN $6 ELSE provider_message_id END,
			last_error = CASE WHEN $7 <> '' THEN $7 ELSE last_error END,
			sent_at = COALESCE($8, sent_at),
			admitted_at = CASE WHEN $9 THEN NULL ELSE admitted_at END,
			updated_at = $10
			WHERE id = $1`, id, c.Status, c.SkipReason, c.WaitReason, c.CountAttempt, c.ProviderMessageID, c.LastError, c.SentAt, c.HandBack, now)
		if err != nil || !c.HandBack {
			return err
		}
		// A handed-back message waits for the feeder again.
		_, err = tx.Exec(ctx, `INSERT INTO delivery_backlog (channel, tenant_id, marked_at)
			SELECT channel, tenant_id, now() FROM messages WHERE id = $1
			ON CONFLICT (channel, tenant_id) DO UPDATE SET marked_at = now()`, id)
		return err
	})
}

// RecordAttempt stores one provider call.
func (s *Store) RecordAttempt(ctx context.Context, t tenant.ID, a delivery.Attempt, now time.Time) error {
	return s.db.InTenant(ctx, t, func(tx pg.Tx) error {
		id, err := uuid.NewV7()
		if err != nil {
			return err
		}
		_, err = tx.Exec(ctx, `INSERT INTO message_attempts (id, message_id, attempt, generation, result, http_status, error, duration_ms, at)
			VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9)`, id, a.MessageID, a.Attempt, a.Generation, string(a.Class), a.HTTPStatus, a.Error,
			a.Duration.Milliseconds(), now)
		return err
	})
}

// PauseDispatch pauses a sending dispatch with a reason.
func (s *Store) PauseDispatch(ctx context.Context, t tenant.ID, id uuid.UUID, reason string, now time.Time) error {
	return s.db.InTenant(ctx, t, func(tx pg.Tx) error {
		_, err := tx.Exec(ctx, `UPDATE dispatches SET status = 'paused', pause_reason = $2, updated_at = $3, version = version + 1
			WHERE id = $1 AND status = 'sending'`, id, reason, now)
		return err
	})
}

// Ready counts a channel's delivery jobs that are available or running.
func (s *Store) Ready(ctx context.Context, channel string) (int, error) {
	return s.jobs.Ready(ctx, delivery.Queue(channel))
}

// Waiting lists tenants with work for a channel, least recently served first.
func (s *Store) Waiting(ctx context.Context, channel string) ([]uuid.UUID, error) {
	var out []uuid.UUID
	err := s.db.InGlobal(ctx, func(tx pg.Tx) error {
		rows, err := tx.Query(ctx, `SELECT tenant_id FROM delivery_backlog WHERE channel = $1 ORDER BY last_served_at, tenant_id`, channel)
		if err != nil {
			return err
		}
		out, err = pgx.CollectRows(rows, pgx.RowTo[uuid.UUID])
		return err
	})
	return out, err
}

// Admit creates delivery jobs for up to n of a tenant's oldest waiting messages of sending dispatches.
func (s *Store) Admit(ctx context.Context, t tenant.ID, channel string, n int, now time.Time) (int, error) {
	var admitted int
	err := s.db.InTenant(ctx, t, func(tx pg.Tx) error {
		// The picked rows are materialized once: "WHERE id IN (SELECT … LIMIT n)" may run the subquery
		// again and update more than n rows.
		rows, err := tx.Query(ctx, `WITH picked AS MATERIALIZED (
				SELECT m.id FROM messages m JOIN dispatches d ON d.id = m.dispatch_id
				WHERE m.channel = $1 AND m.status = 'queued' AND m.admitted_at IS NULL AND d.status = 'sending'
				ORDER BY m.created_at, m.id LIMIT $2 FOR UPDATE OF m SKIP LOCKED)
			UPDATE messages SET admitted_at = $3 FROM picked WHERE messages.id = picked.id
			RETURNING messages.id`, channel, n, now)
		if err != nil {
			return err
		}
		ids, err := pgx.CollectRows(rows, pgx.RowTo[uuid.UUID])
		if err != nil {
			return err
		}
		args := make([]jobs.Args, len(ids))
		for i, id := range ids {
			args[i] = delivery.Job{Tenant: t.UUID(), Message: id, Channel: channel}
		}
		admitted = len(ids)
		return s.jobs.InsertManyTx(ctx, tx, args, jobs.Opts{Queue: delivery.Queue(channel)})
	})
	return admitted, err
}

// Served records a tenant's turn.
func (s *Store) Served(ctx context.Context, channel string, t uuid.UUID, now time.Time) error {
	return s.db.InGlobal(ctx, func(tx pg.Tx) error {
		_, err := tx.Exec(ctx, `UPDATE delivery_backlog SET last_served_at = $3 WHERE channel = $1 AND tenant_id = $2`, channel, t, now)
		return err
	})
}

// Drop removes a tenant that had nothing to admit, unless new work was marked after since.
func (s *Store) Drop(ctx context.Context, channel string, t uuid.UUID, since time.Time) error {
	return s.db.InGlobal(ctx, func(tx pg.Tx) error {
		_, err := tx.Exec(ctx, `DELETE FROM delivery_backlog WHERE channel = $1 AND tenant_id = $2 AND marked_at < $3`, channel, t, since)
		return err
	})
}
