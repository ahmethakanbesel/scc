package public

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"io"
	"log/slog"
	"net/http"
	"strconv"
	"time"

	"github.com/google/uuid"
	"github.com/prometheus/client_golang/prometheus"

	"github.com/ahmethakanbesel/smart-campaign-composer/internal/domain/campaign"
	"github.com/ahmethakanbesel/smart-campaign-composer/internal/platform/httpx"
	"github.com/ahmethakanbesel/smart-campaign-composer/internal/platform/tenant"
	repository "github.com/ahmethakanbesel/smart-campaign-composer/internal/repository/idempotency"
)

// IdempotencyStore keeps Idempotency-Key records.
type IdempotencyStore interface {
	Begin(ctx context.Context, t tenant.ID, key string, user uuid.UUID, route, hash string, now time.Time, ttl time.Duration) (*repository.Recorded, error)
	Finish(ctx context.Context, t tenant.ID, key string, status int, body []byte) error
	Release(ctx context.Context, t tenant.ID, key string) error
}

// Idempotency makes state-changing tenant requests that carry an Idempotency-Key safe to repeat
// (DECISIONS.md, 17): the first response is stored and replayed; the same key with a different
// request is refused; a key whose first request is still running gets 409. Server errors aren't
// stored, so the client can retry. Streams aren't covered.
type Idempotency struct {
	store   IdempotencyStore
	ttl     time.Duration
	now     func() time.Time
	log     *slog.Logger
	replays *prometheus.CounterVec
}

// NewIdempotency returns the middleware.
func NewIdempotency(store IdempotencyStore, ttl time.Duration, now func() time.Time, log *slog.Logger, reg prometheus.Registerer) *Idempotency {
	i := &Idempotency{store: store, ttl: ttl, now: now, log: log,
		replays: prometheus.NewCounterVec(prometheus.CounterOpts{Name: "scc_idempotency_replays_total", Help: "Responses replayed for a repeated Idempotency-Key."}, []string{"route"})}
	reg.MustRegister(i.replays)
	return i
}

type recorder struct {
	http.ResponseWriter
	status int
	body   bytes.Buffer
}

func (r *recorder) WriteHeader(code int) { r.status = code; r.ResponseWriter.WriteHeader(code) }
func (r *recorder) Write(b []byte) (int, error) {
	if r.status == 0 {
		r.status = http.StatusOK
	}
	r.body.Write(b)
	return r.ResponseWriter.Write(b)
}

// Wrap applies the middleware. It runs after the tenant middleware.
func (i *Idempotency) Wrap(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		key := r.Header.Get("Idempotency-Key")
		t, terr := tenant.From(r.Context())
		actor, aok := r.Context().Value(actorKey).(campaign.Actor)
		if key == "" || terr != nil || !aok || r.Method == http.MethodGet || len(key) > 128 {
			next.ServeHTTP(w, r)
			return
		}
		body, err := io.ReadAll(http.MaxBytesReader(w, r.Body, 1<<20))
		if err != nil {
			httpx.WriteError(w, http.StatusRequestEntityTooLarge, "too_large", nil)
			return
		}
		r.Body = io.NopCloser(bytes.NewReader(body))
		route := r.Method + " " + r.URL.Path
		sum := sha256.Sum256(append([]byte(route+"\n"), body...))
		hash := hex.EncodeToString(sum[:])

		prev, err := i.store.Begin(r.Context(), t, key, actor.UserID, route, hash, i.now(), i.ttl)
		if err != nil {
			i.log.ErrorContext(r.Context(), "idempotency record not read", "error", err)
			httpx.WriteError(w, http.StatusInternalServerError, "internal", nil)
			return
		}
		switch {
		case prev == nil:
		case prev.RequestHash != hash:
			httpx.WriteError(w, http.StatusUnprocessableEntity, "idempotency_key_reused", nil)
			return
		case prev.Status == 0:
			httpx.WriteError(w, http.StatusConflict, "idempotency_in_progress", nil)
			return
		default:
			i.replays.WithLabelValues(r.Method).Inc()
			w.Header().Set("Content-Type", "application/json")
			w.Header().Set("Idempotent-Replayed", "true")
			w.WriteHeader(prev.Status)
			_, _ = w.Write(prev.Response)
			return
		}

		rec := &recorder{ResponseWriter: w}
		next.ServeHTTP(rec, r)
		ctx := context.WithoutCancel(r.Context())
		if rec.status >= 500 || rec.status == 0 {
			if err := i.store.Release(ctx, t, key); err != nil {
				i.log.ErrorContext(ctx, "idempotency record not released", "error", err)
			}
			return
		}
		if err := i.store.Finish(ctx, t, key, rec.status, rec.body.Bytes()); err != nil {
			i.log.ErrorContext(ctx, "idempotency record not stored", "status", strconv.Itoa(rec.status), "error", err)
		}
	})
}
