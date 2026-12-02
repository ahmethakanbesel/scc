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
	"github.com/ahmethakanbesel/smart-campaign-composer/internal/sender/fanout"
)

var _ fanout.Store = (*Store)(nil)

// Enqueuer inserts jobs inside a transaction.
type Enqueuer interface {
	InsertTx(ctx context.Context, tx pg.Tx, args jobs.Args, o jobs.Opts) error
	InsertManyTx(ctx context.Context, tx pg.Tx, args []jobs.Args, o jobs.Opts) error
	Ready(ctx context.Context, queue string) (int, error)
}

// Store is the sender's Postgres adapter.
type Store struct {
	db   *pg.DB
	jobs Enqueuer
}

// New returns the store.
func New(db *pg.DB, jobs Enqueuer) *Store { return &Store{db: db, jobs: jobs} }

// ControlQueue runs launch, freeze and fan-out jobs.
const ControlQueue = "control"

const dispatchCols = `id, campaign_id, name, status, pause_reason, segment, channels, channel_mode, variants, campaign_vars, pieces, languages,
	fallback_language, timezone, quiet_hours_start, quiet_hours_end, send_at, members, cursors, fanout_done, created_at, updated_at,
	completed_at, version`

func scanDispatch(row pgx.Row) (*dispatch.Dispatch, error) {
	var s dispatch.State
	var status string
	var variants, vars, pieces, members, cursors []byte
	err := row.Scan(&s.ID, &s.CampaignID, &s.Name, &status, &s.PauseReason, &s.Segment, &s.Channels, &s.ChannelMode, &variants, &vars, &pieces,
		&s.Languages, &s.FallbackLanguage, &s.Timezone, &s.QuietStart, &s.QuietEnd, &s.SendAt, &members, &cursors, &s.FanoutDone,
		&s.CreatedAt, &s.UpdatedAt, &s.CompletedAt, &s.Version)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, dispatch.ErrNotFound
	}
	if err != nil {
		return nil, err
	}
	s.Status = dispatch.Status(status)
	err = errors.Join(json.Unmarshal(variants, &s.Variants), json.Unmarshal(vars, &s.CampaignVars), json.Unmarshal(pieces, &s.Pieces),
		json.Unmarshal(members, &s.Members), json.Unmarshal(cursors, &s.Cursors))
	return dispatch.FromState(s), err
}

// Get loads a dispatch.
func (s *Store) Get(ctx context.Context, t tenant.ID, id uuid.UUID) (*dispatch.Dispatch, error) {
	var d *dispatch.Dispatch
	err := s.db.InTenant(ctx, t, func(tx pg.Tx) error {
		var err error
		d, err = scanDispatch(tx.QueryRow(ctx, `SELECT `+dispatchCols+` FROM dispatches WHERE id = $1`, id))
		return err
	})
	return d, err
}

// ByCampaign loads the dispatch of a campaign.
func (s *Store) ByCampaign(ctx context.Context, t tenant.ID, campaignID uuid.UUID) (*dispatch.Dispatch, error) {
	var d *dispatch.Dispatch
	err := s.db.InTenant(ctx, t, func(tx pg.Tx) error {
		var err error
		d, err = scanDispatch(tx.QueryRow(ctx, `SELECT `+dispatchCols+` FROM dispatches WHERE campaign_id = $1`, campaignID))
		return err
	})
	return d, err
}

// Create stores a new dispatch and schedules its freeze job at the send time. A second request for
// the same campaign returns the first dispatch.
func (s *Store) Create(ctx context.Context, t tenant.ID, d *dispatch.Dispatch) (*dispatch.Dispatch, error) {
	st := d.State
	variants, _ := json.Marshal(st.Variants) // plain values
	vars, _ := json.Marshal(st.CampaignVars)
	pieces, _ := json.Marshal(st.Pieces)
	var out *dispatch.Dispatch
	err := s.db.InTenant(ctx, t, func(tx pg.Tx) error {
		mode := st.ChannelMode
		if mode == "" {
			mode = dispatch.ModeAll
		}
		tag, err := tx.Exec(ctx, `INSERT INTO dispatches (id, campaign_id, name, status, segment, channels, channel_mode, variants, campaign_vars,
			pieces, languages, fallback_language, timezone, quiet_hours_start, quiet_hours_end, send_at)
			VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11, $12, $13, $14, $15, $16) ON CONFLICT (tenant_id, campaign_id) DO NOTHING`,
			st.ID, st.CampaignID, st.Name, st.Status, st.Segment, st.Channels, mode, variants, vars, pieces, st.Languages, st.FallbackLanguage,
			st.Timezone, st.QuietStart, st.QuietEnd, st.SendAt)
		if err != nil {
			return err
		}
		if tag.RowsAffected() == 1 {
			if err := s.jobs.InsertTx(ctx, tx, fanout.FreezeJob{Tenant: t.UUID(), Dispatch: st.ID},
				jobs.Opts{Queue: ControlQueue, ScheduledAt: st.SendAt, MaxAttempts: 50}); err != nil {
				return err
			}
		}
		out, err = scanDispatch(tx.QueryRow(ctx, `SELECT `+dispatchCols+` FROM dispatches WHERE campaign_id = $1`, st.CampaignID))
		return err
	})
	return out, err
}

