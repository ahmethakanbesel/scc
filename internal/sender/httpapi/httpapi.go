// Package httpapi serves the sender contract (contracts/sender.yaml) and the signed provider
// callbacks.
package httpapi

import (
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/prometheus/client_golang/prometheus"

	api "github.com/ahmethakanbesel/smart-campaign-composer/internal/gen/senderapi"
	"github.com/ahmethakanbesel/smart-campaign-composer/internal/platform/breaker"
	"github.com/ahmethakanbesel/smart-campaign-composer/internal/platform/httpx"
	"github.com/ahmethakanbesel/smart-campaign-composer/internal/platform/tenant"
	"github.com/ahmethakanbesel/smart-campaign-composer/internal/sender/delivery"
	"github.com/ahmethakanbesel/smart-campaign-composer/internal/sender/dispatch"
	"github.com/ahmethakanbesel/smart-campaign-composer/internal/sender/pgstore"
)

var _ api.StrictServerInterface = (*Server)(nil)

// Options configure the server.
type Options struct {
	CallbackKey     string
	CallbackMaxAge  time.Duration
	CallbackMaxBody int64
	Channels        []string
}

// Server implements the sender API.
type Server struct {
	store        *pgstore.Store
	breakers     *breaker.Set
	refs         *delivery.RefSigner
	opts         Options
	now          func() time.Time
	log          *slog.Logger
	rejected     *prometheus.CounterVec
	events       *prometheus.CounterVec
	unsubscribes *prometheus.CounterVec
}

// New returns the server.
func New(store *pgstore.Store, breakers *breaker.Set, refs *delivery.RefSigner, opts Options, now func() time.Time, log *slog.Logger, reg prometheus.Registerer) *Server {
	s := &Server{
		store: store, breakers: breakers, refs: refs, opts: opts, now: now, log: log,
		rejected: prometheus.NewCounterVec(prometheus.CounterOpts{Name: "scc_callbacks_rejected_total", Help: "Provider callbacks rejected."}, []string{"reason"}),
		events:   prometheus.NewCounterVec(prometheus.CounterOpts{Name: "scc_delivery_callbacks_total", Help: "Provider delivery events applied."}, []string{"status"}),
		unsubscribes: prometheus.NewCounterVec(prometheus.CounterOpts{Name: "scc_unsubscribes_total", Help: "Opt-outs recorded as suppressions."},
			[]string{"channel", "source"}),
	}
	reg.MustRegister(s.rejected, s.events, s.unsubscribes)
	return s
}

// Handler returns the HTTP handler: callbacks are checked by signature, everything else by the
// internal token.
func (s *Server) Handler(verifier httpx.TokenVerifier) http.Handler {
	strict := api.NewStrictHandlerWithOptions(s, nil, api.StrictHTTPServerOptions{
		RequestErrorHandlerFunc: func(w http.ResponseWriter, _ *http.Request, err error) {
			httpx.WriteError(w, http.StatusBadRequest, "invalid_request", map[string]any{"detail": err.Error()})
		},
		ResponseErrorHandlerFunc: s.writeError,
	})
	generated := api.HandlerWithOptions(strict, api.StdHTTPServerOptions{})
	mux := http.NewServeMux()
	mux.HandleFunc("POST /callbacks", s.callbacks)
	mux.Handle("/", httpx.Chain(generated, httpx.RequireTenant(verifier)))
	return mux
}

func (s *Server) writeError(w http.ResponseWriter, r *http.Request, err error) {
	var statusErr *dispatch.StatusError
	switch {
	case errors.Is(err, dispatch.ErrNotFound):
		httpx.WriteError(w, http.StatusNotFound, "not_found", nil)
	case errors.As(err, &statusErr):
		httpx.WriteError(w, http.StatusConflict, "invalid_status", map[string]any{"action": statusErr.Action, "status": statusErr.Status})
	case errors.Is(err, dispatch.ErrVersion):
		httpx.WriteError(w, http.StatusConflict, "version_conflict", nil)
	case errors.Is(err, breaker.ErrNoStore):
		httpx.WriteError(w, http.StatusServiceUnavailable, "breaker_store_unavailable", nil)
	default:
		s.log.ErrorContext(r.Context(), "request failed", "path", r.URL.Path, "error", err)
		httpx.WriteError(w, http.StatusInternalServerError, "internal", nil)
	}
}

