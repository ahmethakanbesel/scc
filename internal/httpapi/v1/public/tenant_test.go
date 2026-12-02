package public

import (
	"context"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	service "github.com/ahmethakanbesel/smart-campaign-composer/internal/service/auth"

	"github.com/google/uuid"

	"github.com/ahmethakanbesel/smart-campaign-composer/internal/domain/auth"
	"github.com/ahmethakanbesel/smart-campaign-composer/internal/platform/tenant"
)

type membershipsOnly struct {
	service.SessionStore
	ms []auth.Membership
}

func (m membershipsOnly) Memberships(context.Context, uuid.UUID) ([]auth.Membership, error) {
	return m.ms, nil
}

// TestTenantFromURLOnly: a tenant the user doesn't belong to doesn't exist for them (404), and the
// tenant in the context is the one from the URL, after the membership check.
func TestTenantFromURLOnly(t *testing.T) {
	a := uuid.New()
	s := &Server{
		auth: service.NewSessions(membershipsOnly{ms: []auth.Membership{{TenantID: a, TenantSlug: "acme", Role: auth.Viewer}}}, time.Hour, time.Now),
		log:  slog.New(slog.DiscardHandler),
	}
	var seen tenant.ID
	h := s.tenant(http.HandlerFunc(func(_ http.ResponseWriter, r *http.Request) { seen, _ = tenant.From(r.Context()) }))
	tests := []struct {
		name     string
		path     string
		signedIn bool
		want     int
	}{
		{name: "own tenant", path: "/api/t/acme/campaigns", signedIn: true, want: http.StatusOK},
		{name: "other tenant", path: "/api/t/beta/campaigns", signedIn: true, want: http.StatusNotFound},
		{name: "not signed in", path: "/api/t/acme/campaigns", want: http.StatusUnauthorized},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			seen = tenant.ID{}
			ctx := context.Background()
			if tt.signedIn {
				ctx = context.WithValue(ctx, userKey, auth.User{ID: uuid.New()})
			}
			rec := httptest.NewRecorder()
			h.ServeHTTP(rec, httptest.NewRequestWithContext(ctx, http.MethodGet, tt.path, nil))
			if rec.Code != tt.want || (tt.want == http.StatusOK) != (seen.UUID() == a) {
				t.Errorf("code %d, tenant %v", rec.Code, seen)
			}
		})
	}
}
