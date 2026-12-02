package campaign

import (
	"context"
	"errors"
	"sync"
	"time"

	"github.com/ahmethakanbesel/smart-campaign-composer/internal/domain/campaign"
	service "github.com/ahmethakanbesel/smart-campaign-composer/internal/service/composer"

	"github.com/google/uuid"
	"golang.org/x/sync/errgroup"

	"github.com/ahmethakanbesel/smart-campaign-composer/internal/domain/auth"
	"github.com/ahmethakanbesel/smart-campaign-composer/internal/domain/composer"
	"github.com/ahmethakanbesel/smart-campaign-composer/internal/domain/emailhtml"
	"github.com/ahmethakanbesel/smart-campaign-composer/internal/platform/tenant"
)

// Store keeps campaigns. Save inserts when expectVersion is 0 and otherwise fails with ErrVersion when
// the stored version differs; it stores the next version.
type Store interface {
	Get(ctx context.Context, t tenant.ID, id uuid.UUID) (*campaign.Campaign, error)
	List(ctx context.Context, t tenant.ID, limit int) ([]campaign.State, error)
	Save(ctx context.Context, t tenant.ID, c *campaign.Campaign, expectVersion int) error
	// SaveLaunched saves like Save and inserts the HandoverJob in the same transaction (outbox).
	SaveLaunched(ctx context.Context, t tenant.ID, c *campaign.Campaign, expectVersion int) error
	// SavePiece stores one piece without touching the campaign row; generation uses it so parallel
	// calls don't conflict.
	SavePiece(ctx context.Context, t tenant.ID, id uuid.UUID, p campaign.Piece) error
}

// Composer is the LLM side (implemented by service.Composer).
type Composer interface {
	ExtractPlan(ctx context.Context, in service.PlanInput) (service.PlanResult, error)
	CheckPlan(ctx context.Context, p composer.Plan, allowedChannels []string, now time.Time) (composer.Plan, []composer.Problem, error)
	GenerateContent(ctx context.Context, in service.ContentInput, onText func(string) error) (service.ContentResult, error)
	RevisePlan(ctx context.Context, in service.RevisePlanInput) (service.PlanRevision, error)
	CheckPiece(channel, language string, fields map[string]string, vars composer.CampaignVars) []composer.Problem
}

// SettingsSource reads a tenant's settings.
type SettingsSource interface {
	ForCampaigns(ctx context.Context, t tenant.ID) (campaign.Settings, error)
}

// Dispatcher hands an approved campaign to the sender.
type Dispatcher interface {
	Dispatch(ctx context.Context, t tenant.ID, c *campaign.Campaign) (uuid.UUID, error)
}

// Auditor records who did what.
type Auditor interface {
	Record(ctx context.Context, t tenant.ID, actor uuid.UUID, action, targetType, targetID string, details map[string]any)
}

// Service runs the campaign use cases.
type Service struct {
	store       Store
	composer    func(ctx context.Context) (Composer, error)
	settings    SettingsSource
	dispatcher  Dispatcher
	audit       Auditor
	concurrency int
	now         func() time.Time
}

// NewService returns the use cases. The composer is resolved per call because it is built from the
// segmentation catalog, which may not be reachable at startup.
func NewService(store Store, comp func(ctx context.Context) (Composer, error), settings SettingsSource, dispatcher Dispatcher, audit Auditor, concurrency int, now func() time.Time) *Service {
	return &Service{store: store, composer: comp, settings: settings, dispatcher: dispatcher, audit: audit, concurrency: max(concurrency, 1), now: now}
}

// PlanFailure explains why no plan could be made.
type PlanFailure struct {
	Err      error
	Problems []composer.Problem
	Attempts int
}

