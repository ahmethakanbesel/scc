package campaign

import (
	"github.com/google/uuid"

	"github.com/ahmethakanbesel/smart-campaign-composer/internal/domain/auth"
)

// Actor is the signed-in user acting in a tenant.
type Actor struct {
	UserID     uuid.UUID
	Membership auth.Membership
}

// Require returns ErrNotAllowed unless the actor has permission p.
func (a Actor) Require(p auth.Permission) error {
	if !a.Membership.Can(p) {
		return ErrNotAllowed
	}
	return nil
}
