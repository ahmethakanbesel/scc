// Package httpapi serves the segmentation contract (contracts/segmentation.yaml): it implements the
// generated strict server, converts between wire and domain types and maps errors to HTTP.
package httpapi

import (
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"net/http"
	"time"

	api "github.com/ahmethakanbesel/smart-campaign-composer/internal/gen/segmentationapi"
	"github.com/ahmethakanbesel/smart-campaign-composer/internal/platform/httpx"
	"github.com/ahmethakanbesel/smart-campaign-composer/internal/platform/tenant"
	"github.com/ahmethakanbesel/smart-campaign-composer/internal/segmentation/audience"
	"github.com/ahmethakanbesel/smart-campaign-composer/internal/segmentation/catalog"
	"github.com/ahmethakanbesel/smart-campaign-composer/internal/segmentation/ingest"
	"github.com/ahmethakanbesel/smart-campaign-composer/internal/segmentation/rule"
	"github.com/ahmethakanbesel/smart-campaign-composer/internal/segmentation/snapshot"
)

var _ api.StrictServerInterface = (*Server)(nil)

// ConsentReader reads a customer's current consent.
type ConsentReader interface {
	Consent(ctx context.Context, t tenant.ID, customer uint64) (map[string]bool, error)
}

// Server implements the segmentation API.
type Server struct {
	consent    ConsentReader
	metrics    *Metrics
	catalog    *catalog.Catalog
	previews   *audience.Service
	snapshots  *snapshot.Service
	intake     *ingest.Service
	membersMax int
	log        *slog.Logger
}

// New returns the API server.
func New(cat *catalog.Catalog, previews *audience.Service, snapshots *snapshot.Service, intake *ingest.Service, consent ConsentReader, metrics *Metrics, membersMax int, log *slog.Logger) *Server {
	return &Server{catalog: cat, previews: previews, snapshots: snapshots, intake: intake, consent: consent, metrics: metrics, membersMax: membersMax, log: log}
}

// GetConsent returns a customer's current consent.
func (s *Server) GetConsent(ctx context.Context, req api.GetConsentRequestObject) (api.GetConsentResponseObject, error) {
	t, err := tenant.From(ctx)
	if err != nil {
		return nil, err
	}
	c, err := s.consent.Consent(ctx, t, req.CustomerId)
	if err != nil {
		return nil, err
	}
	return api.GetConsent200JSONResponse{Channels: c}, nil
}

// Handler returns the HTTP handler with authentication: ingest keys for intake when keys is not nil,
// otherwise (and for everything else) the internal token.
func (s *Server) Handler(verifier httpx.TokenVerifier, keys *IngestAuth) http.Handler {
	strict := api.NewStrictHandlerWithOptions(s, nil, api.StrictHTTPServerOptions{
		RequestErrorHandlerFunc: func(w http.ResponseWriter, _ *http.Request, err error) {
			httpx.WriteError(w, http.StatusBadRequest, "invalid_request", map[string]any{"detail": err.Error()})
		},
		ResponseErrorHandlerFunc: func(w http.ResponseWriter, r *http.Request, err error) {
			s.log.ErrorContext(r.Context(), "request failed", "path", r.URL.Path, "error", err)
			httpx.WriteError(w, http.StatusInternalServerError, "internal", nil)
		},
	})
	h := api.HandlerWithOptions(strict, api.StdHTTPServerOptions{
		ErrorHandlerFunc: func(w http.ResponseWriter, _ *http.Request, err error) {
			httpx.WriteError(w, http.StatusBadRequest, "invalid_request", map[string]any{"detail": err.Error()})
		},
	})
	// Our own services (seed, backfills) send bulk loads: they go to the historical lane.
	internal := httpx.Chain(h, httpx.RequireTenant(verifier), historicalLane)
	if keys == nil {
		return internal
	}
	return keys.Wrap(h, internal)
}

