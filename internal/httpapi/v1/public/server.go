// Package public serves the browser API (contracts/api.yaml): sessions, tenant resolution, the
// generated strict server, and the content generation stream.
package public

import (
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"net/http"
	"strings"
	"time"

	"github.com/ahmethakanbesel/smart-campaign-composer/internal/client/segmentation"
	"github.com/ahmethakanbesel/smart-campaign-composer/internal/client/sender"
	"github.com/ahmethakanbesel/smart-campaign-composer/internal/domain/auth"
	"github.com/ahmethakanbesel/smart-campaign-composer/internal/domain/campaign"
	"github.com/ahmethakanbesel/smart-campaign-composer/internal/domain/composer"
	"github.com/ahmethakanbesel/smart-campaign-composer/internal/domain/ingestkey"
	"github.com/ahmethakanbesel/smart-campaign-composer/internal/domain/settings"
	api "github.com/ahmethakanbesel/smart-campaign-composer/internal/gen/publicapi"
	"github.com/ahmethakanbesel/smart-campaign-composer/internal/platform/httpx"
	"github.com/ahmethakanbesel/smart-campaign-composer/internal/platform/tenant"
)

var _ api.StrictServerInterface = (*Server)(nil)

// CookieName is the session cookie.
const CookieName = "scc_session"

// Segmentation is what the API needs from the segmentation service.
type Segmentation interface {
	Catalog(ctx context.Context) (composer.Catalog, error)
	Preview(ctx context.Context, rule json.RawMessage) (segmentation.Reach, []composer.Problem, error)
}

// Options configure the server.
type Options struct {
	CookieSecure  bool
	AllowScenario bool // honour X-Mock-Scenario (dev and test only)
}

// Server implements the API.
//
// Each area's use cases come in their own handler set (AuthHandlers, CampaignHandlers,
// SettingsHandlers, KeyHandlers), built next to that area's handlers, so a file imports one area's
// use cases. The sets are embedded: handlers reach s.campaigns, s.members and so on directly.
type Server struct {
	AuthHandlers
	CampaignHandlers
	SettingsHandlers
	KeyHandlers
	seg      Segmentation
	sender   Sender
	idem     *Idempotency
	metrics  *Metrics
	opts     Options
	log      *slog.Logger
	examples examples
}

// Handlers are the per-area handler sets of the server.
type Handlers struct {
	Auth      AuthHandlers
	Campaigns CampaignHandlers
	Settings  SettingsHandlers
	Keys      KeyHandlers
}

// New returns the server.
func New(h Handlers, seg Segmentation, sender Sender, idem *Idempotency, metrics *Metrics, opts Options, log *slog.Logger) *Server {
	return &Server{
		AuthHandlers: h.Auth, CampaignHandlers: h.Campaigns, SettingsHandlers: h.Settings, KeyHandlers: h.Keys,
		seg: seg, sender: sender, idem: idem, metrics: metrics, opts: opts, log: log,
	}
}

// Handler returns the HTTP handler.
func (s *Server) Handler() http.Handler {
	strict := api.NewStrictHandlerWithOptions(s, nil, api.StrictHTTPServerOptions{
		RequestErrorHandlerFunc: func(w http.ResponseWriter, _ *http.Request, err error) {
			httpx.WriteError(w, http.StatusBadRequest, "invalid_request", map[string]any{"detail": err.Error()})
		},
		ResponseErrorHandlerFunc: s.writeError,
	})
	mux := http.NewServeMux()
	h := api.HandlerWithOptions(strict, api.StdHTTPServerOptions{
		BaseURL:    "/api",
		BaseRouter: mux,
		ErrorHandlerFunc: func(w http.ResponseWriter, _ *http.Request, err error) {
			httpx.WriteError(w, http.StatusBadRequest, "invalid_request", map[string]any{"detail": err.Error()})
		},
	})
	return httpx.Chain(h, s.session, s.tenant, s.idem.Wrap)
}

