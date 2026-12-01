package httpx_test

import (
	"testing"

	"github.com/ahmethakanbesel/smart-campaign-composer/internal/platform/httpx"
)

func TestRoute(t *testing.T) {
	tests := []struct{ in, want string }{
		{"/api/t/acme-moda/campaigns/0193a0c0-0000-7000-8000-00000000a001/live", "/api/t/{tenant}/campaigns/{id}/live"},
		{"/snapshots/0193a0c0-0000-7000-8000-00000000a001/members", "/snapshots/{id}/members"},
		{"/customers/1004566/consent", "/customers/{id}/consent"},
		{"/u/AZOgwAAAcACAAAAAAACgAQAAAAAAD1J2AQGiAbcdefghij", "/u/{token}"},
		{"/v1/events", "/v1/events"},
	}
	for _, tt := range tests {
		if got := httpx.Route(tt.in); got != tt.want {
			t.Errorf("Route(%q) = %q, want %q", tt.in, got, tt.want)
		}
	}
}
