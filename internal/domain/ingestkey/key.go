package ingestkey

import (
	"errors"
	"time"

	"github.com/google/uuid"
)

// Key is a stored key, without its secret.
type Key struct {
	ID         string
	Name       string
	CreatedAt  time.Time
	LastUsedAt *time.Time
	RevokedAt  *time.Time
}

// Stored is a key as needed to check it.
type Stored struct {
	Tenant     uuid.UUID
	Hash       string
	Revoked    bool
	LastUsedAt *time.Time
}

// Errors.
var (
	ErrNotAllowed = errors.New("only admins manage ingest keys")
	ErrInvalidKey = errors.New("invalid ingest key")
	ErrNotFound   = errors.New("ingest key not found")
)