// writeError maps domain errors to responses; anything else is a 500 and logged once, here.
func (s *Server) writeError(w http.ResponseWriter, r *http.Request, err error) {
	var statusErr *campaign.StatusError
	var invalidSettings *settings.InvalidError
	var senderErr *sender.StatusError
	var handoverFailed *handoverFailedError
	switch {
	case errors.Is(err, auth.ErrNoSession):
		httpx.WriteError(w, http.StatusUnauthorized, "unauthenticated", nil)
	case errors.Is(err, campaign.ErrNotAllowed), errors.Is(err, settings.ErrNotAllowed), errors.Is(err, ingestkey.ErrNotAllowed), errors.Is(err, auth.ErrNotAllowed):
		httpx.WriteError(w, http.StatusForbidden, "forbidden", nil)
	case errors.Is(err, campaign.ErrNotFound), errors.Is(err, campaign.ErrUnknownPiece), errors.Is(err, ingestkey.ErrNotFound), errors.Is(err, auth.ErrNotFound):
		httpx.WriteError(w, http.StatusNotFound, "not_found", nil)
	case errors.Is(err, auth.ErrLastAdmin):
		httpx.WriteError(w, http.StatusConflict, "last_admin", nil)
	case errors.Is(err, auth.ErrSelf):
		httpx.WriteError(w, http.StatusConflict, "own_admin_rights", nil)
	case errors.Is(err, auth.ErrExists):
		httpx.WriteError(w, http.StatusConflict, "already_member", nil)
	case errors.Is(err, auth.ErrInvalid):
		httpx.WriteError(w, http.StatusUnprocessableEntity, "member_invalid", nil)
	case errors.Is(err, campaign.ErrVersion), errors.Is(err, settings.ErrVersion):
		entity := "campaign"
		if errors.Is(err, settings.ErrVersion) {
			entity = "settings"
		}
		s.metrics.conflicts.WithLabelValues(entity).Inc()
		httpx.WriteError(w, http.StatusConflict, "version_conflict", nil)
	case errors.Is(err, campaign.ErrNoPlan):
		httpx.WriteError(w, http.StatusConflict, "no_plan", nil)
	case errors.As(err, &statusErr):
		httpx.WriteError(w, http.StatusConflict, "invalid_status", map[string]any{"action": statusErr.Action, "status": statusErr.Status})
	case errors.As(err, &invalidSettings):
		httpx.WriteError(w, http.StatusUnprocessableEntity, "settings_invalid", map[string]any{"codes": invalidSettings.Codes})
	case errors.Is(err, errNotLaunched):
		httpx.WriteError(w, http.StatusConflict, "not_launched", nil)
	case errors.Is(err, errHandingOver):
		httpx.WriteError(w, http.StatusConflict, "handing_over", nil)
	case errors.As(err, &handoverFailed):
		httpx.WriteError(w, http.StatusConflict, "handover_failed", map[string]any{"reason": handoverFailed.code})
	case errors.As(err, &senderErr):
		httpx.WriteError(w, senderErr.Status, senderErr.Code, nil)
	case errors.Is(err, composer.ErrUnavailable):
		httpx.WriteError(w, http.StatusServiceUnavailable, "llm_unavailable", nil)
	case errors.Is(err, context.DeadlineExceeded):
		httpx.WriteError(w, http.StatusGatewayTimeout, "upstream_timeout", nil)
	default:
		s.log.ErrorContext(r.Context(), "request failed", "method", r.Method, "path", r.URL.Path, "error", err)
		httpx.WriteError(w, http.StatusInternalServerError, "internal", nil)
	}
}

type ctxKey int

const (
	userKey ctxKey = iota
	actorKey
	tokenKey
)

// session reads the cookie and puts the user in the context. Routes that need a user check for it.
func (s *Server) session(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		c, err := r.Cookie(CookieName)
		if err != nil || c.Value == "" {
			next.ServeHTTP(w, r)
			return
		}
		u, err := s.auth.Authenticate(r.Context(), c.Value)
		if err != nil {
			next.ServeHTTP(w, r)
			return
		}
		ctx := context.WithValue(r.Context(), userKey, u)
		ctx = context.WithValue(ctx, tokenKey, c.Value)
		next.ServeHTTP(w, r.WithContext(ctx))
	})
}