// Create stores a draft and asks the composer for a plan. When the composer fails, the draft is kept
// without a plan and the failure is returned, so the marketer can retry or write the plan by hand.
func (s *Service) Create(ctx context.Context, t tenant.ID, a campaign.Actor, brief, scenario string) (*campaign.Campaign, *PlanFailure, error) {
	if err := a.Require(auth.WriteCampaigns); err != nil {
		return nil, nil, err
	}
	st, err := s.settings.ForCampaigns(ctx, t)
	if err != nil {
		return nil, nil, err
	}
	comp, err := s.composer(ctx)
	if err != nil {
		return nil, nil, err
	}
	now := s.now()
	id, err := uuid.NewV7()
	if err != nil {
		return nil, nil, err
	}
	c := campaign.New(id, brief, st.Languages, a.UserID, now)
	loc, err := time.LoadLocation(st.Timezone)
	if err != nil {
		loc = time.UTC
	}
	res, err := comp.ExtractPlan(ctx, service.PlanInput{
		Brief: brief, Now: now.In(loc), Timezone: st.Timezone, AllowedChannels: a.Membership.Channels,
		EnabledLanguages: st.Languages, Scenario: scenario, Call: composer.CallInfo{CampaignID: &id},
	})
	var failure *PlanFailure
	switch {
	case err == nil:
		if err := c.SetPlan(res.Plan, now); err != nil {
			return nil, nil, err
		}
	case composer.IsModelError(err):
		failure = &PlanFailure{Err: err, Problems: res.Problems, Attempts: res.Attempts}
	default:
		return nil, nil, err
	}
	if err := s.store.Save(ctx, t, c, 0); err != nil {
		return nil, nil, err
	}
	s.audit.Record(ctx, t, a.UserID, "campaign.created", "campaign", id.String(), map[string]any{"plan_attempts": res.Attempts})
	return c, failure, nil
}

// Get returns a campaign.
func (s *Service) Get(ctx context.Context, t tenant.ID, a campaign.Actor, id uuid.UUID) (*campaign.Campaign, error) {
	if err := a.Require(auth.ReadCampaigns); err != nil {
		return nil, err
	}
	return s.store.Get(ctx, t, id)
}

// List returns recent campaigns.
func (s *Service) List(ctx context.Context, t tenant.ID, a campaign.Actor) ([]campaign.State, error) {
	if err := a.Require(auth.ReadCampaigns); err != nil {
		return nil, err
	}
	return s.store.List(ctx, t, 200)
}

// UpdatePlan replaces the plan after the marketer's edits. The plan passes the same checks as Claude's.
func (s *Service) UpdatePlan(ctx context.Context, t tenant.ID, a campaign.Actor, id uuid.UUID, p composer.Plan, version int) (*campaign.Campaign, []composer.Problem, error) {
	if err := a.Require(auth.WriteCampaigns); err != nil {
		return nil, nil, err
	}
	comp, err := s.composer(ctx)
	if err != nil {
		return nil, nil, err
	}
	c, err := s.load(ctx, t, id, version)
	if err != nil {
		return nil, nil, err
	}
	checked, problems, err := comp.CheckPlan(ctx, p, a.Membership.Channels, s.now())
	if err != nil || len(problems) > 0 {
		return nil, problems, err
	}
	if err := c.SetPlan(checked, s.now()); err != nil {
		return nil, nil, err
	}
	if err := s.store.Save(ctx, t, c, version); err != nil {
		return nil, nil, err
	}
	s.audit.Record(ctx, t, a.UserID, "campaign.plan_updated", "campaign", id.String(), nil)
	return c, nil, nil
}

// Event reports content generation progress.
type Event struct {
	Kind     string // piece_started, delta, piece_done, error
	Language string
	Variant  string
	Text     string
	Piece    *campaign.Piece
	Code     string
}

// Only selects one language and variant to write.
type Only struct {
	Language string
	Variant  string
}

