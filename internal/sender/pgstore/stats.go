package pgstore

import (
	"context"
	"errors"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/ahmethakanbesel/smart-campaign-composer/internal/platform/jobs"
	"github.com/ahmethakanbesel/smart-campaign-composer/internal/platform/pg"
	"github.com/ahmethakanbesel/smart-campaign-composer/internal/platform/tenant"
	"github.com/ahmethakanbesel/smart-campaign-composer/internal/sender/optout"
)

// Count is the number of messages in one group.
type Count struct {
	Channel, Variant, Language, Status, SkipReason string
	Count                                          int64
}

// Engagement is delivery and engagement per channel and variant.
type Engagement struct {
	Channel, Variant           string
	Delivered, Opened, Clicked int64
}

// Point is how many messages were sent in one second.
type Point struct {
	At      time.Time
	Channel string
	Sent    int64
}

// Stats are a dispatch's live numbers.
type Stats struct {
	Counts     []Count
	Engagement []Engagement
	Throughput []Point
	Waiting    map[string]int64
}

// Stats computes a dispatch's numbers from its messages.
func (s *Store) Stats(ctx context.Context, t tenant.ID, id uuid.UUID, window time.Duration) (Stats, error) {
	var st Stats
	err := s.db.InTenant(ctx, t, func(tx pg.Tx) error {
		rows, err := tx.Query(ctx, `SELECT channel, variant, language, status, skip_reason, count(*) FROM messages WHERE dispatch_id = $1
			GROUP BY 1, 2, 3, 4, 5 ORDER BY 1, 2, 3, 4, 5`, id)
		if err != nil {
			return err
		}
		if st.Counts, err = pgx.CollectRows(rows, func(r pgx.CollectableRow) (Count, error) {
			var c Count
			return c, r.Scan(&c.Channel, &c.Variant, &c.Language, &c.Status, &c.SkipReason, &c.Count)
		}); err != nil {
			return err
		}
		rows, err = tx.Query(ctx, `SELECT channel, variant, count(delivered_at), count(opened_at), count(clicked_at) FROM messages
			WHERE dispatch_id = $1 GROUP BY 1, 2 ORDER BY 1, 2`, id)
		if err != nil {
			return err
		}
		if st.Engagement, err = pgx.CollectRows(rows, func(r pgx.CollectableRow) (Engagement, error) {
			var e Engagement
			return e, r.Scan(&e.Channel, &e.Variant, &e.Delivered, &e.Opened, &e.Clicked)
		}); err != nil {
			return err
		}
		// The last ten minutes of sending, so a finished send still shows its curve.
		rows, err = tx.Query(ctx, `SELECT date_trunc('second', sent_at), channel, count(*) FROM messages
			WHERE dispatch_id = $1 AND sent_at >= (SELECT max(sent_at) FROM messages WHERE dispatch_id = $1) - $2::interval
			GROUP BY 1, 2 ORDER BY 1`, id, window)
		if err != nil {
			return err
		}
		if st.Throughput, err = pgx.CollectRows(rows, func(r pgx.CollectableRow) (Point, error) {
			var p Point
			return p, r.Scan(&p.At, &p.Channel, &p.Sent)
		}); err != nil {
			return err
		}
		st.Waiting = map[string]int64{}
		rows, err = tx.Query(ctx, `SELECT CASE WHEN admitted_at IS NULL AND status = 'queued' THEN 'admission' ELSE wait_reason END, count(*)
			FROM messages WHERE dispatch_id = $1 AND status IN ('queued', 'retrying') GROUP BY 1`, id)
		if err != nil {
			return err
		}
		defer rows.Close()
		for rows.Next() {
			var reason string
			var n int64
			if err := rows.Scan(&reason, &n); err != nil {
				return err
			}
			if reason == "" {
				reason = "in_queue"
			}
			st.Waiting[reason] = n
		}
		return rows.Err()
	})
	return st, err
}

// MessageRow is a message for listing.
type MessageRow struct {
	ID                            uuid.UUID
	CustomerID                    uint64
	Channel, Language, Variant    string
	Status, SkipReason, LastError string
	Attempts                      int
	UpdatedAt                     time.Time
}

// Messages lists a dispatch's messages with the given statuses, ordered by id.
func (s *Store) Messages(ctx context.Context, t tenant.ID, dispatchID uuid.UUID, statuses []string, after uuid.UUID, limit int) ([]MessageRow, error) {
	var out []MessageRow
	err := s.db.InTenant(ctx, t, func(tx pg.Tx) error {
		rows, err := tx.Query(ctx, `SELECT id, customer_id, channel, language, variant, status, skip_reason, last_error, attempts, updated_at
			FROM messages WHERE dispatch_id = $1 AND (cardinality($2::text[]) = 0 OR status = ANY ($2)) AND id > $3 ORDER BY id LIMIT $4`,
			dispatchID, statuses, after, limit)
		if err != nil {
			return err
		}
		out, err = pgx.CollectRows(rows, func(r pgx.CollectableRow) (MessageRow, error) {
			var m MessageRow
			var customer int64
			err := r.Scan(&m.ID, &customer, &m.Channel, &m.Language, &m.Variant, &m.Status, &m.SkipReason, &m.LastError, &m.Attempts, &m.UpdatedAt)
			m.CustomerID = uint64(customer) //nolint:gosec // ids are positive
			return m, err
		})
		return err
	})
	return out, err
}

