package pgstore

import (
	"context"
	"encoding/json"
	"errors"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/ahmethakanbesel/smart-campaign-composer/internal/api/campaign"
	"github.com/ahmethakanbesel/smart-campaign-composer/internal/api/composer"
	"github.com/ahmethakanbesel/smart-campaign-composer/internal/platform/jobs"
	"github.com/ahmethakanbesel/smart-campaign-composer/internal/platform/pg"
	"github.com/ahmethakanbesel/smart-campaign-composer/internal/platform/tenant"
)

var _ campaign.Store = (*CampaignStore)(nil)

// Enqueuer inserts a job inside a transaction (jobs.Runner).
type Enqueuer interface {
	InsertTx(ctx context.Context, tx pg.Tx, args jobs.Args, o jobs.Opts) error
}

// CampaignStore keeps campaigns, their content and approvals.
type CampaignStore struct {
	db   *pg.DB
	jobs Enqueuer
}

// NewCampaignStore returns the store; jobs receives the launch handover jobs.
func NewCampaignStore(db *pg.DB, jobs Enqueuer) *CampaignStore {
	return &CampaignStore{db: db, jobs: jobs}
}

const campaignCols = `id, name, brief, status, plan, languages, dispatch_id, launched_at, handover_error, created_by, created_at, updated_at, version`

func scanCampaign(row pgx.Row) (campaign.State, error) {
	var st campaign.State
	var status string
	var plan []byte
	err := row.Scan(&st.ID, &st.Name, &st.Brief, &status, &plan, &st.Languages, &st.DispatchID, &st.LaunchedAt, &st.HandoverError, &st.CreatedBy, &st.CreatedAt, &st.UpdatedAt, &st.Version)
	if err != nil {
		return st, err
	}
	st.Status = campaign.Status(status)
	if plan != nil {
		var p composer.Plan
		if err := json.Unmarshal(plan, &p); err != nil {
			return st, err
		}
		st.Plan = &p
	}
	return st, nil
}

// Get loads a campaign with its pieces and, when approved or launched, its approval.
func (s *CampaignStore) Get(ctx context.Context, t tenant.ID, id uuid.UUID) (*campaign.Campaign, error) {
	var st campaign.State
	err := s.db.InTenant(ctx, t, func(tx pg.Tx) error {
		var err error
		st, err = scanCampaign(tx.QueryRow(ctx, `SELECT `+campaignCols+` FROM campaigns WHERE id = $1`, id))
		if err != nil {
			return err
		}
		rows, err := tx.Query(ctx, `SELECT channel, language, variant, fields, status, source, checks, updated_at, version
			FROM campaign_content WHERE campaign_id = $1`, id)
		if err != nil {
			return err
		}
		st.Pieces, err = pgx.CollectRows(rows, func(r pgx.CollectableRow) (campaign.Piece, error) {
			var p campaign.Piece
			var status string
			var fields, checks []byte
			if err := r.Scan(&p.Channel, &p.Language, &p.Variant, &fields, &status, &p.Source, &checks, &p.UpdatedAt, &p.Version); err != nil {
				return p, err
			}
			p.Status = campaign.PieceStatus(status)
			return p, errors.Join(json.Unmarshal(fields, &p.Fields), json.Unmarshal(checks, &p.Problems))
		})
		if err != nil {
			return err
		}
		if st.Status != campaign.Approved && st.Status != campaign.Launched {
			return nil
		}
		var a campaign.Approval
		err = tx.QueryRow(ctx, `SELECT approved_by, approved_at, content_hash FROM approvals WHERE campaign_id = $1
			ORDER BY approved_at DESC LIMIT 1`, id).Scan(&a.By, &a.At, &a.ContentHash)
		if err == nil {
			st.Approval = &a
		}
		if errors.Is(err, pgx.ErrNoRows) {
			return nil
		}
		return err
	})
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, campaign.ErrNotFound
	}
	if err != nil {
		return nil, err
	}
	return campaign.FromState(st), nil
}

// List returns recent campaigns without their content.
func (s *CampaignStore) List(ctx context.Context, t tenant.ID, limit int) ([]campaign.State, error) {
	var out []campaign.State
	err := s.db.InTenant(ctx, t, func(tx pg.Tx) error {
		rows, err := tx.Query(ctx, `SELECT `+campaignCols+` FROM campaigns ORDER BY created_at DESC LIMIT $1`, limit)
		if err != nil {
			return err
		}
		out, err = pgx.CollectRows(rows, func(r pgx.CollectableRow) (campaign.State, error) { return scanCampaign(r) })
		return err
	})
	return out, err
}

// Save writes the campaign row, its pieces and a new approval, checking the version.
func (s *CampaignStore) Save(ctx context.Context, t tenant.ID, c *campaign.Campaign, expectVersion int) error {
	return s.save(ctx, t, c, expectVersion, nil)
}

