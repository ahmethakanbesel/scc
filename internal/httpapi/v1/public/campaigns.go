package public

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"

	service "github.com/ahmethakanbesel/smart-campaign-composer/internal/service/campaign"

	"github.com/ahmethakanbesel/smart-campaign-composer/internal/domain/campaign"
	"github.com/ahmethakanbesel/smart-campaign-composer/internal/domain/composer"
	"github.com/ahmethakanbesel/smart-campaign-composer/internal/domain/personalize"
	"github.com/ahmethakanbesel/smart-campaign-composer/internal/domain/settings"
	api "github.com/ahmethakanbesel/smart-campaign-composer/internal/gen/publicapi"
)

// CampaignHandlers are the campaign use cases the server needs, and the audit log members' changes
// are recorded in.
type CampaignHandlers struct {
	campaigns *service.Service
	audit     service.Auditor
}

// NewCampaignHandlers returns the campaign handler set.
func NewCampaignHandlers(campaigns *service.Service, audit service.Auditor) CampaignHandlers {
	return CampaignHandlers{campaigns: campaigns, audit: audit}
}

// ListCampaigns lists campaigns.
func (s *Server) ListCampaigns(ctx context.Context, _ api.ListCampaignsRequestObject) (api.ListCampaignsResponseObject, error) {
	t, a, err := actorFrom(ctx)
	if err != nil {
		return nil, err
	}
	list, err := s.campaigns.List(ctx, t, a)
	if err != nil {
		return nil, err
	}
	out := api.ListCampaigns200JSONResponse{Campaigns: make([]api.CampaignSummary, 0, len(list))}
	for _, st := range list {
		cs := api.CampaignSummary{Id: st.ID, Name: st.Name, Status: api.CampaignStatus(st.Status), Channels: []api.Channel{}, CreatedAt: st.CreatedAt, UpdatedAt: st.UpdatedAt, LaunchedAt: st.LaunchedAt}
		if st.Plan != nil {
			for _, ch := range st.Plan.Channels {
				cs.Channels = append(cs.Channels, api.Channel(ch))
			}
			if st.Plan.Schedule != nil {
				at := st.Plan.Schedule.SendAt
				cs.ScheduleAt = &at
			}
		}
		out.Campaigns = append(out.Campaigns, cs)
	}
	return out, nil
}

// CreateCampaign creates a campaign from a brief.
func (s *Server) CreateCampaign(ctx context.Context, req api.CreateCampaignRequestObject) (api.CreateCampaignResponseObject, error) {
	t, a, err := actorFrom(ctx)
	if err != nil {
		return nil, err
	}
	c, failure, err := s.campaigns.Create(ctx, t, a, req.Body.Brief, s.scenario(req.Params.XMockScenario))
	if err != nil {
		return nil, err
	}
	if failure != nil {
		attempts := failure.Attempts
		return api.CreateCampaign422JSONResponse{Code: failureCode(failure.Err), Problems: toProblems(failure.Problems), Attempts: &attempts}, nil
	}
	out, err := s.toCampaign(ctx, c)
	if err != nil {
		return nil, err
	}
	return api.CreateCampaign201JSONResponse(out), nil
}

func failureCode(err error) string {
	switch {
	case errors.Is(err, composer.ErrRefused):
		return "model_refused"
	case errors.Is(err, composer.ErrTruncated):
		return "model_truncated"
	}
	return "plan_invalid"
}

// GetCampaign returns one campaign.
func (s *Server) GetCampaign(ctx context.Context, req api.GetCampaignRequestObject) (api.GetCampaignResponseObject, error) {
	t, a, err := actorFrom(ctx)
	if err != nil {
		return nil, err
	}
	c, err := s.campaigns.Get(ctx, t, a, req.CampaignId)
	if err != nil {
		return nil, err
	}
	out, err := s.toCampaign(ctx, c)
	if err != nil {
		return nil, err
	}
	return api.GetCampaign200JSONResponse(out), nil
}

// UpdatePlan saves an edited plan.
func (s *Server) UpdatePlan(ctx context.Context, req api.UpdatePlanRequestObject) (api.UpdatePlanResponseObject, error) {
	t, a, err := actorFrom(ctx)
	if err != nil {
		return nil, err
	}
	var p composer.Plan
	raw, err := json.Marshal(req.Body.Plan)
	if err != nil {
		return nil, err
	}
	if err := json.Unmarshal(raw, &p); err != nil {
		return api.UpdatePlan422JSONResponse{Code: "plan_invalid", Problems: []api.Problem{{Code: "schema", Path: ""}}}, nil //nolint:nilerr // a malformed plan is a check result
	}
	c, problems, err := s.campaigns.UpdatePlan(ctx, t, a, req.CampaignId, p, req.Body.Version)
	if err != nil {
		return nil, err
	}
	if len(problems) > 0 {
		return api.UpdatePlan422JSONResponse{Code: "plan_invalid", Problems: toProblems(problems)}, nil
	}
	out, err := s.toCampaign(ctx, c)
	if err != nil {
		return nil, err
	}
	return api.UpdatePlan200JSONResponse(out), nil
}