// GetCatalog returns the catalog.
func (s *Server) GetCatalog(_ context.Context, _ api.GetCatalogRequestObject) (api.GetCatalogResponseObject, error) {
	out := api.GetCatalog200JSONResponse{RuleSchema: s.catalog.RuleSchema()}
	for _, f := range s.catalog.Fields() {
		ops := make([]string, len(f.Operators))
		for i, o := range f.Operators {
			ops[i] = string(o)
		}
		cf := api.CatalogField{Name: f.Name, Type: api.CatalogFieldType(f.Type), Operators: ops, Description: f.Description, Windowed: f.Windowed}
		if len(f.Values) > 0 {
			cf.Values = &f.Values
		}
		out.Fields = append(out.Fields, cf)
	}
	for _, v := range s.catalog.Variables() {
		out.Variables = append(out.Variables, api.CatalogVariable{
			Name: v.Name, Source: api.CatalogVariableSource(v.Source), MaxLen: v.MaxLen, Examples: v.Examples, Description: v.Description,
		})
	}
	l := s.catalog.Limits()
	out.Limits = api.RuleLimits{MaxDepth: l.MaxDepth, MaxConditions: l.MaxConditions, MaxInValues: l.MaxInValues, MaxAmount: l.MaxAmount}
	return out, nil
}

func (s *Server) check(raw api.Rule) (rule.Rule, api.ValidationResult) {
	b, err := json.Marshal(raw)
	if err != nil {
		return rule.Rule{}, api.ValidationResult{Problems: []api.Problem{{Code: rule.CodeInvalidJSON, Message: err.Error()}}}
	}
	r, problems := rule.Check(b, s.catalog)
	res := api.ValidationResult{Valid: len(problems) == 0, Problems: make([]api.Problem, 0, len(problems))}
	for _, p := range problems {
		s.metrics.rule(p.Code)
		ap := api.Problem{Path: p.Path, Code: p.Code, Message: p.String()}
		if len(p.Params) > 0 {
			params := p.Params
			ap.Params = &params
		}
		res.Problems = append(res.Problems, ap)
	}
	if res.Valid {
		var normalized api.Rule
		nb, _ := r.MarshalJSON() // plain maps
		_ = json.Unmarshal(nb, &normalized)
		hash := r.Hash()
		res.Rule, res.RuleHash = &normalized, &hash
	}
	return r, res
}

// ValidateRule checks a rule.
func (s *Server) ValidateRule(_ context.Context, req api.ValidateRuleRequestObject) (api.ValidateRuleResponseObject, error) {
	_, res := s.check(req.Body.Rule)
	return api.ValidateRule200JSONResponse(res), nil
}

// PreviewRule returns a rule's reach.
func (s *Server) PreviewRule(ctx context.Context, req api.PreviewRuleRequestObject) (api.PreviewRuleResponseObject, error) {
	t, err := tenant.From(ctx)
	if err != nil {
		return nil, err
	}
	r, res := s.check(req.Body.Rule)
	if !res.Valid {
		return api.PreviewRule422JSONResponse(res), nil
	}
	start := time.Now() //nolint:forbidigo // measuring a duration
	reach, err := s.previews.Preview(ctx, t, r, req.Body.AsOf)
	outcome := "ok"
	switch {
	case errors.Is(err, audience.ErrBusy):
		outcome = "busy"
	case err != nil:
		outcome = "error"
	case reach.Cached:
		outcome = "cached"
	}
	s.metrics.previewDone(start, outcome)
	if errors.Is(err, audience.ErrBusy) {
		return api.PreviewRuledefaultJSONResponse{StatusCode: http.StatusServiceUnavailable, Body: api.Error{Code: "preview_busy"}}, nil
	}
	if err != nil {
		return nil, err
	}
	out := api.PreviewRule200JSONResponse{
		Total: reach.Total, SmsReach: reach.SMS, EmailReach: reach.Email, BothReach: reach.Both, ByLanguage: reach.ByLanguage,
		AsOf: reach.AsOf, Cached: reach.Cached, Samples: make([]api.Sample, 0, len(reach.Samples)),
	}
	for _, smp := range reach.Samples {
		out.Samples = append(out.Samples, api.Sample{CustomerId: smp.CustomerID, FirstName: smp.FirstName, City: smp.City, Language: smp.Language})
	}
	return out, nil
}

