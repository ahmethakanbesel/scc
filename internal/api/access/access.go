// Package access holds roles and permissions (RBAC, DECISIONS.md 21). A membership gives a user one
// role and a set of channels in one tenant.
package access

import (
	"slices"

	"github.com/google/uuid"
)

// Role of a user in a tenant.
type Role string

// Roles.
const (
	Admin    Role = "admin"
	Marketer Role = "marketer"
	Viewer   Role = "viewer"
)

// Permission is something a role may do.
type Permission string

// Permissions.
const (
	ReadCampaigns   Permission = "campaigns.read"
	WriteCampaigns  Permission = "campaigns.write"
	ApproveCampaign Permission = "campaigns.approve"
	LaunchCampaign  Permission = "campaigns.launch"
	ManageSettings  Permission = "settings.manage"
	ManageUsers     Permission = "users.manage"
	ManageBreakers  Permission = "breakers.manage"
)

var grants = map[Role][]Permission{
	Admin:    {ReadCampaigns, WriteCampaigns, ApproveCampaign, LaunchCampaign, ManageSettings, ManageUsers, ManageBreakers},
	Marketer: {ReadCampaigns, WriteCampaigns, ApproveCampaign, LaunchCampaign},
	Viewer:   {ReadCampaigns},
}

// Membership is a user's access to one tenant.
type Membership struct {
	TenantID   uuid.UUID
	TenantSlug string
	TenantName string
	Role       Role
	Channels   []string
}

// Can reports whether the membership's role grants p.
func (m Membership) Can(p Permission) bool { return slices.Contains(grants[m.Role], p) }

// AllowsChannels reports whether every channel is among the membership's channels.
func (m Membership) AllowsChannels(channels []string) bool {
	for _, ch := range channels {
		if !slices.Contains(m.Channels, ch) {
			return false
		}
	}
	return true
}

// Valid reports whether r is a known role.
func (r Role) Valid() bool { _, ok := grants[r]; return ok }