// UpdatePiece saves hand-edited content.
func (s *Server) UpdatePiece(ctx context.Context, req api.UpdatePieceRequestObject) (api.UpdatePieceResponseObject, error) {
	t, a, err := actorFrom(ctx)
	if err != nil {
		return nil, err
	}
	k := campaign.Key{Channel: string(req.Channel), Language: req.Language, Variant: req.Variant}
	c, err := s.campaigns.UpdatePiece(ctx, t, a, req.CampaignId, k, req.Body.Fields, req.Body.Version, req.Body.FromRevision != nil && *req.Body.FromRevision)
	if err != nil {
		return nil, err
	}
	out, err := s.toCampaign(ctx, c)
	if err != nil {
		return nil, err
	}
	return api.UpdatePiece200JSONResponse(out), nil
}

// ApproveCampaign approves the content.
func (s *Server) ApproveCampaign(ctx context.Context, req api.ApproveCampaignRequestObject) (api.ApproveCampaignResponseObject, error) {
	t, a, err := actorFrom(ctx)
	if err != nil {
		return nil, err
	}
	c, err := s.campaigns.Approve(ctx, t, a, req.CampaignId, req.Body.Version)
	if err != nil {
		return nil, err
	}
	out, err := s.toCampaign(ctx, c)
	if err != nil {
		return nil, err
	}
	return api.ApproveCampaign200JSONResponse(out), nil
}

// LaunchCampaign hands the campaign to the sender.
func (s *Server) LaunchCampaign(ctx context.Context, req api.LaunchCampaignRequestObject) (api.LaunchCampaignResponseObject, error) {
	t, a, err := actorFrom(ctx)
	if err != nil {
		return nil, err
	}
	c, err := s.campaigns.Launch(ctx, t, a, req.CampaignId, req.Body.Version)
	if err != nil {
		return nil, err
	}
	out, err := s.toCampaign(ctx, c)
	if err != nil {
		return nil, err
	}
	return api.LaunchCampaign200JSONResponse(out), nil
}

// CancelCampaign cancels a campaign.
func (s *Server) CancelCampaign(ctx context.Context, req api.CancelCampaignRequestObject) (api.CancelCampaignResponseObject, error) {
	t, a, err := actorFrom(ctx)
	if err != nil {
		return nil, err
	}
	c, err := s.campaigns.Cancel(ctx, t, a, req.CampaignId, req.Body.Version)
	if err != nil {
		return nil, err
	}
	out, err := s.toCampaign(ctx, c)
	if err != nil {
		return nil, err
	}
	return api.CancelCampaign200JSONResponse(out), nil
}

// generateStream writes server-sent events while content is generated.
type generateStream struct {
	run func(emit func(event string, data any)) error
}

// VisitGenerateContentResponse streams the events.
func (g generateStream) VisitGenerateContentResponse(w http.ResponseWriter) error {
	w.Header().Set("Content-Type", "text/event-stream")
	w.Header().Set("Cache-Control", "no-cache")
	w.Header().Set("X-Accel-Buffering", "no")
	w.WriteHeader(http.StatusOK)
	rc := http.NewResponseController(w)
	_ = rc.SetWriteDeadline(timeZero) // streams outlive the server's write timeout
	emit := func(event string, data any) {
		b, _ := json.Marshal(data) // plain values
		_, _ = fmt.Fprintf(w, "event: %s\ndata: %s\n\n", event, b)
		_ = rc.Flush()
	}
	if err := g.run(emit); err != nil {
		emit("error", map[string]any{"code": errorCode(err)})
	}
	return nil
}

func errorCode(err error) string {
	var statusErr *campaign.StatusError
	switch {
	case errors.Is(err, campaign.ErrNotAllowed):
		return "forbidden"
	case errors.Is(err, campaign.ErrNotFound):
		return "not_found"
	case errors.Is(err, campaign.ErrNoPlan):
		return "no_plan"
	case errors.Is(err, campaign.ErrVersion):
		return "version_conflict"
	case errors.As(err, &statusErr):
		return "invalid_status"
	}
	return "internal"
}