// CreateDispatch accepts an approved campaign; repeating it returns the same dispatch.
func (s *Server) CreateDispatch(ctx context.Context, req api.CreateDispatchRequestObject) (api.CreateDispatchResponseObject, error) {
	t, err := tenant.From(ctx)
	if err != nil {
		return nil, err
	}
	b := req.Body
	id, err := uuid.NewV7()
	if err != nil {
		return nil, err
	}
	segment, err := json.Marshal(b.Segment)
	if err != nil {
		return nil, err
	}
	st := dispatch.State{
		ID: id, CampaignID: b.CampaignId, Name: b.Name, Status: dispatch.Scheduled, Segment: segment,
		CampaignVars: b.CampaignVars, Pieces: map[string]map[string]string{}, Languages: b.Languages,
		FallbackLanguage: b.FallbackLanguage, Timezone: b.Timezone, SendAt: b.SendAt.UTC(),
	}
	for _, ch := range b.Channels {
		st.Channels = append(st.Channels, string(ch))
	}
	st.ChannelMode = dispatch.ModeAll
	if b.ChannelMode != nil && *b.ChannelMode == api.FirstAvailable {
		st.ChannelMode = dispatch.ModeFirstAvailable
	}
	for _, v := range b.Variants {
		st.Variants = append(st.Variants, dispatch.Variant{Key: v.Key, Weight: v.Weight})
	}
	for _, p := range b.Pieces {
		st.Pieces[dispatch.PieceKey(string(p.Channel), p.Language, p.Variant)] = p.Fields
	}
	if b.QuietHoursStart != nil && b.QuietHoursEnd != nil {
		st.QuietStart, st.QuietEnd = *b.QuietHoursStart, *b.QuietHoursEnd
	}
	if st.SendAt.Before(s.now()) {
		st.SendAt = s.now().UTC()
	}
	d, err := s.store.Create(ctx, t, dispatch.FromState(st))
	if err != nil {
		return nil, err
	}
	out, err := s.toDispatch(ctx, t, d)
	if err != nil {
		return nil, err
	}
	return api.CreateDispatch200JSONResponse(out), nil
}

// GetDispatch returns a dispatch with its live numbers.
func (s *Server) GetDispatch(ctx context.Context, req api.GetDispatchRequestObject) (api.GetDispatchResponseObject, error) {
	t, err := tenant.From(ctx)
	if err != nil {
		return nil, err
	}
	d, err := s.store.Get(ctx, t, req.DispatchId)
	if err != nil {
		return nil, err
	}
	out, err := s.toDispatch(ctx, t, d)
	if err != nil {
		return nil, err
	}
	return api.GetDispatch200JSONResponse(out), nil
}

// ControlDispatch pauses, resumes or cancels.
func (s *Server) ControlDispatch(ctx context.Context, req api.ControlDispatchRequestObject) (api.ControlDispatchResponseObject, error) {
	t, err := tenant.From(ctx)
	if err != nil {
		return nil, err
	}
	now := s.now()
	action := string(req.Action)
	d, err := s.store.Control(ctx, t, req.DispatchId, func(d *dispatch.Dispatch) error {
		switch action {
		case "pause":
			return d.Pause("user", now)
		case "resume":
			return d.Resume(now)
		default:
			return d.Cancel(now)
		}
	}, action)
	if err != nil {
		return nil, err
	}
	out, err := s.toDispatch(ctx, t, d)
	if err != nil {
		return nil, err
	}
	return api.ControlDispatch200JSONResponse(out), nil
}

