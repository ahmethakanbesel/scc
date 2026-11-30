package pgstore

import (
	"context"
	"encoding/json"
	"log/slog"

	"github.com/google/uuid"

	"github.com/ahmethakanbesel/smart-campaign-composer/internal/api/campaign"
	"github.com/ahmethakanbesel/smart-campaign-composer/internal/platform/pg"
	"github.com/ahmethakanbesel/smart-campaign-composer/internal/platform/tenant"
)

var _ campaign.Auditor = (*AuditStore)(nil)

// AuditStore appends to the audit log. A failed write is logged, not returned: the action already
// happened.
type AuditStore struct {
	db  *pg.DB
	log *slog.Logger
}

// NewAuditStore returns the store.
func NewAuditStore(db *pg.DB, log *slog.Logger) *AuditStore { return &AuditStore{db: db, log: log} }

// Record appends an entry.
func (s *AuditStore) Record(ctx context.Context, t tenant.ID, actor uuid.UUID, action, targetType, targetID string, details map[string]any) {
	if details == nil {
		details = map[string]any{}
	}
	err := s.db.InTenant(ctx, t, func(tx pg.Tx) error {
		id, err := uuid.NewV7()
		if err != nil {
			return err
		}
		b, err := json.Marshal(details)
		if err != nil {
			return err
		}
		_, err = tx.Exec(ctx, `INSERT INTO audit_log (id, actor_id, action, target_type, target_id, details) VALUES ($1, $2, $3, $4, $5, $6)`,
			id, actor, action, targetType, targetID, b)
		return err
	})
	if err != nil {
		s.log.ErrorContext(ctx, "audit entry not written", "action", action, "error", err)
	}
}
