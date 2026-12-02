package auth_test

import (
	"context"
	"errors"
	"testing"

	service "github.com/ahmethakanbesel/smart-campaign-composer/internal/service/auth"

	"github.com/google/uuid"

	"github.com/ahmethakanbesel/smart-campaign-composer/internal/domain/auth"
	"github.com/ahmethakanbesel/smart-campaign-composer/internal/platform/tenant"
)

type memStore struct{ list []auth.Member }

func (s *memStore) List(context.Context, tenant.ID) ([]auth.Member, error) { return s.list, nil }
func (s *memStore) UserByEmail(context.Context, string) (uuid.UUID, bool, error) {
	return uuid.Nil, false, nil
}
func (s *memStore) CreateUser(context.Context, uuid.UUID, string, string, string) error { return nil }
func (s *memStore) Add(_ context.Context, _ tenant.ID, m auth.Member) error {
	s.list = append(s.list, m)
	return nil
}
func (s *memStore) Update(context.Context, tenant.ID, auth.Member) error { return nil }
func (s *memStore) Remove(context.Context, tenant.ID, uuid.UUID) error   { return nil }

func TestRules(t *testing.T) {
	me, other := uuid.New(), uuid.New()
	admin := auth.Membership{Role: auth.Admin}
	marketer := auth.Membership{Role: auth.Marketer}
	tests := []struct {
		name string
		list []auth.Member
		run  func(s *service.MemberService) error
		want error
	}{
		{name: "marketers can't manage members", run: func(s *service.MemberService) error {
			_, _, err := s.Add(context.Background(), tenant.ID{}, marketer, auth.Member{Email: "a@example.com", Name: "A", Role: auth.Viewer})
			return err
		}, want: auth.ErrNotAllowed},
		{name: "invalid email", run: func(s *service.MemberService) error {
			_, _, err := s.Add(context.Background(), tenant.ID{}, admin, auth.Member{Email: "nope", Name: "A", Role: auth.Viewer})
			return err
		}, want: auth.ErrInvalid},
		{name: "unknown role", run: func(s *service.MemberService) error {
			_, _, err := s.Add(context.Background(), tenant.ID{}, admin, auth.Member{Email: "a@example.com", Name: "A", Role: "owner"})
			return err
		}, want: auth.ErrInvalid},
		{name: "can't drop own admin rights", list: []auth.Member{{UserID: me, Role: auth.Admin}, {UserID: other, Role: auth.Admin}}, run: func(s *service.MemberService) error {
			return s.Update(context.Background(), tenant.ID{}, admin, me, auth.Member{UserID: me, Role: auth.Viewer})
		}, want: auth.ErrSelf},
		{name: "last admin stays", list: []auth.Member{{UserID: me, Role: auth.Admin}, {UserID: other, Role: auth.Admin}}, run: func(s *service.MemberService) error {
			return s.Remove(context.Background(), tenant.ID{}, admin, me, other)
		}, want: nil},
		{name: "can't demote the only other admin when none remain", list: []auth.Member{{UserID: other, Role: auth.Admin}}, run: func(s *service.MemberService) error {
			return s.Update(context.Background(), tenant.ID{}, admin, me, auth.Member{UserID: other, Role: auth.Marketer})
		}, want: auth.ErrLastAdmin},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			err := tt.run(service.NewMemberService(&memStore{list: tt.list}))
			if !errors.Is(err, tt.want) {
				t.Errorf("err = %v, want %v", err, tt.want)
			}
		})
	}
}