// ListMessages lists messages, for example the failed ones.
func (s *Server) ListMessages(ctx context.Context, req api.ListMessagesRequestObject) (api.ListMessagesResponseObject, error) {
	t, err := tenant.From(ctx)
	if err != nil {
		return nil, err
	}
	var statuses []string
	if req.Params.Status != nil {
		for _, st := range *req.Params.Status {
			statuses = append(statuses, string(st))
		}
	}
	after := uuid.Nil
	if req.Params.After != nil {
		after = *req.Params.After
	}
	limit := 100
	if req.Params.Limit != nil {
		limit = *req.Params.Limit
	}
	rows, err := s.store.Messages(ctx, t, req.DispatchId, statuses, after, limit)
	if err != nil {
		return nil, err
	}
	out := api.ListMessages200JSONResponse{Messages: make([]api.Message, 0, len(rows))}
	for _, m := range rows {
		am := api.Message{Id: m.ID, CustomerId: m.CustomerID, Channel: m.Channel, Language: m.Language, Variant: m.Variant,
			Status: api.MessageStatus(m.Status), Attempts: m.Attempts, UpdatedAt: m.UpdatedAt}
		if m.SkipReason != "" {
			r := m.SkipReason
			am.SkipReason = &r
		}
		if m.LastError != "" {
			e := m.LastError
			am.LastError = &e
		}
		out.Messages = append(out.Messages, am)
	}
	return out, nil
}

// RetryMessages queues failed messages again.
func (s *Server) RetryMessages(ctx context.Context, req api.RetryMessagesRequestObject) (api.RetryMessagesResponseObject, error) {
	t, err := tenant.From(ctx)
	if err != nil {
		return nil, err
	}
	n, err := s.store.Retry(ctx, t, req.DispatchId, req.Body.MessageIds)
	if err != nil {
		return nil, err
	}
	return api.RetryMessages200JSONResponse{Queued: n}, nil
}

// Suppress records opt-outs.
func (s *Server) Suppress(ctx context.Context, req api.SuppressRequestObject) (api.SuppressResponseObject, error) {
	t, err := tenant.From(ctx)
	if err != nil {
		return nil, err
	}
	for _, sp := range req.Body.Suppressions {
		added, err := s.store.Suppress(ctx, t, sp.CustomerId, string(sp.Channel), sp.Reason)
		if err != nil {
			return nil, err
		}
		if added {
			s.unsubscribes.WithLabelValues(string(sp.Channel), sp.Reason).Inc()
		}
	}
	return api.Suppress200JSONResponse{Stored: len(req.Body.Suppressions)}, nil
}

// ListBreakers shows the circuit breakers.
func (s *Server) ListBreakers(ctx context.Context, _ api.ListBreakersRequestObject) (api.ListBreakersResponseObject, error) {
	out := api.ListBreakers200JSONResponse{Breakers: []api.Breaker{}}
	for _, b := range s.breakers.States(ctx) {
		out.Breakers = append(out.Breakers, toBreaker(b))
	}
	return out, nil
}

// SetBreaker forces a breaker open or closed, or back to automatic.
func (s *Server) SetBreaker(ctx context.Context, req api.SetBreakerRequestObject) (api.SetBreakerResponseObject, error) {
	if err := s.breakers.SetMode(ctx, string(req.Channel), string(req.Body.Mode)); err != nil {
		return nil, err
	}
	for _, b := range s.breakers.States(ctx) {
		if b.Name == string(req.Channel) {
			return api.SetBreaker200JSONResponse(toBreaker(b)), nil
		}
	}
	return nil, dispatch.ErrNotFound
}

func toBreaker(b breaker.State) api.Breaker {
	out := api.Breaker{Channel: b.Name, State: api.BreakerState(b.State), Mode: api.BreakerMode(b.Mode)}
	if !b.OpenUntil.IsZero() {
		u := b.OpenUntil
		out.OpenUntil = &u
	}
	return out
}

// ProviderCallback is served by callbacks, which needs the raw body for the signature.
func (s *Server) ProviderCallback(context.Context, api.ProviderCallbackRequestObject) (api.ProviderCallbackResponseObject, error) {
	return nil, errors.New("handled by the raw callback handler")
}

