package httpapi

import (
	"context"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/ahmethakanbesel/smart-campaign-composer/internal/api/access"
	"github.com/ahmethakanbesel/smart-campaign-composer/internal/api/auth"
	"github.com/ahmethakanbesel/smart-campaign-composer/internal/platform/tenant"
)

type membershipsOnly struct {
	auth.Store
	ms []access.Membership
}

func (m membershipsOnly) Memberships(context.Context, uuid.UUID) ([]access.Membership, error) {
	return m.ms, nil
}

// TestTenantFromURLOnly: a tenant the user doesn't belong to doesn't exist for them (404), and the
// tenant in the context is the one from the URL, after the membership check.
func TestTenantFromURLOnly(t *testing.T) {
	a := uuid.New()
	s := &Server{
		auth: auth.NewService(membershipsOnly{ms: []access.Membership{{TenantID: a, TenantSlug: "acme", Role: access.Viewer}}}, time.Hour, time.Now),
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