// CreateSnapshot freezes a rule.
func (s *Server) CreateSnapshot(ctx context.Context, req api.CreateSnapshotRequestObject) (api.CreateSnapshotResponseObject, error) {
	t, err := tenant.From(ctx)
	if err != nil {
		return nil, err
	}
	r, res := s.check(req.Body.Rule)
	if !res.Valid {
		return api.CreateSnapshot422JSONResponse(res), nil
	}
	snap, err := s.snapshots.Create(ctx, t, req.Body.SnapshotId, r, req.Body.AsOf)
	if errors.Is(err, snapshot.ErrRuleChanged) {
		return api.CreateSnapshotdefaultJSONResponse{StatusCode: http.StatusConflict, Body: api.Error{Code: "snapshot_conflict"}}, nil
	}
	if err != nil {
		return nil, err
	}
	return api.CreateSnapshot202JSONResponse(toSnapshot(snap)), nil
}

// GetSnapshot returns a snapshot's status.
func (s *Server) GetSnapshot(ctx context.Context, req api.GetSnapshotRequestObject) (api.GetSnapshotResponseObject, error) {
	t, err := tenant.From(ctx)
	if err != nil {
		return nil, err
	}
	snap, err := s.snapshots.Get(ctx, t, req.SnapshotId)
	if errors.Is(err, snapshot.ErrNotFound) {
		return api.GetSnapshot404JSONResponse{ErrorJSONResponse: api.ErrorJSONResponse{Code: "snapshot_not_found"}}, nil
	}
	if err != nil {
		return nil, err
	}
	return api.GetSnapshot200JSONResponse(toSnapshot(snap)), nil
}

// ListSnapshotMembers returns a page of members.
func (s *Server) ListSnapshotMembers(ctx context.Context, req api.ListSnapshotMembersRequestObject) (api.ListSnapshotMembersResponseObject, error) {
	t, err := tenant.From(ctx)
	if err != nil {
		return nil, err
	}
	var after uint64
	if req.Params.After != nil {
		after = *req.Params.After
	}
	limit := 1000
	if req.Params.Limit != nil {
		limit = *req.Params.Limit
	}
	limit = min(max(limit, 1), s.membersMax)
	page, err := s.snapshots.Members(ctx, t, req.SnapshotId, string(req.Params.Channel), after, limit)
	switch {
	case errors.Is(err, snapshot.ErrNotFound):
		return api.ListSnapshotMembers404JSONResponse{ErrorJSONResponse: api.ErrorJSONResponse{Code: "snapshot_not_found"}}, nil
	case errors.Is(err, snapshot.ErrNotReady):
		return api.ListSnapshotMembers409JSONResponse{Code: "snapshot_not_ready"}, nil
	case err != nil:
		return nil, err
	}
	out := api.ListSnapshotMembers200JSONResponse{NextAfter: page.Next, Done: page.Done, Members: make([]api.Member, 0, len(page.Members))}
	for _, m := range page.Members {
		consent := m.Consent
		out.Members = append(out.Members, api.Member{
			CustomerId: m.CustomerID, Contact: m.Contact, Language: m.Language, Timezone: m.Timezone, Consent: &consent, Variables: m.Variables,
		})
	}
	return out, nil
}