// Generate writes content for every language × variant (or only the given ones), in parallel up to
// the concurrency limit, reporting progress through emit. It returns the updated campaign.
func (s *Service) Generate(ctx context.Context, t tenant.ID, a campaign.Actor, id uuid.UUID, only []Only, scenario string, emit func(Event)) (*campaign.Campaign, error) {
	if err := a.Require(auth.WriteCampaigns); err != nil {
		return nil, err
	}
	comp, err := s.composer(ctx)
	if err != nil {
		return nil, err
	}
	c, err := s.store.Get(ctx, t, id)
	if err != nil {
		return nil, err
	}
	if c.Plan() == nil {
		return nil, campaign.ErrNoPlan
	}
	if !a.Membership.AllowsChannels(c.Plan().Channels) {
		return nil, campaign.ErrNotAllowed
	}
	type job struct {
		lang    string
		variant composer.Variant
	}
	var jobs []job
	var keys []campaign.Key
	for _, lang := range c.Languages() {
		for _, v := range c.Plan().Variants {
			if len(only) > 0 && !contains(only, Only{lang, v.Key}) {
				continue
			}
			jobs = append(jobs, job{lang, v})
			for _, ch := range c.Plan().Channels {
				keys = append(keys, campaign.Key{Channel: ch, Language: lang, Variant: v.Key})
			}
		}
	}
	version := c.Version()
	if err := c.StartGenerating(keys, s.now()); err != nil {
		return nil, err
	}
	if err := s.store.Save(ctx, t, c, version); err != nil {
		return nil, err
	}

	var mu sync.Mutex // serializes emit and the aggregate
	safeEmit := func(e Event) { mu.Lock(); defer mu.Unlock(); emit(e) }
	g, gctx := errgroup.WithContext(ctx)
	g.SetLimit(s.concurrency)
	for _, j := range jobs {
		g.Go(func() error {
			safeEmit(Event{Kind: "piece_started", Language: j.lang, Variant: j.variant.Key})
			res, err := comp.GenerateContent(gctx, service.ContentInput{
				Brief: c.Brief(), Plan: *c.Plan(), Language: j.lang, Variant: j.variant, Scenario: scenario,
				Call: composer.CallInfo{CampaignID: &id},
			}, func(text string) error {
				safeEmit(Event{Kind: "delta", Language: j.lang, Variant: j.variant.Key, Text: text})
				return nil
			})
			mu.Lock()
			defer mu.Unlock()
			now := s.now()
			for _, ch := range c.Plan().Channels {
				k := campaign.Key{Channel: ch, Language: j.lang, Variant: j.variant.Key}
				var setErr error
				switch {
				case err != nil && !composer.IsModelError(err):
					// Provider down or breaker open: the piece can be written again later or by hand.
					setErr = c.FailPiece(k, composer.Problem{Code: "provider_unavailable", Message: err.Error()}, now)
				case err != nil && len(res.Pieces) == 0:
					setErr = c.FailPiece(k, composer.Problem{Code: modelCode(err), Message: err.Error()}, now)
				default:
					piece := pieceFor(res.Pieces, ch)
					setErr = c.SetPiece(k, piece.Fields, piece.Problems, campaign.FromLLM, now)
				}
				if setErr != nil {
					return setErr
				}
				p, _ := c.Piece(k)
				if err := s.store.SavePiece(ctx, t, id, p); err != nil {
					return err
				}
				emit(Event{Kind: "piece_done", Language: j.lang, Variant: j.variant.Key, Piece: &p})
			}
			return nil
		})
	}
	if err := g.Wait(); err != nil {
		return nil, err
	}
	// Status follows the pieces; save the campaign row once at the end.
	fresh, err := s.store.Get(ctx, t, id)
	if err != nil {
		return nil, err
	}
	v := fresh.Version()
	fresh.ContentWritten(s.now())
	if err := s.store.Save(ctx, t, fresh, v); err != nil {
		return nil, err
	}
	s.audit.Record(ctx, t, a.UserID, "campaign.content_generated", "campaign", id.String(), map[string]any{"calls": len(jobs)})
	return fresh, nil
}

