// Package mockprovider imitates an SMS/email provider: latency, 5xx, 429 with Retry-After, timeouts,
// invalid recipients and bad credentials at configured rates, idempotent sends, and signed delivery,
// open and click callbacks (FEATURES.md, F13). Tests choose a fault with the X-Mock-Fault header.
package mockprovider

import (
	"bytes"
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"math/rand/v2"
	"net/http"
	"strconv"
	"sync"
	"time"

	"github.com/google/uuid"
	"github.com/prometheus/client_golang/prometheus"

	"github.com/ahmethakanbesel/smart-campaign-composer/internal/platform/httpx"
	"github.com/ahmethakanbesel/smart-campaign-composer/internal/platform/run"
)

// Faults selectable with X-Mock-Fault.
const (
	FaultError            = "error"
	FaultRateLimit        = "rate_limit"
	FaultTimeout          = "timeout"
	FaultAuth             = "auth"
	FaultInvalidRecipient = "invalid_recipient"
	FaultNone             = "none"
)

type event struct {
	EventID           string    `json:"event_id"`
	ProviderMessageID string    `json:"provider_message_id"`
	Ref               string    `json:"ref"`
	Status            string    `json:"status"`
	At                time.Time `json:"at"`
	due               time.Time
}

// Provider is the mock.
type Provider struct {
	cfg  *Config
	now  func() time.Time
	http *http.Client

	faults *prometheus.CounterVec

	mu      sync.Mutex
	rng     *rand.Rand
	sent    map[string]string // idempotency key → provider message id
	pending []event
}

// NewProvider returns the mock.
func NewProvider(cfg *Config, now func() time.Time) *Provider {
	seed := uint64(cfg.RandomSeed) //nolint:gosec // any value is a fine seed
	if seed == 0 {
		seed = uint64(now().UnixNano()) //nolint:gosec // random seed
	}
	return &Provider{cfg: cfg, now: now, http: &http.Client{Timeout: 5 * time.Second},
		rng: rand.New(rand.NewPCG(seed, seed>>1)), sent: map[string]string{}} //nolint:gosec // simulation
}

func (p *Provider) chance(rate float64) bool {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.rng.Float64() < rate
}

func (p *Provider) between(lo, hi time.Duration) time.Duration {
	if hi <= lo {
		return lo
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	return lo + time.Duration(p.rng.Int64N(int64(hi-lo)))
}

// Handler serves POST /v1/messages.
func (p *Provider) Handler() http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("POST /v1/messages", p.send)
	return mux
}

type sendRequest struct {
	Channel string `json:"channel"`
	To      string `json:"to"`
	Ref     string `json:"ref"`
	Variant string `json:"variant"`
}

func (p *Provider) send(w http.ResponseWriter, r *http.Request) {
	fault := r.Header.Get("X-Mock-Fault")
	if fault == "" {
		switch {
		case p.chance(p.cfg.AuthFailureRate):
			fault = FaultAuth
		case p.chance(p.cfg.TimeoutRate):
			fault = FaultTimeout
		case p.chance(p.cfg.RateLimitRate):
			fault = FaultRateLimit
		case p.chance(p.cfg.ErrorRate):
			fault = FaultError
		case p.chance(p.cfg.InvalidRecipientRate):
			fault = FaultInvalidRecipient
		}
	}
	if r.Header.Get("Authorization") != "Bearer "+p.cfg.APIKey {
		fault = FaultAuth
	}
	if fault != "" && fault != FaultNone && p.faults != nil {
		p.faults.WithLabelValues(fault).Inc()
	}
	select {
	case <-time.After(p.between(p.cfg.LatencyMin, p.cfg.LatencyMax)):
	case <-r.Context().Done():
		return
	}
	switch fault {
	case FaultAuth:
		httpx.WriteError(w, http.StatusUnauthorized, "invalid_credentials", nil)
		return
	case FaultTimeout:
		select { // longer than any sensible client timeout
		case <-time.After(time.Minute):
		case <-r.Context().Done():
		}
		return
	case FaultRateLimit:
		w.Header().Set("Retry-After", strconv.FormatFloat(p.cfg.RetryAfter.Seconds(), 'f', -1, 64))
		httpx.WriteError(w, http.StatusTooManyRequests, "rate_limited", nil)
		return
	case FaultError:
		httpx.WriteError(w, http.StatusServiceUnavailable, "unavailable", nil)
		return
	}
	var req sendRequest
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<20)).Decode(&req); err != nil || req.To == "" || req.Ref == "" {
		httpx.WriteError(w, http.StatusBadRequest, "invalid_request", nil)
		return
	}
	if fault == FaultInvalidRecipient {
		httpx.WriteError(w, http.StatusBadRequest, "invalid_recipient", nil)
		return
	}
	key := r.Header.Get("Idempotency-Key")
	p.mu.Lock()
	id, repeat := p.sent[key]
	if !repeat {
		id = uuid.NewString()
		if key != "" {
			p.sent[key] = id
		}
	}
	p.mu.Unlock()
	if !repeat {
		p.schedule(req, id)
	}
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(http.StatusAccepted)
	_ = json.NewEncoder(w).Encode(map[string]any{"id": id, "repeat": repeat})
}

