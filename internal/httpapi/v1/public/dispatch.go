package public

import (
	"bytes"
	"context"
	"encoding/csv"
	"encoding/json"
	"errors"
	"net/http"
	"strconv"
	"time"

	"github.com/google/uuid"

	"github.com/ahmethakanbesel/smart-campaign-composer/internal/domain/auth"
	"github.com/ahmethakanbesel/smart-campaign-composer/internal/domain/campaign"
	api "github.com/ahmethakanbesel/smart-campaign-composer/internal/gen/publicapi"
	snd "github.com/ahmethakanbesel/smart-campaign-composer/internal/gen/senderapi"
	"github.com/ahmethakanbesel/smart-campaign-composer/internal/platform/tenant"
)

// Sender is what the API needs from the sender service.
type Sender interface {
	Get(ctx context.Context, id uuid.UUID) (map[string]any, error)
	Control(ctx context.Context, id uuid.UUID, action string) (map[string]any, error)
	Messages(ctx context.Context, id uuid.UUID, statuses []string, after *uuid.UUID, limit int) ([]snd.Message, error)
	Retry(ctx context.Context, id uuid.UUID, ids []uuid.UUID) (int, error)
	Breakers(ctx context.Context) ([]snd.Breaker, error)
	SetBreaker(ctx context.Context, channel, mode string) (snd.Breaker, error)
}

var (
	errNotLaunched = errors.New("campaign was not launched")
	errHandingOver = errors.New("campaign is being handed over to the sender")
)

// handoverFailedError is a launched campaign the sender never accepted (DECISIONS.md, 39).
type handoverFailedError struct{ code string }

func (e *handoverFailedError) Error() string { return "handover failed: " + e.code }

// launched loads a campaign the actor may read and returns its dispatch id.
func (s *Server) launched(ctx context.Context, id uuid.UUID, need auth.Permission) (tenant.ID, campaign.Actor, uuid.UUID, error) {
	t, a, err := actorFrom(ctx)
	if err != nil {
		return t, a, uuid.Nil, err
	}
	if !a.Membership.Can(need) {
		return t, a, uuid.Nil, campaign.ErrNotAllowed
	}
	c, err := s.campaigns.Get(ctx, t, a, id)
	if err != nil {
		return t, a, uuid.Nil, err
	}
	switch {
	case c.HandingOver():
		return t, a, uuid.Nil, errHandingOver
	case c.HandoverError() != "":
		return t, a, uuid.Nil, &handoverFailedError{code: c.HandoverError()}
	case c.DispatchID() == nil:
		return t, a, uuid.Nil, errNotLaunched
	}
	if need != auth.ReadCampaigns && !a.Membership.AllowsChannels(c.Plan().Channels) {
		return t, a, uuid.Nil, campaign.ErrNotAllowed
	}
	return t, a, *c.DispatchID(), nil
}

// GetDispatch returns the live numbers of a launched campaign.
func (s *Server) GetDispatch(ctx context.Context, req api.GetDispatchRequestObject) (api.GetDispatchResponseObject, error) {
	_, _, id, err := s.launched(ctx, req.CampaignId, auth.ReadCampaigns)
	if err != nil {
		return nil, err
	}
	d, err := s.sender.Get(ctx, id)
	if err != nil {
		return nil, err
	}
	return api.GetDispatch200JSONResponse(d), nil
}

type liveStream struct {
	run func(w http.ResponseWriter) error
}

func (l liveStream) VisitStreamDispatchResponse(w http.ResponseWriter) error { return l.run(w) }

