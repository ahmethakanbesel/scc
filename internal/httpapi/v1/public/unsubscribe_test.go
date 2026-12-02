package public_test

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/ahmethakanbesel/smart-campaign-composer/internal/domain/unsubscribe"
	httpapi "github.com/ahmethakanbesel/smart-campaign-composer/internal/httpapi/v1/public"
	"github.com/ahmethakanbesel/smart-campaign-composer/internal/platform/tenant"
)

type recordingSender struct{ got []string }

func (r *recordingSender) Suppress(ctx context.Context, customer uint64, channel, reason string) error {
	t, err := tenant.From(ctx)
	if err != nil {
		return err
	}
	r.got = append(r.got, t.String()+"|"+channel+"|"+reason)
	_ = customer
	return nil
}

func TestUnsubscribe(t *testing.T) {
	tn := uuid.New()
	valid := unsubscribe.Sign([]byte("key"), unsubscribe.Token{Tenant: tn, Customer: 42, Channel: "email", Campaign: uuid.New()})
	forged := unsubscribe.Sign([]byte("other"), unsubscribe.Token{Tenant: tn, Customer: 42, Channel: "email", Campaign: uuid.New()})
	tests := []struct {
		name, method, token, lang string
		status                    int
		bodyHas                   string
		suppressed                bool
	}{
		{name: "confirmation page", method: http.MethodGet, token: valid, lang: "tr", status: 200, bodyHas: "Aboneliğimi iptal et"},
		{name: "one-click post", method: http.MethodPost, token: valid, lang: "en", status: 200, bodyHas: "send you campaign emails", suppressed: true},
		{name: "forged token", method: http.MethodPost, token: forged, lang: "en", status: 404, bodyHas: "This link isn"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			sender := &recordingSender{}
			h := httpapi.NewUnsubscribe("key", sender, 60, time.Now)
			req := httptest.NewRequestWithContext(context.Background(), tt.method, "/u/"+tt.token, strings.NewReader("List-Unsubscribe=One-Click"))
			req.Header.Set("Accept-Language", tt.lang)
			rec := httptest.NewRecorder()
			h.ServeHTTP(rec, req)
			if rec.Code != tt.status || !strings.Contains(rec.Body.String(), tt.bodyHas) || (len(sender.got) == 1) != tt.suppressed {
				t.Errorf("status %d, suppressed %v, body %q", rec.Code, sender.got, rec.Body.String())
			}
			if tt.suppressed && sender.got[0] != tn.String()+"|email|link" {
				t.Errorf("suppressed %v, want tenant from the token", sender.got)
			}
		})
	}
}

func TestUnsubscribeRateLimit(t *testing.T) {
	h := httpapi.NewUnsubscribe("key", &recordingSender{}, 1, time.Now)
	codes := map[int]int{}
	for range 10 {
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, httptest.NewRequestWithContext(context.Background(), http.MethodGet, "/u/x", nil))
		codes[rec.Code]++
	}
	if codes[http.StatusTooManyRequests] == 0 {
		t.Errorf("no request was limited: %v", codes)
	}
}
