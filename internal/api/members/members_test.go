package members_test

import (
	"context"
	"errors"
	"testing"

	"github.com/google/uuid"

	"github.com/ahmethakanbesel/smart-campaign-composer/internal/api/access"
	"github.com/ahmethakanbesel/smart-campaign-composer/internal/api/members"
	"github.com/ahmethakanbesel/smart-campaign-composer/internal/platform/tenant"
)

type memStore struct{ list []members.Member }

func (s *memStore) List(context.Context, tenant.ID) ([]members.Member, error) { return s.list, nil }
func (s *memStore) UserByEmail(context.Context, string) (uuid.UUID, bool, error) {
	return uuid.Nil, false, nil
}
func (s *memStore) CreateUser(context.Context, uuid.UUID, string, string, string) error { return nil }
func (s *memStore) Add(_ context.Context, _ tenant.ID, m members.Member) error {
	s.list = append(s.list, m)
	return nil
}
func (s *memStore) Update(context.Context, tenant.ID, members.Member) error { return nil }
func (s *memStore) Remove(context.Context, tenant.ID, uuid.UUID) error      { return nil }

func TestRules(t *testing.T) {
	me, other := uuid.New(), uuid.New()
	admin := access.Membership{Role: access.Admin}
	marketer := access.Membership{Role: access.Marketer}
	tests := []struct {
		name string
		list []members.Member
		run  func(s *members.Service) error
		want error
	}{
		{name: "marketers can't manage members", run: func(s *members.Service) error {
			_, _, err := s.Add(context.Background(), tenant.ID{}, marketer, members.Member{Email: "a@example.com", Name: "A", Role: access.Viewer})
			return err
		}, want: members.ErrNotAllowed},
		{name: "invalid email", run: func(s *members.Service) error {
			_, _, err := s.Add(context.Background(), tenant.ID{}, admin, members.Member{Email: "nope", Name: "A", Role: access.Viewer})
			return err
		}, want: members.ErrInvalid},
		{name: "unknown role", run: func(s *members.Service) error {
			_, _, err := s.Add(context.Background(), tenant.ID{}, admin, members.Member{Email: "a@example.com", Name: "A", Role: "owner"})
			return err
		}, want: members.ErrInvalid},
		{name: "can't drop own admin rights", list: []members.Member{{UserID: me, Role: access.Admin}, {UserID: other, Role: access.Admin}}, run: func(s *members.Service) error {
			return s.Update(context.Background(), tenant.ID{}, admin, me, members.Member{UserID: me, Role: access.Viewer})
		}, want: members.ErrSelf},
		{name: "last admin stays", list: []members.Member{{UserID: me, Role: access.Admin}, {UserID: other, Role: access.Admin}}, run: func(s *members.Service) error {
			return s.Remove(context.Background(), tenant.ID{}, admin, me, other)
		}, want: nil},
		{name: "can't demote the only other admin when none remain", list: []members.Member{{UserID: other, Role: access.Admin}}, run: func(s *members.Service) error {
			return s.Update(context.Background(), tenant.ID{}, admin, me, members.Member{UserID: other, Role: access.Marketer})
		}, want: members.ErrLastAdmin},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			err := tt.run(members.NewService(&memStore{list: tt.list}))
			if !errors.Is(err, tt.want) {
				t.Errorf("err = %v, want %v", err, tt.want)
			}
		})
	}
}
