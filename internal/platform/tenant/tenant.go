// Package tenant carries the current tenant through a request or job (DECISIONS.md, 32).
//
// An ID can't be built from an arbitrary UUID: it comes from the HTTP middleware that checked the
// URL and the user's membership, from a verified internal token, or from Trusted, which only the job
// runner and tests may call (enforced by forbidigo).
package tenant

import (
	"context"
	"errors"

	"github.com/google/uuid"
)

// ID identifies a tenant whose access has been checked.
type ID struct {
	id uuid.UUID
}

// Trusted wraps a tenant id whose access was checked elsewhere. Only the job runner, the internal
// token verifier and tests may call it.
func Trusted(id uuid.UUID) ID { return ID{id: id} }

// UUID returns the tenant id.
func (t ID) UUID() uuid.UUID { return t.id }

// String returns the tenant id as text.
func (t ID) String() string { return t.id.String() }

// IsZero reports whether t is unset.
func (t ID) IsZero() bool { return t.id == uuid.Nil }

// ErrMissing is returned when a context carries no tenant.
var ErrMissing = errors.New("no tenant in context")

type ctxKey struct{}

// With returns a context carrying t.
func With(ctx context.Context, t ID) context.Context { return context.WithValue(ctx, ctxKey{}, t) }

// From returns the tenant carried by ctx.
func From(ctx context.Context) (ID, error) {
	t, ok := ctx.Value(ctxKey{}).(ID)
	if !ok || t.IsZero() {
		return ID{}, ErrMissing
	}
	return t, nil
}