// SaveLaunched saves a launched campaign and inserts its handover job in the same transaction, so the
// launch and the intent to hand it over commit together (DECISIONS.md, 39).
func (s *CampaignStore) SaveLaunched(ctx context.Context, t tenant.ID, c *campaign.Campaign, expectVersion int) error {
	return s.save(ctx, t, c, expectVersion, func(tx pg.Tx) error {
		return s.jobs.InsertTx(ctx, tx, campaign.HandoverJob{Tenant: t.UUID(), Campaign: c.ID()},
			jobs.Opts{Queue: campaign.HandoverQueue, Unique: true})
	})
}

func (s *CampaignStore) save(ctx context.Context, t tenant.ID, c *campaign.Campaign, expectVersion int, also func(tx pg.Tx) error) error {
	st := c.State()
	var plan []byte
	if st.Plan != nil {
		var err error
		if plan, err = json.Marshal(st.Plan); err != nil {
			return err
		}
	}
	next := expectVersion + 1
	err := s.db.InTenant(ctx, t, func(tx pg.Tx) error {
		if expectVersion == 0 {
			if _, err := tx.Exec(ctx, `INSERT INTO campaigns (id, name, brief, status, plan, languages, created_by, created_at, updated_at, version)
				VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, 1)`,
				st.ID, st.Name, st.Brief, st.Status, plan, st.Languages, st.CreatedBy, st.CreatedAt, st.UpdatedAt); err != nil {
				return err
			}
		} else {
			tag, err := tx.Exec(ctx, `UPDATE campaigns SET name = $2, status = $3, plan = $4, languages = $5, dispatch_id = $6,
				launched_at = $7, updated_at = $8, handover_error = $10, version = version + 1 WHERE id = $1 AND version = $9`,
				st.ID, st.Name, st.Status, plan, st.Languages, st.DispatchID, st.LaunchedAt, st.UpdatedAt, expectVersion, st.HandoverError)
			if err != nil {
				return err
			}
			if tag.RowsAffected() == 0 {
				return campaign.ErrVersion
			}
		}
		keys := make([]string, 0, len(st.Pieces))
		for _, p := range st.Pieces {
			keys = append(keys, p.Channel+"|"+p.Language+"|"+p.Variant)
			if err := upsertPiece(ctx, tx, st.ID, p); err != nil {
				return err
			}
		}
		if _, err := tx.Exec(ctx, `DELETE FROM campaign_content WHERE campaign_id = $1
			AND NOT (channel || '|' || language || '|' || variant = ANY ($2))`, st.ID, keys); err != nil {
			return err
		}
		if st.Approval != nil && st.Status == campaign.Approved {
			id, err := uuid.NewV7()
			if err != nil {
				return err
			}
			if _, err := tx.Exec(ctx, `INSERT INTO approvals (id, campaign_id, content_hash, approved_by, approved_at)
				SELECT $1, $2, $3, $4, $5 WHERE NOT EXISTS (SELECT 1 FROM approvals WHERE campaign_id = $2 AND content_hash = $3 AND approved_at = $5)`,
				id, st.ID, st.Approval.ContentHash, st.Approval.By, st.Approval.At); err != nil {
				return err
			}
		}
		if also != nil {
			return also(tx)
		}
		return nil
	})
	if err != nil {
		return err
	}
	c.Saved(next)
	return nil
}

// SavePiece writes one piece.
func (s *CampaignStore) SavePiece(ctx context.Context, t tenant.ID, id uuid.UUID, p campaign.Piece) error {
	return s.db.InTenant(ctx, t, func(tx pg.Tx) error { return upsertPiece(ctx, tx, id, p) })
}

func upsertPiece(ctx context.Context, tx pg.Tx, id uuid.UUID, p campaign.Piece) error {
	fields, err := json.Marshal(nonNil(p.Fields))
	if err != nil {
		return err
	}
	problems := p.Problems
	if problems == nil {
		problems = []composer.Problem{}
	}
	checks, err := json.Marshal(problems)
	if err != nil {
		return err
	}
	updated := p.UpdatedAt
	if updated.IsZero() {
		updated = time.Unix(0, 0)
	}
	_, err = tx.Exec(ctx, `INSERT INTO campaign_content (campaign_id, channel, language, variant, fields, status, source, checks, updated_at, version)
		VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10)
		ON CONFLICT (tenant_id, campaign_id, channel, language, variant) DO UPDATE SET
		fields = EXCLUDED.fields, status = EXCLUDED.status, source = EXCLUDED.source, checks = EXCLUDED.checks,
		updated_at = EXCLUDED.updated_at, version = EXCLUDED.version`,
		id, p.Channel, p.Language, p.Variant, fields, p.Status, p.Source, checks, updated, p.Version)
	return err
}

func nonNil(m map[string]string) map[string]string {
	if m == nil {
		return map[string]string{}
	}
	return m
}
