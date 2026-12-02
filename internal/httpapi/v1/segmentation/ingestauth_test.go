package segmentation_test

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/ahmethakanbesel/smart-campaign-composer/internal/domain/ingestkey"
	httpapi "github.com/ahmethakanbesel/smart-campaign-composer/internal/httpapi/v1/segmentation"
	"github.com/ahmethakanbesel/smart-campaign-composer/internal/platform/internaltoken"
	"github.com/ahmethakanbesel/smart-campaign-composer/internal/platform/tenant"
)

func TestIngestAuth(t *testing.T) {
	signer := internaltoken.New("secret", time.Minute, time.Now)
	tn := tenant.Trusted(uuid.New())
	_, good := ingestkey.Dev("secret", "acme")
	var calls atomic.Int32
	api := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		var body struct{ Key string }
		_ = json.NewDecoder(r.Body).Decode(&body)
		if _, err := signer.VerifyService(strings.TrimPrefix(r.Header.Get("Authorization"), "Bearer ")); err != nil || body.Key != good {
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		_ = json.NewEncoder(w).Encode(map[string]any{"key_id": "k1", "token": signer.Sign(tn, "api"), "expires_in": 60})
	}))
	defer api.Close()

	auth := httpapi.NewIngestAuth(api.URL, signer, nil, 100, time.Minute, time.Now, nil)
	var seen tenant.ID
	h := auth.Wrap(http.HandlerFunc(func(_ http.ResponseWriter, r *http.Request) { seen, _ = tenant.From(r.Context()) }),
		http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(http.StatusTeapot) }))
	do := func(key string) int {
		req := httptest.NewRequestWithContext(context.Background(), http.MethodPost, "/v1/events", nil)
		req.Header.Set("Authorization", "Bearer "+key)
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, req)
		return rec.Code
	}

	if code := do(good); code != 200 || seen != tn {
		t.Fatalf("good key: %d, tenant %v", code, seen)
	}
	do(good)
	if calls.Load() != 1 {
		t.Errorf("api asked %d times; the answer should be cached", calls.Load())
	}
	if code := do("dev-internal-token"); code != http.StatusTeapot {
		t.Errorf("a non-key token should go to the internal-token check, got %d", code)
	}
	bad := "scc_ik_abcdefghijkl_" + strings.Repeat("x", 32)
	codes := map[int]int{}
	for range 15 {
		codes[do(bad)]++
	}
	if codes[http.StatusUnauthorized] == 0 || codes[http.StatusTooManyRequests] == 0 {
		t.Errorf("wrong keys: %v; want 401s, then 429 once the attempts run out", codes)
	}
}