// Retry queues failed and dead messages again. Clearly rejected messages (failed) get a new
// generation, so the provider sees a new idempotency key; dead ones (unknown outcome) keep theirs.
// Their queue position and send deadline start over.
func (s *Store) Retry(ctx context.Context, t tenant.ID, dispatchID uuid.UUID, ids []uuid.UUID) (int, error) {
	var n int
	err := s.db.InTenant(ctx, t, func(tx pg.Tx) error {
		tag, err := tx.Exec(ctx, `UPDATE messages SET status = 'queued', admitted_at = NULL, wait_reason = '', attempts = 0,
			generation = generation + CASE WHEN status = 'failed' THEN 1 ELSE 0 END, queued_at = now(), updated_at = now()
			WHERE dispatch_id = $1 AND id = ANY ($2) AND status IN ('failed', 'dead')`, dispatchID, ids)
		if err != nil {
			return err
		}
		n = int(tag.RowsAffected())
		if n == 0 {
			return nil
		}
		if _, err := tx.Exec(ctx, `UPDATE dispatches SET status = 'sending', completed_at = NULL, updated_at = now(), version = version + 1
			WHERE id = $1 AND status = 'completed'`, dispatchID); err != nil {
			return err
		}
		_, err = tx.Exec(ctx, `INSERT INTO delivery_backlog (channel, tenant_id, marked_at)
			SELECT DISTINCT channel, tenant_id, now() FROM messages WHERE dispatch_id = $1 AND id = ANY ($2)
			ON CONFLICT (channel, tenant_id) DO UPDATE SET marked_at = now()`, dispatchID, ids)
		return err
	})
	return n, err
}

// Callback is one delivery event.
type Callback struct {
	EventID   string
	MessageID uuid.UUID
	Status    string // delivered, undelivered, opened, clicked
	At        time.Time
}

// ErrStaleStatus reports an event that would move a message backwards; it is stored and ignored.
var ErrStaleStatus = errors.New("status does not move forward")

// ApplyCallback stores an event once and moves the message forward: sent → delivered or undelivered;
// opened and clicked only set their time. A repeated event changes nothing.
func (s *Store) ApplyCallback(ctx context.Context, t tenant.ID, c Callback) (bool, error) {
	var applied bool
	err := s.db.InTenant(ctx, t, func(tx pg.Tx) error {
		tag, err := tx.Exec(ctx, `INSERT INTO provider_events (provider_event_id, message_id, status, at) VALUES ($1, $2, $3, $4)
			ON CONFLICT DO NOTHING`, c.EventID, c.MessageID, c.Status, c.At)
		if err != nil || tag.RowsAffected() == 0 {
			return err // unknown message ids fail the foreign key and are reported by the caller
		}
		switch c.Status {
		case "opted_out":
			// The recipient replied with the opt-out keyword.
			var customer int64
			var channel string
			if err := tx.QueryRow(ctx, `SELECT customer_id, channel FROM messages WHERE id = $1`, c.MessageID).Scan(&customer, &channel); err != nil {
				return err
			}
			added, err := s.suppressTx(ctx, tx, t, uint64(customer), channel, "sms_keyword") //nolint:gosec // ids are positive
			applied = added
			return err
		case "delivered", "undelivered":
			tag, err = tx.Exec(ctx, `UPDATE messages SET status = $2, delivered_at = CASE WHEN $2 = 'delivered' THEN $3 ELSE delivered_at END,
				updated_at = now() WHERE id = $1 AND status = 'sent'`, c.MessageID, c.Status, c.At)
		case "opened":
			tag, err = tx.Exec(ctx, `UPDATE messages SET opened_at = COALESCE(opened_at, $2) WHERE id = $1 AND status IN ('sent', 'delivered')`, c.MessageID, c.At)
		case "clicked":
			tag, err = tx.Exec(ctx, `UPDATE messages SET clicked_at = COALESCE(clicked_at, $2), opened_at = COALESCE(opened_at, $2)
				WHERE id = $1 AND status IN ('sent', 'delivered')`, c.MessageID, c.At)
		}
		applied = err == nil && tag.RowsAffected() > 0
		return err
	})
	return applied, err
}

// Suppress records an opt-out, applied before the next provider call, and queues the consent change
// for segmentation in the same transaction. A repeated opt-out changes nothing.
func (s *Store) Suppress(ctx context.Context, t tenant.ID, customerID uint64, channel, reason string) (bool, error) {
	var added bool
	err := s.db.InTenant(ctx, t, func(tx pg.Tx) error {
		var err error
		added, err = s.suppressTx(ctx, tx, t, customerID, channel, reason)
		return err
	})
	return added, err
}

func (s *Store) suppressTx(ctx context.Context, tx pg.Tx, t tenant.ID, customerID uint64, channel, reason string) (bool, error) {
	tag, err := tx.Exec(ctx, `INSERT INTO suppressions (customer_id, channel, reason) VALUES ($1, $2, $3) ON CONFLICT DO NOTHING`,
		int64(customerID), channel, reason) //nolint:gosec // ids fit
	if err != nil || tag.RowsAffected() == 0 {
		return false, err
	}
	return true, s.jobs.InsertTx(ctx, tx, optout.Job{Tenant: t.UUID(), Customer: customerID, Channel: channel, Source: reason, At: time.Now().UTC()}, //nolint:forbidigo // event time
		jobs.Opts{Queue: optout.Queue, MaxAttempts: 25})
}