func contains(only []Only, o Only) bool {
	for _, x := range only {
		if x == o {
			return true
		}
	}
	return false
}

func pieceFor(pieces []composer.Piece, channel string) composer.Piece {
	for _, p := range pieces {
		if p.Channel == channel {
			return p
		}
	}
	return composer.Piece{Channel: channel, Fields: map[string]string{}, Problems: []composer.Problem{{Code: composer.CodeEmpty, Message: "no content for " + channel}}}
}

func modelCode(err error) string {
	switch {
	case errors.Is(err, composer.ErrRefused):
		return "model_refused"
	case errors.Is(err, composer.ErrTruncated):
		return "model_truncated"
	}
	return "content_invalid"
}

// UpdatePiece saves hand-edited content after checking it.
func (s *Service) UpdatePiece(ctx context.Context, t tenant.ID, a campaign.Actor, id uuid.UUID, k campaign.Key, fields map[string]string, version int, fromRevision bool) (*campaign.Campaign, error) {
	if err := a.Require(auth.WriteCampaigns); err != nil {
		return nil, err
	}
	if !a.Membership.AllowsChannels([]string{k.Channel}) {
		return nil, campaign.ErrNotAllowed
	}
	comp, err := s.composer(ctx)
	if err != nil {
		return nil, err
	}
	c, err := s.load(ctx, t, id, version)
	if err != nil {
		return nil, err
	}
	if body, ok := fields["body"]; ok && k.Channel == "email" && emailhtml.IsHTML(body) {
		fields["body"] = emailhtml.Clean(body) // edited in the rich-text editor
	}
	source := campaign.FromManual
	if fromRevision {
		source = campaign.FromLLM
	}
	var vars composer.CampaignVars
	if p := c.Plan(); p != nil {
		vars = p.CampaignVars
	}
	if err := c.SetPiece(k, fields, comp.CheckPiece(k.Channel, k.Language, fields, vars), source, s.now()); err != nil {
		return nil, err
	}
	if err := s.store.Save(ctx, t, c, version); err != nil {
		return nil, err
	}
	s.audit.Record(ctx, t, a.UserID, "campaign.piece_edited", "campaign", id.String(), map[string]any{"channel": k.Channel, "language": k.Language, "variant": k.Variant})
	return c, nil
}

// Approve approves the current content.
func (s *Service) Approve(ctx context.Context, t tenant.ID, a campaign.Actor, id uuid.UUID, version int) (*campaign.Campaign, error) {
	if err := a.Require(auth.ApproveCampaign); err != nil {
		return nil, err
	}
	c, err := s.load(ctx, t, id, version)
	if err != nil {
		return nil, err
	}
	if c.Plan() == nil || !a.Membership.AllowsChannels(c.Plan().Channels) {
		return nil, campaign.ErrNotAllowed
	}
	if err := c.Approve(a.UserID, s.now()); err != nil {
		return nil, err
	}
	if err := s.store.Save(ctx, t, c, version); err != nil {
		return nil, err
	}
	s.audit.Record(ctx, t, a.UserID, "campaign.approved", "campaign", id.String(), map[string]any{"content_hash": c.Approval().ContentHash})
	return c, nil
}

// Launch hands an approved campaign to the sender. The dispatch is idempotent by campaign id, so a
// retry after a lost response creates nothing twice.
func (s *Service) Launch(ctx context.Context, t tenant.ID, a campaign.Actor, id uuid.UUID, version int) (*campaign.Campaign, error) {
	if err := a.Require(auth.LaunchCampaign); err != nil {
		return nil, err
	}
	c, err := s.load(ctx, t, id, version)
	if err != nil {
		return nil, err
	}
	if c.Plan() == nil || !a.Membership.AllowsChannels(c.Plan().Channels) {
		return nil, campaign.ErrNotAllowed
	}
	if c.Status() != campaign.Approved {
		return nil, &campaign.StatusError{Action: "launch", Status: c.Status()}
	}
	if err := c.Launch(s.now()); err != nil {
		return nil, err
	}
	if err := s.store.SaveLaunched(ctx, t, c, version); err != nil {
		return nil, err
	}
	s.audit.Record(ctx, t, a.UserID, "campaign.launched", "campaign", id.String(), nil)
	return c, nil
}

