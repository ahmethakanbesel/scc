package settings_test

import (
	"context"
	"testing"

	"github.com/google/uuid"

	"github.com/ahmethakanbesel/smart-campaign-composer/internal/domain/auth"
	"github.com/ahmethakanbesel/smart-campaign-composer/internal/domain/settings"
	"github.com/ahmethakanbesel/smart-campaign-composer/internal/platform/tenant"
	service "github.com/ahmethakanbesel/smart-campaign-composer/internal/service/settings"
)

// memStore keeps one tenant's settings and checks the version like the Postgres store.
type memStore struct{ cur settings.Settings }

func (s *memStore) Get(context.Context, tenant.ID) (settings.Settings, error) { return s.cur, nil }
func (s *memStore) Save(_ context.Context, _ tenant.ID, next settings.Settings, _ uuid.UUID) (settings.Settings, error) {
	if next.Version != s.cur.Version {
		return settings.Settings{}, settings.ErrVersion
	}
	next.Version++
	s.cur = next
	return next, nil
}

type entry struct {
	actor          uuid.UUID
	action, target string
	details        map[string]any
}

// recordingAuditor keeps what would be written to the audit log.
type recordingAuditor struct{ got []entry }

func (a *recordingAuditor) Record(_ context.Context, _ tenant.ID, actor uuid.UUID, action, _, targetID string, details map[string]any) {
	a.got = append(a.got, entry{actor: actor, action: action, target: targetID, details: details})
}

// TestUpdateIsAudited: every saved change is in the audit log with its old and new values; a refused,
// invalid or conflicting change writes nothing.
func TestUpdateIsAudited(t *testing.T) {
	tn := tenant.Trusted(uuid.New())
	admin := auth.Membership{Role: auth.Admin}
	by := uuid.New()
	changed := func(f func(*settings.Settings)) settings.Settings {
		s := settings.Default()
		f(&s)
		return s
	}
	tests := []struct {
		name    string
		member  auth.Membership
		next    settings.Settings
		wantErr bool
		entries int
	}{
		{name: "admin change", member: admin, next: changed(func(s *settings.Settings) { s.Timezone = "UTC"; s.QuietStart, s.QuietEnd = "22:00", "09:00" }), entries: 1},
		{name: "marketer refused", member: auth.Membership{Role: auth.Marketer}, next: changed(func(s *settings.Settings) { s.Timezone = "UTC" }), wantErr: true},
		{name: "invalid", member: admin, next: changed(func(s *settings.Settings) { s.Languages = nil }), wantErr: true},
		{name: "changed by someone else", member: admin, next: changed(func(s *settings.Settings) { s.Version = 7 }), wantErr: true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			audit := &recordingAuditor{}
			svc := service.NewService(&memStore{cur: settings.Default()}, audit)
			_, err := svc.Update(context.Background(), tn, tt.member, by, tt.next)
			if (err != nil) != tt.wantErr || len(audit.got) != tt.entries {
				t.Fatalf("Update() error = %v, audit entries = %d, want error %v and %d entries", err, len(audit.got), tt.wantErr, tt.entries)
			}
			for _, e := range audit.got {
				before, _ := e.details["before"].(map[string]any)
				after, _ := e.details["after"].(map[string]any)
				if e.action != "settings.updated" || e.actor != by || e.target != tn.String() ||
					before["timezone"] != "Europe/Istanbul" || after["timezone"] != "UTC" || after["quiet_hours_start"] != "22:00" {
					t.Errorf("audit entry = %+v", e)
				}
			}
		})
	}
}