func saveTx(ctx context.Context, tx pg.Tx, d *dispatch.Dispatch) error {
	st := d.State
	members, _ := json.Marshal(st.Members)
	cursors, _ := json.Marshal(st.Cursors)
	fanoutDone := st.FanoutDone
	if fanoutDone == nil {
		fanoutDone = []string{}
	}
	tag, err := tx.Exec(ctx, `UPDATE dispatches SET status = $2, pause_reason = $3, members = $4, cursors = $5, fanout_done = $6,
		updated_at = $7, completed_at = $8, version = version + 1 WHERE id = $1 AND version = $9`,
		st.ID, st.Status, st.PauseReason, members, cursors, fanoutDone, st.UpdatedAt, st.CompletedAt, st.Version)
	if err != nil {
		return err
	}
	if tag.RowsAffected() == 0 {
		return dispatch.ErrVersion
	}
	d.Version++
	return nil
}

// Save writes status, cursors and counts, checking the version.
func (s *Store) Save(ctx context.Context, t tenant.ID, d *dispatch.Dispatch) error {
	return s.db.InTenant(ctx, t, func(tx pg.Tx) error { return saveTx(ctx, tx, d) })
}

// SaveFrozen saves a dispatch that started sending and enqueues the first pages.
func (s *Store) SaveFrozen(ctx context.Context, t tenant.ID, d *dispatch.Dispatch, pages []fanout.PageJob) error {
	return s.db.InTenant(ctx, t, func(tx pg.Tx) error {
		if err := saveTx(ctx, tx, d); err != nil {
			return err
		}
		args := make([]jobs.Args, len(pages))
		for i, p := range pages {
			args[i] = p
		}
		return s.jobs.InsertManyTx(ctx, tx, args, jobs.Opts{Queue: ControlQueue, MaxAttempts: 25})
	})
}

// WritePage inserts a page of messages and moves the cursor in one transaction.
func (s *Store) WritePage(ctx context.Context, t tenant.ID, d *dispatch.Dispatch, msgs []fanout.NewMessage, next *fanout.PageJob) error {
	return s.db.InTenant(ctx, t, func(tx pg.Tx) error {
		b := &pgx.Batch{}
		queued := map[string]bool{}
		for _, m := range msgs {
			rendered, _ := json.Marshal(m.Rendered) // plain struct
			b.Queue(`INSERT INTO messages (id, dispatch_id, customer_id, channel, language, variant, contact, timezone, rendered, status, skip_reason)
				VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11) ON CONFLICT DO NOTHING`,
				m.ID, d.ID, int64(m.CustomerID), m.Channel, m.Language, m.Variant, m.Contact, m.Timezone, rendered, m.Status, m.SkipReason) //nolint:gosec // ids fit
			if m.Status == delivery.Queued {
				queued[m.Channel] = true
			}
		}
		if err := tx.SendBatch(ctx, b).Close(); err != nil {
			return err
		}
		for ch := range queued {
			// Tell the feeder this tenant has work (global table).
			if _, err := tx.Exec(ctx, `INSERT INTO delivery_backlog (channel, tenant_id, marked_at) VALUES ($1, $2, now())
				ON CONFLICT (channel, tenant_id) DO UPDATE SET marked_at = now()`, ch, t.UUID()); err != nil {
				return err
			}
		}
		if err := saveTx(ctx, tx, d); err != nil {
			return err
		}
		if next != nil {
			return s.jobs.InsertTx(ctx, tx, *next, jobs.Opts{Queue: ControlQueue, MaxAttempts: 25})
		}
		return nil
	})
}

// CompleteIfDone marks a sending dispatch completed when every channel was read and no message can
// still be sent.
func (s *Store) CompleteIfDone(ctx context.Context, t tenant.ID, id uuid.UUID, now time.Time) error {
	return s.db.InTenant(ctx, t, func(tx pg.Tx) error {
		_, err := tx.Exec(ctx, `UPDATE dispatches SET status = 'completed', completed_at = $2, updated_at = $2, version = version + 1
			WHERE id = $1 AND status = 'sending' AND cardinality(fanout_done) = cardinality(channels)
			AND NOT EXISTS (SELECT 1 FROM messages WHERE dispatch_id = $1 AND status IN ('queued', 'sending', 'retrying'))`, id, now)
		return err
	})
}

// Control pauses, resumes or cancels a dispatch. Resume enqueues the unfinished pages and marks the
// tenant as having work; cancel marks every message that hasn't been sent as cancelled.
func (s *Store) Control(ctx context.Context, t tenant.ID, id uuid.UUID, apply func(d *dispatch.Dispatch) error, action string) (*dispatch.Dispatch, error) {
	var d *dispatch.Dispatch
	err := s.db.InTenant(ctx, t, func(tx pg.Tx) error {
		var err error
		d, err = scanDispatch(tx.QueryRow(ctx, `SELECT `+dispatchCols+` FROM dispatches WHERE id = $1 FOR UPDATE`, id))
		if err != nil {
			return err
		}
		if err := apply(d); err != nil {
			return err
		}
		if err := saveTx(ctx, tx, d); err != nil {
			return err
		}
		switch action {
		case "cancel":
			_, err = tx.Exec(ctx, `UPDATE messages SET status = 'cancelled', updated_at = now()
				WHERE dispatch_id = $1 AND status IN ('queued', 'retrying')`, id)
			return err
		case "resume":
			for _, ch := range d.Channels {
				if _, err := tx.Exec(ctx, `INSERT INTO delivery_backlog (channel, tenant_id, marked_at) VALUES ($1, $2, now())
					ON CONFLICT (channel, tenant_id) DO UPDATE SET marked_at = now()`, ch, t.UUID()); err != nil {
					return err
				}
			}
			for _, ch := range d.PendingPages() {
				if err := s.jobs.InsertTx(ctx, tx, fanout.PageJob{Tenant: t.UUID(), Dispatch: id, Channel: ch}, jobs.Opts{Queue: ControlQueue, MaxAttempts: 25}); err != nil {
					return err
				}
			}
		}
		return nil
	})
	return d, err
}