// HandOver gives a launched campaign to the sender (DECISIONS.md, 39). The job runner calls it until
// it returns nil; last says no attempt follows. The sender creates one dispatch per campaign, so a
// repeated call after a lost answer is harmless.
func (s *Service) HandOver(ctx context.Context, t tenant.ID, id uuid.UUID, last bool) error {
	c, err := s.store.Get(ctx, t, id)
	if err != nil {
		return err
	}
	if !c.HandingOver() {
		return nil // done already, failed for good, or never launched
	}
	dispatchID, err := s.dispatcher.Dispatch(ctx, t, c)
	var rejected *campaign.RejectedError
	switch {
	case errors.As(err, &rejected):
		return s.handoverFailed(ctx, t, c, "handover_rejected")
	case err != nil && last:
		if ferr := s.handoverFailed(ctx, t, c, "handover_unavailable"); ferr != nil {
			return ferr
		}
		return err
	case err != nil:
		return err
	}
	if err := c.HandedOver(dispatchID, s.now()); err != nil {
		return err
	}
	return s.store.Save(ctx, t, c, c.Version())
}

func (s *Service) handoverFailed(ctx context.Context, t tenant.ID, c *campaign.Campaign, code string) error {
	if err := c.HandoverFailed(code, s.now()); err != nil {
		return err
	}
	return s.store.Save(ctx, t, c, c.Version())
}

// Cancel cancels a campaign that hasn't been launched.
func (s *Service) Cancel(ctx context.Context, t tenant.ID, a campaign.Actor, id uuid.UUID, version int) (*campaign.Campaign, error) {
	if err := a.Require(auth.WriteCampaigns); err != nil {
		return nil, err
	}
	c, err := s.load(ctx, t, id, version)
	if err != nil {
		return nil, err
	}
	if err := c.Cancel(s.now()); err != nil {
		return nil, err
	}
	if err := s.store.Save(ctx, t, c, version); err != nil {
		return nil, err
	}
	s.audit.Record(ctx, t, a.UserID, "campaign.cancelled", "campaign", id.String(), nil)
	return c, nil
}

func (s *Service) load(ctx context.Context, t tenant.ID, id uuid.UUID, version int) (*campaign.Campaign, error) {
	c, err := s.store.Get(ctx, t, id)
	if err != nil {
		return nil, err
	}
	if c.Version() != version {
		return nil, campaign.ErrVersion
	}
	return c, nil
}

// ProposePlanRevision asks Claude to change the plan as the marketer instructs. Nothing is saved: the
// marketer reviews the proposal and accepts it through UpdatePlan, which checks it again.
func (s *Service) ProposePlanRevision(ctx context.Context, t tenant.ID, a campaign.Actor, id uuid.UUID, instruction, scenario string) (service.PlanRevision, *PlanFailure, error) {
	if err := a.Require(auth.WriteCampaigns); err != nil {
		return service.PlanRevision{}, nil, err
	}
	c, err := s.store.Get(ctx, t, id)
	if err != nil {
		return service.PlanRevision{}, nil, err
	}
	if c.Plan() == nil {
		return service.PlanRevision{}, nil, campaign.ErrNoPlan
	}
	if err := c.Editable("revise"); err != nil {
		return service.PlanRevision{}, nil, err
	}
	st, err := s.settings.ForCampaigns(ctx, t)
	if err != nil {
		return service.PlanRevision{}, nil, err
	}
	comp, err := s.composer(ctx)
	if err != nil {
		return service.PlanRevision{}, nil, err
	}
	loc, err := time.LoadLocation(st.Timezone)
	if err != nil {
		loc = time.UTC
	}
	rev, err := comp.RevisePlan(ctx, service.RevisePlanInput{
		Current: *c.Plan(), Instruction: instruction, Now: s.now().In(loc), Timezone: st.Timezone,
		AllowedChannels: a.Membership.Channels, EnabledLanguages: c.Languages(), Scenario: scenario, Call: composer.CallInfo{CampaignID: &id},
	})
	switch {
	case err == nil:
		s.audit.Record(ctx, t, a.UserID, "campaign.plan_revision_proposed", "campaign", id.String(), map[string]any{"changes": rev.Changes})
		return rev, nil, nil
	case composer.IsModelError(err):
		return rev, &PlanFailure{Err: err, Problems: rev.Problems, Attempts: rev.Attempts}, nil
	}
	return rev, nil, err
}