// tenant resolves /api/t/{slug}/… : the user must be a member, otherwise the tenant doesn't exist for
// them (404). The tenant then lives in the context for stores and outgoing calls.
func (s *Server) tenant(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		rest, ok := strings.CutPrefix(r.URL.Path, "/api/t/")
		if !ok {
			next.ServeHTTP(w, r)
			return
		}
		slug, _, _ := strings.Cut(rest, "/")
		u, ok := r.Context().Value(userKey).(auth.User)
		if !ok {
			httpx.WriteError(w, http.StatusUnauthorized, "unauthenticated", nil)
			return
		}
		m, err := s.auth.Membership(r.Context(), u.ID, slug)
		if errors.Is(err, auth.ErrNoMembership) {
			httpx.WriteError(w, http.StatusNotFound, "tenant_not_found", nil)
			return
		}
		if err != nil {
			s.writeError(w, r, err)
			return
		}
		ctx := tenant.With(r.Context(), tenant.Trusted(m.TenantID))
		ctx = context.WithValue(ctx, actorKey, campaign.Actor{UserID: u.ID, Membership: m})
		next.ServeHTTP(w, r.WithContext(ctx))
	})
}

func userFrom(ctx context.Context) (auth.User, error) {
	u, ok := ctx.Value(userKey).(auth.User)
	if !ok {
		return auth.User{}, auth.ErrNoSession
	}
	return u, nil
}

func actorFrom(ctx context.Context) (tenant.ID, campaign.Actor, error) {
	a, ok := ctx.Value(actorKey).(campaign.Actor)
	if !ok {
		return tenant.ID{}, campaign.Actor{}, auth.ErrNoSession
	}
	t, err := tenant.From(ctx)
	return t, a, err
}

func (s *Server) cookie(value string, maxAge int) string {
	c := &http.Cookie{
		Name: CookieName, Value: value, Path: "/", HttpOnly: true, Secure: s.opts.CookieSecure,
		SameSite: http.SameSiteLaxMode, MaxAge: maxAge,
	}
	return c.String()
}

// Login signs a user in.
func (s *Server) Login(ctx context.Context, req api.LoginRequestObject) (api.LoginResponseObject, error) {
	u, token, err := s.auth.Login(ctx, req.Body.Email, req.Body.Password)
	if errors.Is(err, auth.ErrBadCredentials) {
		s.metrics.logins.WithLabelValues("bad_credentials").Inc()
		return api.Login401JSONResponse{ErrorJSONResponse: api.ErrorJSONResponse{Code: "bad_credentials"}}, nil
	}
	if err != nil {
		return nil, err
	}
	me, err := s.me(ctx, u)
	if err != nil {
		return nil, err
	}
	s.metrics.logins.WithLabelValues("ok").Inc()
	cookie := s.cookie(token, int(s.auth.TTL().Seconds()))
	return api.Login200JSONResponse{Body: me, Headers: api.Login200ResponseHeaders{SetCookie: &cookie}}, nil
}

// Logout signs the user out.
func (s *Server) Logout(ctx context.Context, _ api.LogoutRequestObject) (api.LogoutResponseObject, error) {
	if token, ok := ctx.Value(tokenKey).(string); ok {
		if err := s.auth.Logout(ctx, token); err != nil {
			return nil, err
		}
	}
	cookie := s.cookie("", -1)
	return api.Logout204Response{Headers: api.Logout204ResponseHeaders{SetCookie: &cookie}}, nil
}

// GetMe returns the signed-in user.
func (s *Server) GetMe(ctx context.Context, _ api.GetMeRequestObject) (api.GetMeResponseObject, error) {
	u, err := userFrom(ctx)
	if err != nil {
		return api.GetMe401JSONResponse{ErrorJSONResponse: api.ErrorJSONResponse{Code: "unauthenticated"}}, nil //nolint:nilerr // not signed in is an answer, not a failure
	}
	me, err := s.me(ctx, u)
	if err != nil {
		return nil, err
	}
	return api.GetMe200JSONResponse(me), nil
}