// schedule plans delivery and engagement events. Variant A is the baseline; others do better or
// worse by MOCK_VARIANT_SKEW so the A/B comparison has something to show.
func (p *Provider) schedule(req sendRequest, id string) {
	now := p.now()
	skew := 1.0
	if req.Variant != "" && req.Variant != "A" {
		skew = 1 + p.cfg.VariantSkew
	}
	at := now.Add(p.between(0, p.cfg.DeliveryDelayMax))
	add := func(status string, at time.Time) {
		p.mu.Lock()
		defer p.mu.Unlock()
		p.pending = append(p.pending, event{EventID: uuid.NewString(), ProviderMessageID: id, Ref: req.Ref, Status: status, At: at, due: at})
	}
	if !p.chance(p.cfg.DeliveredRate) {
		add("undelivered", at)
		return
	}
	add("delivered", at)
	if req.Channel == "sms" { // no opens for SMS; links can still be clicked
		if p.chance(p.cfg.StopRate) {
			add("opted_out", at.Add(p.between(time.Second, 2*p.cfg.DeliveryDelayMax+time.Second)))
		}
		if p.chance(p.cfg.ClickRate * skew) {
			add("clicked", at.Add(p.between(time.Second, 2*p.cfg.DeliveryDelayMax+time.Second)))
		}
		return
	}
	if p.chance(p.cfg.OpenRate * skew) {
		opened := at.Add(p.between(time.Second, 2*p.cfg.DeliveryDelayMax+time.Second))
		add("opened", opened)
		if p.chance(p.cfg.ClickRate / max(p.cfg.OpenRate, 0.01) * skew) {
			add("clicked", opened.Add(p.between(time.Second, 5*time.Second)))
		}
	}
}

// Run sends due callbacks in batches until ctx ends. Failed batches are sent again later.
func (p *Provider) Run(ctx context.Context) error {
	t := time.NewTicker(500 * time.Millisecond)
	defer t.Stop()
	for {
		select {
		case <-ctx.Done():
			return nil
		case <-t.C:
		}
		now := p.now()
		p.mu.Lock()
		var due, later []event
		for _, e := range p.pending {
			if !e.due.After(now) && len(due) < 500 {
				due = append(due, e)
			} else {
				later = append(later, e)
			}
		}
		p.pending = later
		p.mu.Unlock()
		if len(due) == 0 {
			continue
		}
		if err := p.post(ctx, due); err != nil {
			p.mu.Lock()
			for i := range due {
				due[i].due = now.Add(5 * time.Second)
			}
			p.pending = append(p.pending, due...)
			p.mu.Unlock()
		}
	}
}

func (p *Provider) post(ctx context.Context, events []event) error {
	body, _ := json.Marshal(map[string]any{"events": events}) // plain values
	ts := strconv.FormatInt(p.now().Unix(), 10)
	mac := hmac.New(sha256.New, []byte(p.cfg.CallbackSigningKey))
	mac.Write([]byte(ts + "."))
	mac.Write(body)
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, p.cfg.CallbackURL, bytes.NewReader(body))
	if err != nil {
		return err
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("SCC-Signature", "t="+ts+",v1="+hex.EncodeToString(mac.Sum(nil)))
	resp, err := p.http.Do(req)
	if err != nil {
		return err
	}
	_ = resp.Body.Close()
	if resp.StatusCode >= 300 {
		return &httpError{status: resp.StatusCode}
	}
	return nil
}

type httpError struct{ status int }

func (e *httpError) Error() string { return "callback failed: " + strconv.Itoa(e.status) }

// New builds the service's components.
func New(_ context.Context, cfg *Config, env run.Env) ([]run.Component, error) {
	p := NewProvider(cfg, time.Now)
	p.faults = prometheus.NewCounterVec(prometheus.CounterOpts{Name: "scc_mock_faults_injected_total", Help: "Faults the mock provider injected."}, []string{"fault"})
	env.Registry.MustRegister(p.faults)
	srv := httpx.NewServer(cfg.HTTPAddr, httpx.Instrument(env.Registry, p.Handler()), cfg.Server)
	srv.WriteTimeout = 0 // the timeout fault holds requests
	return []run.Component{
		func(ctx context.Context) error { return httpx.Serve(ctx, srv, cfg.ShutdownTimeout) },
		p.Run,
	}, nil
}