// callbacks verifies SCC-Signature (t=<unix>,v1=<hex hmac of "t.body">), rejects old signatures, and
// applies each event once (DECISIONS.md, 34).
func (s *Server) callbacks(w http.ResponseWriter, r *http.Request) {
	body, err := io.ReadAll(http.MaxBytesReader(w, r.Body, s.opts.CallbackMaxBody))
	if err != nil {
		s.rejected.WithLabelValues("too_large").Inc()
		httpx.WriteError(w, http.StatusRequestEntityTooLarge, "too_large", nil)
		return
	}
	if reason := s.verify(r.Header.Get("SCC-Signature"), body); reason != "" {
		s.rejected.WithLabelValues(reason).Inc()
		httpx.WriteError(w, http.StatusUnauthorized, reason, nil)
		return
	}
	var batch api.CallbackBatch
	if err := json.Unmarshal(body, &batch); err != nil {
		httpx.WriteError(w, http.StatusBadRequest, "invalid_request", nil)
		return
	}
	stored := 0
	for _, e := range batch.Events {
		tenantID, msgID, _, err := s.refs.Parse(e.Ref)
		if err != nil {
			s.rejected.WithLabelValues("unknown_message").Inc()
			continue // answered 200 so the provider stops retrying it
		}
		ctx := tenant.With(r.Context(), tenant.Trusted(tenantID))
		applied, err := s.store.ApplyCallback(ctx, tenant.Trusted(tenantID), pgstore.Callback{EventID: e.EventId, MessageID: msgID, Status: string(e.Status), At: e.At})
		switch {
		case err != nil:
			s.log.WarnContext(ctx, "callback not stored", "error", err)
			s.rejected.WithLabelValues("unknown_message").Inc()
		case applied:
			stored++
			s.events.WithLabelValues(string(e.Status)).Inc()
			if e.Status == "opted_out" {
				s.unsubscribes.WithLabelValues("sms", "sms_keyword").Inc()
			}
		default:
			s.rejected.WithLabelValues("stale_status").Inc()
		}
	}
	w.Header().Set("Content-Type", "application/json")
	_, _ = w.Write([]byte(`{"stored":` + strconv.Itoa(stored) + `}`))
}

func (s *Server) verify(header string, body []byte) string {
	var ts, sig string
	for _, part := range strings.Split(header, ",") {
		k, v, _ := strings.Cut(strings.TrimSpace(part), "=")
		switch k {
		case "t":
			ts = v
		case "v1":
			sig = v
		}
	}
	unix, err := strconv.ParseInt(ts, 10, 64)
	if err != nil || sig == "" {
		return "bad_signature"
	}
	mac := hmac.New(sha256.New, []byte(s.opts.CallbackKey))
	mac.Write([]byte(ts + "."))
	mac.Write(body)
	want := hex.EncodeToString(mac.Sum(nil))
	if !hmac.Equal([]byte(sig), []byte(want)) {
		return "bad_signature"
	}
	if age := s.now().Sub(time.Unix(unix, 0)); age > s.opts.CallbackMaxAge || age < -s.opts.CallbackMaxAge {
		return "too_old"
	}
	return ""
}

func (s *Server) toDispatch(ctx context.Context, t tenant.ID, d *dispatch.Dispatch) (api.Dispatch, error) {
	st := d.State
	stats, err := s.store.Stats(ctx, t, st.ID, 10*time.Minute)
	if err != nil {
		return api.Dispatch{}, err
	}
	out := api.Dispatch{
		Id: st.ID, CampaignId: st.CampaignID, Status: api.DispatchStatus(st.Status), SendAt: st.SendAt, Members: st.Members,
		Counts: []api.Count{}, Engagement: []api.Engagement{}, Throughput: []api.Point{}, Waiting: stats.Waiting,
		CreatedAt: st.CreatedAt, UpdatedAt: st.UpdatedAt, CompletedAt: st.CompletedAt,
	}
	if out.Members == nil {
		out.Members = map[string]int64{}
	}
	if st.PauseReason != "" {
		r := st.PauseReason
		out.PauseReason = &r
	}
	for _, c := range stats.Counts {
		ac := api.Count{Channel: c.Channel, Variant: c.Variant, Language: c.Language, Status: api.MessageStatus(c.Status), Count: c.Count}
		if c.SkipReason != "" {
			r := c.SkipReason
			ac.SkipReason = &r
		}
		out.Counts = append(out.Counts, ac)
	}
	for _, e := range stats.Engagement {
		out.Engagement = append(out.Engagement, api.Engagement{Channel: e.Channel, Variant: e.Variant, Delivered: e.Delivered, Opened: e.Opened, Clicked: e.Clicked})
	}
	for _, p := range stats.Throughput {
		out.Throughput = append(out.Throughput, api.Point{At: p.At, Channel: p.Channel, Sent: p.Sent})
	}
	return out, nil
}
