package segmentation

import (
	"bytes"
	"context"
	"encoding/json"
	"net"
	"net/http"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/go-redis/redis_rate/v10"
	"golang.org/x/time/rate"

	"github.com/ahmethakanbesel/smart-campaign-composer/internal/domain/ingestkey"
	"github.com/ahmethakanbesel/smart-campaign-composer/internal/platform/httpx"
	"github.com/ahmethakanbesel/smart-campaign-composer/internal/platform/internaltoken"
	"github.com/ahmethakanbesel/smart-campaign-composer/internal/platform/tenant"
)

// IngestAuth lets intake requests (/v1/…) authenticate with a tenant ingest key; other requests, and
// intake from our own services, use the internal token (DECISIONS.md, 34).
type IngestAuth struct {
	apiURL   string
	signer   *internaltoken.Signer
	http     *http.Client
	limiter  *redis_rate.Limiter // nil: no per-key limit
	perSec   int
	cacheTTL time.Duration
	now      func() time.Time

	mu       sync.Mutex
	cache    map[string]cachedKey // by the key's hash
	failures map[string]*rate.Limiter
	metrics  *Metrics
}

type cachedKey struct {
	tenant  tenant.ID
	keyID   string
	expires time.Time
}

// NewIngestAuth returns the middleware's state.
func NewIngestAuth(apiURL string, signer *internaltoken.Signer, limiter *redis_rate.Limiter, perSecond int, cacheTTL time.Duration, now func() time.Time, metrics *Metrics) *IngestAuth {
	return &IngestAuth{metrics: metrics,
		apiURL: apiURL, signer: signer, http: &http.Client{Timeout: 3 * time.Second}, limiter: limiter, perSec: perSecond,
		cacheTTL: cacheTTL, now: now, cache: map[string]cachedKey{}, failures: map[string]*rate.Limiter{},
	}
}

// Wrap authenticates intake requests that carry an ingest key and passes everything else to next.
func (a *IngestAuth) Wrap(next, fallback http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		key, ok := strings.CutPrefix(r.Header.Get("Authorization"), "Bearer ")
		if !strings.HasPrefix(r.URL.Path, "/v1/") || !ok || !strings.HasPrefix(key, "scc_ik_") {
			fallback.ServeHTTP(w, r)
			return
		}
		if !a.allowAttempt(r) {
			a.metrics.authFailed("too_many_failed_attempts")
			w.Header().Set("Retry-After", "60")
			httpx.WriteError(w, http.StatusTooManyRequests, "too_many_failed_attempts", nil)
			return
		}
		t, keyID, err := a.verify(r.Context(), key)
		if err != nil {
			a.failed(r)
			a.metrics.authFailed("invalid_key")
			httpx.WriteError(w, http.StatusUnauthorized, "invalid_ingest_key", nil)
			return
		}
		if a.limiter != nil {
			res, err := a.limiter.Allow(r.Context(), "scc:ingest:"+keyID, redis_rate.PerSecond(a.perSec))
			if err == nil && res.Allowed == 0 {
				a.metrics.authFailed("rate_limited")
				w.Header().Set("Retry-After", strconv.Itoa(max(int(res.RetryAfter.Seconds()+0.999), 1)))
				httpx.WriteError(w, http.StatusTooManyRequests, "rate_limited", nil)
				return
			}
		}
		next.ServeHTTP(w, r.WithContext(tenant.With(r.Context(), t)))
	})
}

func clientIP(r *http.Request) string {
	ip, _, err := net.SplitHostPort(r.RemoteAddr)
	if err != nil {
		return r.RemoteAddr
	}
	return ip
}

// allowAttempt limits requests from addresses that keep sending wrong keys.
func (a *IngestAuth) allowAttempt(r *http.Request) bool {
	a.mu.Lock()
	defer a.mu.Unlock()
	l, ok := a.failures[clientIP(r)]
	return !ok || l.Tokens() >= 1
}

func (a *IngestAuth) failed(r *http.Request) {
	a.mu.Lock()
	defer a.mu.Unlock()
	ip := clientIP(r)
	l, ok := a.failures[ip]
	if !ok {
		l = rate.NewLimiter(rate.Every(6*time.Second), 10) // 10 wrong keys, then one every 6 s
		a.failures[ip] = l
	}
	l.Allow()
}

// verify asks the api once and caches the answer for cacheTTL.
func (a *IngestAuth) verify(ctx context.Context, key string) (tenant.ID, string, error) {
	if _, _, err := ingestkey.Parse(key); err != nil {
		return tenant.ID{}, "", err
	}
	h := ingestkey.Hash(key)
	now := a.now()
	a.mu.Lock()
	c, ok := a.cache[h]
	a.mu.Unlock()
	if ok && now.Before(c.expires) {
		return c.tenant, c.keyID, nil
	}
	body, _ := json.Marshal(map[string]string{"key": key}) // plain value
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, a.apiURL+"/internal/ingest-keys/verify", bytes.NewReader(body))
	if err != nil {
		return tenant.ID{}, "", err
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Authorization", "Bearer "+a.signer.SignService("segmentation"))
	resp, err := a.http.Do(req)
	if err != nil {
		return tenant.ID{}, "", err
	}
	defer func() { _ = resp.Body.Close() }()
	if resp.StatusCode != http.StatusOK {
		return tenant.ID{}, "", ingestkey.ErrMalformed
	}
	var out struct {
		KeyID string `json:"key_id"`
		Token string `json:"token"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&out); err != nil {
		return tenant.ID{}, "", err
	}
	t, _, err := a.signer.Verify(out.Token)
	if err != nil {
		return tenant.ID{}, "", err
	}
	a.mu.Lock()
	a.cache[h] = cachedKey{tenant: t, keyID: out.KeyID, expires: now.Add(a.cacheTTL)}
	a.mu.Unlock()
	return t, out.KeyID, nil
}