// Proposal is revised content for one language and variant, not saved yet.
type Proposal struct {
	Language string
	Variant  string
	Pieces   []composer.Piece
	Err      error
}

// ReviseContent rewrites the selected content as the marketer instructs and reports each proposal
// through emit. Nothing is saved: the marketer accepts proposals piece by piece (UpdatePiece).
func (s *Service) ReviseContent(ctx context.Context, t tenant.ID, a campaign.Actor, id uuid.UUID, only []Only, instruction, scenario string, emit func(Event, *Proposal)) error {
	if err := a.Require(auth.WriteCampaigns); err != nil {
		return err
	}
	comp, err := s.composer(ctx)
	if err != nil {
		return err
	}
	c, err := s.store.Get(ctx, t, id)
	if err != nil {
		return err
	}
	if c.Plan() == nil {
		return campaign.ErrNoPlan
	}
	if err := c.Editable("revise"); err != nil {
		return err
	}
	if !a.Membership.AllowsChannels(c.Plan().Channels) {
		return campaign.ErrNotAllowed
	}
	var mu sync.Mutex
	g, gctx := errgroup.WithContext(ctx)
	g.SetLimit(s.concurrency)
	for _, lang := range c.Languages() {
		for _, v := range c.Plan().Variants {
			if len(only) > 0 && !contains(only, Only{lang, v.Key}) {
				continue
			}
			current := map[string]map[string]string{}
			for _, ch := range c.Plan().Channels {
				if p, ok := c.Piece(campaign.Key{Channel: ch, Language: lang, Variant: v.Key}); ok {
					current[ch] = p.Fields
				}
			}
			g.Go(func() error {
				mu.Lock()
				emit(Event{Kind: "piece_started", Language: lang, Variant: v.Key}, nil)
				mu.Unlock()
				res, err := comp.GenerateContent(gctx, service.ContentInput{
					Brief: c.Brief(), Plan: *c.Plan(), Language: lang, Variant: v, Scenario: scenario,
					Instruction: instruction, Current: current, Call: composer.CallInfo{CampaignID: &id},
				}, func(text string) error {
					mu.Lock()
					defer mu.Unlock()
					emit(Event{Kind: "delta", Language: lang, Variant: v.Key, Text: text}, nil)
					return nil
				})
				if err != nil && !composer.IsModelError(err) && !errors.Is(err, composer.ErrInvalid) {
					res.Pieces = nil
				}
				mu.Lock()
				defer mu.Unlock()
				emit(Event{Kind: "proposal", Language: lang, Variant: v.Key}, &Proposal{Language: lang, Variant: v.Key, Pieces: res.Pieces, Err: err})
				return nil
			})
		}
	}
	if err := g.Wait(); err != nil {
		return err
	}
	s.audit.Record(ctx, t, a.UserID, "campaign.content_revision_proposed", "campaign", id.String(), map[string]any{"instruction_length": len(instruction)})
	return nil
}