// StreamDispatch pushes the dispatch every second over server-sent events until it is finished or
// the browser goes away.
func (s *Server) StreamDispatch(ctx context.Context, req api.StreamDispatchRequestObject) (api.StreamDispatchResponseObject, error) {
	_, _, id, err := s.launched(ctx, req.CampaignId, auth.ReadCampaigns)
	if err != nil && !errors.Is(err, errHandingOver) {
		return nil, err
	}
	return liveStream{run: func(w http.ResponseWriter) error {
		w.Header().Set("Content-Type", "text/event-stream")
		w.Header().Set("Cache-Control", "no-cache")
		w.Header().Set("X-Accel-Buffering", "no")
		w.WriteHeader(http.StatusOK)
		rc := http.NewResponseController(w)
		_ = rc.SetWriteDeadline(timeZero)
		s.metrics.sse.Inc()
		defer s.metrics.sse.Dec()
		tick := time.NewTicker(time.Second)
		defer tick.Stop()
		send := func(event string, v any) bool {
			b, _ := json.Marshal(v) // plain values
			if _, err := w.Write([]byte("event: " + event + "\ndata: " + string(b) + "\n\n")); err != nil {
				return false
			}
			_ = rc.Flush()
			return true
		}
		// While the handover job runs, say so and wait for the dispatch to exist.
		for id == uuid.Nil {
			if !send("handover", map[string]string{"status": "pending"}) {
				return nil
			}
			select {
			case <-ctx.Done():
				return nil
			case <-tick.C:
			}
			_, _, id, err = s.launched(ctx, req.CampaignId, auth.ReadCampaigns)
			var failed *handoverFailedError
			switch {
			case errors.As(err, &failed):
				send("handover", map[string]string{"status": "failed", "code": failed.code})
				return nil
			case err != nil && !errors.Is(err, errHandingOver):
				return nil // the browser reconnects
			}
		}
		for {
			d, err := s.sender.Get(ctx, id)
			if err != nil {
				return nil // the browser reconnects
			}
			b, _ := json.Marshal(d) // decoded JSON
			if _, err := w.Write([]byte("event: dispatch\ndata: " + string(b) + "\n\n")); err != nil {
				return nil
			}
			_ = rc.Flush()
			select {
			case <-ctx.Done():
				return nil
			case <-tick.C:
			}
		}
	}}, nil
}

// ControlDispatch pauses, resumes or cancels a running send.
func (s *Server) ControlDispatch(ctx context.Context, req api.ControlDispatchRequestObject) (api.ControlDispatchResponseObject, error) {
	t, a, id, err := s.launched(ctx, req.CampaignId, auth.LaunchCampaign)
	if err != nil {
		return nil, err
	}
	d, err := s.sender.Control(ctx, id, string(req.Action))
	if err != nil {
		return nil, err
	}
	s.audit.Record(ctx, t, a.UserID, "dispatch."+string(req.Action), "campaign", req.CampaignId.String(), nil)
	return api.ControlDispatch200JSONResponse(d), nil
}

// ListMessages lists messages of the send.
func (s *Server) ListMessages(ctx context.Context, req api.ListMessagesRequestObject) (api.ListMessagesResponseObject, error) {
	_, _, id, err := s.launched(ctx, req.CampaignId, auth.ReadCampaigns)
	if err != nil {
		return nil, err
	}
	var statuses []string
	if req.Params.Status != nil {
		statuses = *req.Params.Status
	}
	limit := 100
	if req.Params.Limit != nil {
		limit = *req.Params.Limit
	}
	msgs, err := s.sender.Messages(ctx, id, statuses, req.Params.After, limit)
	if err != nil {
		return nil, err
	}
	out := api.ListMessages200JSONResponse{Messages: make([]api.Message, 0, len(msgs))}
	for _, m := range msgs {
		out.Messages = append(out.Messages, api.Message{
			Id: m.Id, CustomerId: m.CustomerId, Channel: m.Channel, Language: m.Language, Variant: m.Variant,
			Status: string(m.Status), SkipReason: m.SkipReason, Attempts: m.Attempts, LastError: m.LastError, UpdatedAt: m.UpdatedAt,
		})
	}
	return out, nil
}