// UpsertCustomers stores customer profiles.
func (s *Server) UpsertCustomers(ctx context.Context, req api.UpsertCustomersRequestObject) (api.UpsertCustomersResponseObject, error) {
	t, err := tenant.From(ctx)
	if err != nil {
		return nil, err
	}
	customers := make([]ingest.Customer, len(req.Body.Customers))
	for i, c := range req.Body.Customers {
		customers[i] = ingest.Customer{
			ID: c.CustomerId, FirstName: c.FirstName, LastName: deref(c.LastName), Email: deref(c.Email), Phone: deref(c.Phone),
			City: c.City, Language: c.Language, Timezone: c.Timezone, LoyaltyTier: deref(c.LoyaltyTier), SignupAt: c.SignupAt,
		}
	}
	if err := s.intake.Customers(ctx, t, customers); err != nil {
		return nil, err
	}
	return api.UpsertCustomers200JSONResponse{Stored: len(customers)}, nil
}

// IngestEvents stores events with one result per event.
func (s *Server) IngestEvents(ctx context.Context, req api.IngestEventsRequestObject) (api.IngestEventsResponseObject, error) {
	t, err := tenant.From(ctx)
	if err != nil {
		return nil, err
	}
	events := make([]ingest.Event, len(req.Body.Events))
	for i, e := range req.Body.Events {
		events[i] = ingest.Event{
			ID: e.EventId, CustomerID: e.CustomerId, Type: string(e.Type), OccurredAt: e.OccurredAt,
			Product: deref(e.Product), Price: deref(e.Price), Quantity: deref(e.Quantity), Properties: deref(e.Properties),
		}
	}
	sum, err := s.intake.Events(ctx, t, events, deref(req.Params.IdempotencyKey))
	if err != nil {
		s.log.WarnContext(ctx, "events not stored; caller asked to retry", "error", err)
	}
	s.metrics.intake("event", sum)
	return api.IngestEvents200JSONResponse(toResult(sum)), nil
}

// IngestConsent stores consent changes.
func (s *Server) IngestConsent(ctx context.Context, req api.IngestConsentRequestObject) (api.IngestConsentResponseObject, error) {
	t, err := tenant.From(ctx)
	if err != nil {
		return nil, err
	}
	changes := make([]ingest.ConsentChange, len(req.Body.Changes))
	for i, c := range req.Body.Changes {
		changes[i] = ingest.ConsentChange{
			ID: c.ChangeId, CustomerID: c.CustomerId, Channel: string(c.Channel), Granted: c.Granted, Source: deref(c.Source), ChangedAt: c.ChangedAt,
		}
	}
	sum, err := s.intake.Consent(ctx, t, changes, deref(req.Params.IdempotencyKey))
	if err != nil {
		s.log.WarnContext(ctx, "consent not stored; caller asked to retry", "error", err)
	}
	s.metrics.intake("consent", sum)
	return api.IngestConsent200JSONResponse(toResult(sum)), nil
}

func toResult(sum ingest.Summary) api.IngestResult {
	out := api.IngestResult{Stored: sum.Stored, Dropped: sum.Dropped, Retry: sum.Retry, Results: make([]api.ItemResult, len(sum.Results))}
	for i, r := range sum.Results {
		ir := api.ItemResult{Id: r.ID, Result: api.ItemResultResult(r.Result)}
		if r.Reason != "" {
			reason := r.Reason
			ir.Reason = &reason
		}
		out.Results[i] = ir
	}
	return out
}

func toSnapshot(snap *snapshot.Snapshot) api.Snapshot {
	st := snap.State()
	out := api.Snapshot{SnapshotId: st.ID, Status: api.SnapshotStatus(st.Status), AsOf: st.AsOf, Members: st.Members}
	if out.Members == nil {
		out.Members = map[string]int64{}
	}
	if st.Error != "" {
		e := st.Error
		out.Error = &e
	}
	if !st.UpdatedAt.IsZero() {
		u := st.UpdatedAt
		out.UpdatedAt = &u
	}
	return out
}

func deref[T any](p *T) T {
	var zero T
	if p == nil {
		return zero
	}
	return *p
}

func historicalLane(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		next.ServeHTTP(w, r.WithContext(ingest.WithLane(r.Context(), ingest.Historical)))
	})
}
