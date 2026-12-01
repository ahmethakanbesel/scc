package httpapi

import (
	"context"

	"github.com/ahmethakanbesel/smart-campaign-composer/internal/api/access"
	"github.com/ahmethakanbesel/smart-campaign-composer/internal/api/members"
	api "github.com/ahmethakanbesel/smart-campaign-composer/internal/gen/publicapi"
)

func toMember(m members.Member) api.Member {
	chs := make([]api.Channel, len(m.Channels))
	for i, c := range m.Channels {
		chs[i] = api.Channel(c)
	}
	return api.Member{UserId: m.UserID, Email: m.Email, Name: m.Name, Role: api.Role(m.Role), Channels: chs}
}

func channels(in []api.Channel) []string {
	out := make([]string, len(in))
	for i, c := range in {
		out[i] = string(c)
	}
	return out
}

// ListMembers lists the tenant's members.
func (s *Server) ListMembers(ctx context.Context, _ api.ListMembersRequestObject) (api.ListMembersResponseObject, error) {
	t, a, err := actorFrom(ctx)
	if err != nil {
		return nil, err
	}
	ms, err := s.members.List(ctx, t, a.Membership)
	if err != nil {
		return nil, err
	}
	out := api.ListMembers200JSONResponse{Members: make([]api.Member, 0, len(ms))}
	for _, m := range ms {
		out.Members = append(out.Members, toMember(m))
	}
	return out, nil
}

// AddMember gives a person access.
func (s *Server) AddMember(ctx context.Context, req api.AddMemberRequestObject) (api.AddMemberResponseObject, error) {
	t, a, err := actorFrom(ctx)
	if err != nil {
		return nil, err
	}
	b := req.Body
	m, password, err := s.members.Add(ctx, t, a.Membership, members.Member{Email: b.Email, Name: b.Name, Role: access.Role(b.Role), Channels: channels(b.Channels)})
	if err != nil {
		return nil, err
	}
	s.audit.Record(ctx, t, a.UserID, "member.added", "user", m.UserID.String(), map[string]any{"role": m.Role, "channels": m.Channels})
	out := api.AddMember201JSONResponse{Member: toMember(m)}
	if password != "" {
		out.Password = &password
	}
	return out, nil
}

// UpdateMember changes a member's role and channels.
func (s *Server) UpdateMember(ctx context.Context, req api.UpdateMemberRequestObject) (api.UpdateMemberResponseObject, error) {
	t, a, err := actorFrom(ctx)
	if err != nil {
		return nil, err
	}
	m := members.Member{UserID: req.UserId, Role: access.Role(req.Body.Role), Channels: channels(req.Body.Channels)}
	if err := s.members.Update(ctx, t, a.Membership, a.UserID, m); err != nil {
		return nil, err
	}
	s.audit.Record(ctx, t, a.UserID, "member.updated", "user", req.UserId.String(), map[string]any{"role": m.Role, "channels": m.Channels})
	ms, err := s.members.List(ctx, t, a.Membership)
	if err != nil {
		return nil, err
	}
	for _, x := range ms {
		if x.UserID == req.UserId {
			return api.UpdateMember200JSONResponse(toMember(x)), nil
		}
	}
	return nil, members.ErrNotFound
}

// RemoveMember takes a person's access away.
func (s *Server) RemoveMember(ctx context.Context, req api.RemoveMemberRequestObject) (api.RemoveMemberResponseObject, error) {
	t, a, err := actorFrom(ctx)
	if err != nil {
		return nil, err
	}
	if err := s.members.Remove(ctx, t, a.Membership, a.UserID, req.UserId); err != nil {
		return nil, err
	}
	s.audit.Record(ctx, t, a.UserID, "member.removed", "user", req.UserId.String(), nil)
	return api.RemoveMember204Response{}, nil
}