// UpdateMe changes the user's UI language.
func (s *Server) UpdateMe(ctx context.Context, req api.UpdateMeRequestObject) (api.UpdateMeResponseObject, error) {
	u, err := userFrom(ctx)
	if err != nil {
		return nil, err
	}
	if req.Body.Locale != nil {
		if err := s.auth.SetLocale(ctx, u.ID, string(*req.Body.Locale)); err != nil {
			return nil, err
		}
		u.Locale = string(*req.Body.Locale)
	}
	me, err := s.me(ctx, u)
	if err != nil {
		return nil, err
	}
	return api.UpdateMe200JSONResponse(me), nil
}

func (s *Server) me(ctx context.Context, u auth.User) (api.Me, error) {
	ms, err := s.auth.Memberships(ctx, u.ID)
	if err != nil {
		return api.Me{}, err
	}
	out := api.Me{Id: u.ID, Email: u.Email, Name: u.Name, Locale: api.MeLocale(u.Locale), Memberships: make([]api.Membership, 0, len(ms))}
	for _, m := range ms {
		out.Memberships = append(out.Memberships, toMembership(m))
	}
	return out, nil
}

func toMembership(m auth.Membership) api.Membership {
	chs := make([]api.Channel, len(m.Channels))
	for i, c := range m.Channels {
		chs[i] = api.Channel(c)
	}
	return api.Membership{TenantSlug: m.TenantSlug, TenantName: m.TenantName, Role: api.Role(m.Role), Channels: chs}
}

// GetCatalog returns segment fields and message variables.
func (s *Server) GetCatalog(ctx context.Context, _ api.GetCatalogRequestObject) (api.GetCatalogResponseObject, error) {
	if _, _, err := actorFrom(ctx); err != nil {
		return nil, err
	}
	cat, err := s.seg.Catalog(ctx)
	if err != nil {
		return nil, err
	}
	out := api.GetCatalog200JSONResponse{}
	for _, f := range cat.Fields {
		cf := api.CatalogField{Name: f.Name, Type: f.Type, Operators: f.Operators}
		if len(f.Values) > 0 {
			values := f.Values
			cf.Values = &values
		}
		out.Fields = append(out.Fields, cf)
	}
	for _, v := range cat.Variables {
		out.Variables = append(out.Variables, api.CatalogVariable{Name: v.Name, Source: v.Source, MaxLen: v.MaxLen})
	}
	return out, nil
}

// PreviewSegment returns a rule's reach.
func (s *Server) PreviewSegment(ctx context.Context, req api.PreviewSegmentRequestObject) (api.PreviewSegmentResponseObject, error) {
	if _, _, err := actorFrom(ctx); err != nil {
		return nil, err
	}
	raw, err := json.Marshal(req.Body.Rule)
	if err != nil {
		return nil, err
	}
	reach, problems, err := s.seg.Preview(ctx, raw)
	if err != nil {
		return nil, err
	}
	if len(problems) > 0 {
		return api.PreviewSegment422JSONResponse{Code: "rule_invalid", Problems: toProblems(problems)}, nil
	}
	return api.PreviewSegment200JSONResponse(toReach(reach)), nil
}

func toReach(r segmentation.Reach) api.Reach {
	out := api.Reach{Total: r.Total, Sms: r.SMS, Email: r.Email, Both: r.Both, ByLanguage: r.ByLanguage, AsOf: r.AsOf, Samples: make([]api.Sample, 0, len(r.Samples))}
	if out.ByLanguage == nil {
		out.ByLanguage = map[string]int64{}
	}
	for _, smp := range r.Samples {
		out.Samples = append(out.Samples, api.Sample{CustomerId: smp.CustomerId, FirstName: smp.FirstName, City: smp.City, Language: smp.Language})
	}
	return out
}

func toProblems(ps []composer.Problem) []api.Problem {
	out := make([]api.Problem, 0, len(ps))
	for _, p := range ps {
		ap := api.Problem{Path: p.Path, Code: p.Code}
		if len(p.Params) > 0 {
			params := p.Params
			ap.Params = &params
		}
		out = append(out, ap)
	}
	return out
}

func (s *Server) scenario(h *string) string {
	if !s.opts.AllowScenario || h == nil {
		return ""
	}
	return *h
}

// timeZero switches a write deadline off.
var timeZero time.Time