// GenerateContent writes content and streams progress.
func (s *Server) GenerateContent(ctx context.Context, req api.GenerateContentRequestObject) (api.GenerateContentResponseObject, error) {
	t, a, err := actorFrom(ctx)
	if err != nil {
		return nil, err
	}
	var only []service.Only
	if req.Body != nil && req.Body.Only != nil {
		for _, o := range *req.Body.Only {
			only = append(only, service.Only{Language: o.Language, Variant: o.Variant})
		}
	}
	scenario := s.scenario(req.Params.XMockScenario)
	return generateStream{run: func(emit func(string, any)) error {
		c, err := s.campaigns.Generate(ctx, t, a, req.CampaignId, only, scenario, func(e service.Event) {
			switch e.Kind {
			case "delta":
				emit("delta", map[string]any{"language": e.Language, "variant": e.Variant, "text": e.Text})
			case "piece_started":
				emit("piece_started", map[string]any{"language": e.Language, "variant": e.Variant})
			case "piece_done":
				emit("piece_done", map[string]any{"piece": s.toPiece(*e.Piece)})
			}
		})
		if err != nil {
			if !errors.Is(err, context.Canceled) {
				s.log.ErrorContext(ctx, "content generation failed", "campaign", req.CampaignId, "error", err)
			}
			return err
		}
		out, err := s.toCampaign(ctx, c)
		if err != nil {
			return err
		}
		emit("done", map[string]any{"campaign": out})
		return nil
	}}, nil
}

func (s *Server) toCampaign(ctx context.Context, c *campaign.Campaign) (api.Campaign, error) {
	st := c.State()
	out := api.Campaign{
		Id: st.ID, Name: st.Name, Brief: st.Brief, Status: api.CampaignStatus(st.Status), Languages: st.Languages,
		Pieces: make([]api.Piece, 0, len(st.Pieces)), ContentStale: c.ContentStale(), Version: st.Version,
		CreatedAt: st.CreatedAt, UpdatedAt: st.UpdatedAt, DispatchId: st.DispatchID, LaunchedAt: st.LaunchedAt,
	}
	if st.HandoverError != "" {
		e := api.CampaignHandoverError(st.HandoverError)
		out.HandoverError = &e
	}
	if st.Plan != nil {
		raw, err := json.Marshal(st.Plan)
		if err != nil {
			return out, err
		}
		var p api.Plan
		if err := json.Unmarshal(raw, &p); err != nil {
			return out, err
		}
		out.Plan = &p
	}
	if st.Approval != nil {
		by, at := st.Approval.By.String(), st.Approval.At
		out.ApprovedBy, out.ApprovedAt = &by, &at
	}
	for _, p := range st.Pieces {
		ap := s.toPiece(p)
		if st.Plan != nil {
			if ex := s.example(ctx, p, st.Plan.CampaignVars); ex != nil {
				ap.Example = &ex
			}
		}
		out.Pieces = append(out.Pieces, ap)
	}
	return out, nil
}

var emailLimits = map[string]int{"subject": 80, "preview": 140, "headline": 80, "button": 30, "body": 1200}

func (s *Server) toPiece(p campaign.Piece) api.Piece {
	fields := p.Fields
	if fields == nil {
		fields = map[string]string{}
	}
	out := api.Piece{
		Channel: api.Channel(p.Channel), Language: p.Language, Variant: p.Variant, Fields: fields,
		Status: api.PieceStatus(p.Status), Source: api.PieceSource(p.Source), Problems: toProblems(p.Problems),
		Lengths: map[string]api.Length{}, Version: p.Version,
	}
	for k, v := range fields {
		limit := emailLimits[k]
		if p.Channel == "sms" {
			limit = personalize.SMSBudget(p.Language)
		}
		out.Lengths[k] = api.Length{Length: length(v), Limit: limit}
	}
	return out
}

// variableMaxLens mirrors the catalog's maximum lengths for the UI counters.
var variableMaxLens = map[string]int{
	"first_name": 20, "last_name": 20, "city": 20, "last_cart_product": 30, "last_cart_price": 16,
	"cart_item_count": 3, "loyalty_tier": 10, "discount": 4, "coupon_code": 16, "expiry_date": 12, "link": 21,
}

func length(text string) int {
	tpl, err := personalize.Parse(text)
	if err != nil {
		return len([]rune(text))
	}
	return tpl.MaxLen(variableMaxLens)
}

// GetSettings returns the tenant settings.
func (s *Server) GetSettings(ctx context.Context, _ api.GetSettingsRequestObject) (api.GetSettingsResponseObject, error) {
	t, _, err := actorFrom(ctx)
	if err != nil {
		return nil, err
	}
	st, err := s.settings.Get(ctx, t)
	if err != nil {
		return nil, err
	}
	return api.GetSettings200JSONResponse(toSettings(st)), nil
}