// ExportFailed returns failed and dead messages as CSV and writes the export to the audit log. Contacts
// are not included.
func (s *Server) ExportFailed(ctx context.Context, req api.ExportFailedRequestObject) (api.ExportFailedResponseObject, error) {
	t, a, id, err := s.launched(ctx, req.CampaignId, auth.ReadCampaigns)
	if err != nil {
		return nil, err
	}
	var buf bytes.Buffer
	w := csv.NewWriter(&buf)
	_ = w.Write([]string{"message_id", "customer_id", "channel", "language", "variant", "status", "attempts", "last_error", "updated_at"})
	var after *uuid.UUID
	rows := 0
	for {
		msgs, err := s.sender.Messages(ctx, id, []string{"failed", "dead"}, after, 1000)
		if err != nil {
			return nil, err
		}
		for _, m := range msgs {
			lastErr := ""
			if m.LastError != nil {
				lastErr = *m.LastError
			}
			_ = w.Write([]string{m.Id.String(), strconv.FormatUint(m.CustomerId, 10), m.Channel, m.Language, m.Variant,
				string(m.Status), strconv.Itoa(m.Attempts), lastErr, m.UpdatedAt.Format(time.RFC3339)})
		}
		rows += len(msgs)
		if len(msgs) < 1000 {
			break
		}
		last := msgs[len(msgs)-1].Id
		after = &last
	}
	w.Flush()
	s.audit.Record(ctx, t, a.UserID, "messages.exported", "campaign", req.CampaignId.String(), map[string]any{"rows": rows})
	return api.ExportFailed200TextcsvResponse{Body: &buf, ContentLength: int64(buf.Len())}, nil
}

// RetryMessages queues failed messages again.
func (s *Server) RetryMessages(ctx context.Context, req api.RetryMessagesRequestObject) (api.RetryMessagesResponseObject, error) {
	t, a, id, err := s.launched(ctx, req.CampaignId, auth.LaunchCampaign)
	if err != nil {
		return nil, err
	}
	n, err := s.sender.Retry(ctx, id, req.Body.MessageIds)
	if err != nil {
		return nil, err
	}
	s.audit.Record(ctx, t, a.UserID, "messages.retried", "campaign", req.CampaignId.String(), map[string]any{"queued": n})
	return api.RetryMessages200JSONResponse{Queued: n}, nil
}

// ListBreakers shows the provider breakers.
func (s *Server) ListBreakers(ctx context.Context, _ api.ListBreakersRequestObject) (api.ListBreakersResponseObject, error) {
	if _, _, err := actorFrom(ctx); err != nil {
		return nil, err
	}
	bs, err := s.sender.Breakers(ctx)
	if err != nil {
		return nil, err
	}
	out := api.ListBreakers200JSONResponse{Breakers: make([]api.Breaker, 0, len(bs))}
	for _, b := range bs {
		out.Breakers = append(out.Breakers, toAPIBreaker(b))
	}
	return out, nil
}

// SetBreaker forces a breaker (admins only, audited).
func (s *Server) SetBreaker(ctx context.Context, req api.SetBreakerRequestObject) (api.SetBreakerResponseObject, error) {
	t, a, err := actorFrom(ctx)
	if err != nil {
		return nil, err
	}
	if !a.Membership.Can(auth.ManageBreakers) {
		return nil, campaign.ErrNotAllowed
	}
	b, err := s.sender.SetBreaker(ctx, string(req.Channel), string(req.Body.Mode))
	if err != nil {
		return nil, err
	}
	s.audit.Record(ctx, t, a.UserID, "breaker.set", "breaker", string(req.Channel), map[string]any{"mode": req.Body.Mode})
	return api.SetBreaker200JSONResponse(toAPIBreaker(b)), nil
}

func toAPIBreaker(b snd.Breaker) api.Breaker {
	return api.Breaker{Channel: b.Channel, State: api.BreakerState(b.State), Mode: api.BreakerMode(b.Mode), OpenUntil: b.OpenUntil}
}
