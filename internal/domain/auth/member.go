package auth

import (
	"errors"

	"github.com/google/uuid"
)

// Member is a person's access to a tenant.
type Member struct {
	UserID   uuid.UUID
	Email    string
	Name     string
	Role     Role
	Channels []string
}

// Errors.
var (
	ErrNotAllowed = errors.New("only admins manage members")
	ErrNotFound   = errors.New("member not found")
	ErrLastAdmin  = errors.New("a tenant needs at least one admin")
	ErrSelf       = errors.New("you can't take away your own admin rights")
	ErrInvalid    = errors.New("invalid member")
	ErrExists     = errors.New("already a member")
)