// UpdateSettings saves tenant settings.
func (s *Server) UpdateSettings(ctx context.Context, req api.UpdateSettingsRequestObject) (api.UpdateSettingsResponseObject, error) {
	t, a, err := actorFrom(ctx)
	if err != nil {
		return nil, err
	}
	b := req.Body
	next := settings.Settings{Fallback: string(b.FallbackLanguage), Timezone: b.Timezone, Version: b.Version}
	for _, l := range b.EnabledLanguages {
		next.Languages = append(next.Languages, string(l))
	}
	if b.QuietHoursStart != nil {
		next.QuietStart = *b.QuietHoursStart
	}
	if b.QuietHoursEnd != nil {
		next.QuietEnd = *b.QuietHoursEnd
	}
	saved, err := s.settings.Update(ctx, t, a.Membership, a.UserID, next)
	if err != nil {
		return nil, err
	}
	return api.UpdateSettings200JSONResponse(toSettings(saved)), nil
}

func toSettings(st settings.Settings) api.Settings {
	out := api.Settings{FallbackLanguage: api.SettingsFallbackLanguage(st.Fallback), Timezone: st.Timezone, Version: st.Version}
	for _, l := range st.Languages {
		out.EnabledLanguages = append(out.EnabledLanguages, api.SettingsEnabledLanguages(l))
	}
	if st.QuietStart != "" {
		qs, qe := st.QuietStart, st.QuietEnd
		out.QuietHoursStart, out.QuietHoursEnd = &qs, &qe
	}
	return out
}

// RevisePlan proposes a plan change from an instruction.
func (s *Server) RevisePlan(ctx context.Context, req api.RevisePlanRequestObject) (api.RevisePlanResponseObject, error) {
	t, a, err := actorFrom(ctx)
	if err != nil {
		return nil, err
	}
	rev, failure, err := s.campaigns.ProposePlanRevision(ctx, t, a, req.CampaignId, req.Body.Instruction, s.scenario(req.Params.XMockScenario))
	if err != nil {
		return nil, err
	}
	if failure != nil {
		attempts := failure.Attempts
		return api.RevisePlan422JSONResponse{Code: failureCode(failure.Err), Problems: toProblems(failure.Problems), Attempts: &attempts}, nil
	}
	raw, err := json.Marshal(rev.Plan)
	if err != nil {
		return nil, err
	}
	var p api.Plan
	if err := json.Unmarshal(raw, &p); err != nil {
		return nil, err
	}
	return api.RevisePlan200JSONResponse{Plan: p, Changes: rev.Changes, Attempts: rev.Attempts}, nil
}

type reviseStream struct{ generateStream }

func (r reviseStream) VisitReviseContentResponse(w http.ResponseWriter) error {
	return r.VisitGenerateContentResponse(w)
}

// ReviseContent streams content proposals for an instruction.
func (s *Server) ReviseContent(ctx context.Context, req api.ReviseContentRequestObject) (api.ReviseContentResponseObject, error) {
	t, a, err := actorFrom(ctx)
	if err != nil {
		return nil, err
	}
	var only []service.Only
	if req.Body.Only != nil {
		for _, o := range *req.Body.Only {
			only = append(only, service.Only{Language: o.Language, Variant: o.Variant})
		}
	}
	scenario := s.scenario(req.Params.XMockScenario)
	return reviseStream{generateStream{run: func(emit func(string, any)) error {
		err := s.campaigns.ReviseContent(ctx, t, a, req.CampaignId, only, req.Body.Instruction, scenario, func(e service.Event, p *service.Proposal) {
			switch e.Kind {
			case "piece_started":
				emit("piece_started", map[string]any{"language": e.Language, "variant": e.Variant})
			case "delta":
				emit("delta", map[string]any{"language": e.Language, "variant": e.Variant, "text": e.Text})
			case "proposal":
				pieces := make([]api.Piece, 0, len(p.Pieces))
				for _, cp := range p.Pieces {
					pieces = append(pieces, s.toPiece(campaign.Piece{
						Key: campaign.Key{Channel: cp.Channel, Language: p.Language, Variant: p.Variant}, Fields: cp.Fields,
						Status: statusOf(cp.Problems), Source: campaign.FromLLM, Problems: cp.Problems,
					}))
				}
				body := map[string]any{"language": p.Language, "variant": p.Variant, "pieces": pieces}
				if p.Err != nil && len(p.Pieces) == 0 {
					body["code"] = failureCode(p.Err)
				}
				emit("proposal", body)
			}
		})
		if err != nil {
			return err
		}
		emit("done", map[string]any{})
		return nil
	}}}, nil
}

func statusOf(problems []composer.Problem) campaign.PieceStatus {
	if len(problems) > 0 {
		return campaign.Invalid
	}
	return campaign.Valid
}
