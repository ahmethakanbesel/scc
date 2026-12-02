// Package senderclient hands approved campaigns to the sender and reads their progress. Each call
// carries a signed internal token with the tenant from the context.
package senderclient

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"strconv"
	"time"

	"github.com/google/uuid"

	"github.com/ahmethakanbesel/smart-campaign-composer/internal/api/campaign"
	"github.com/ahmethakanbesel/smart-campaign-composer/internal/api/settings"
	snd "github.com/ahmethakanbesel/smart-campaign-composer/internal/gen/senderapi"
	"github.com/ahmethakanbesel/smart-campaign-composer/internal/platform/internaltoken"
	"github.com/ahmethakanbesel/smart-campaign-composer/internal/platform/tenant"
)

var _ campaign.Dispatcher = (*Client)(nil)

// SettingsSource reads tenant settings.
type SettingsSource interface {
	Get(ctx context.Context, t tenant.ID) (settings.Settings, error)
}

// Client is the sender client.
type Client struct {
	api      *snd.ClientWithResponses
	settings SettingsSource
	now      func() time.Time
}

// New returns a client.
func New(baseURL string, signer *internaltoken.Signer, hc *http.Client, st SettingsSource, now func() time.Time) (*Client, error) {
	api, err := snd.NewClientWithResponses(baseURL,
		snd.WithHTTPClient(hc),
		snd.WithRequestEditorFn(func(ctx context.Context, req *http.Request) error {
			t, err := tenant.From(ctx)
			if err != nil {
				return err
			}
			req.Header.Set("Authorization", "Bearer "+signer.Sign(t, "api"))
			return nil
		}))
	return &Client{api: api, settings: st, now: now}, err
}

// StatusError is a response the api passes on.
type StatusError struct {
	Status int
	Code   string
}

func (e *StatusError) Error() string { return fmt.Sprintf("sender: %d %s", e.Status, e.Code) }

func fail(r *http.Response, body []byte) *StatusError {
	var e struct {
		Code string `json:"code"`
	}
	_ = json.Unmarshal(body, &e)
	return &StatusError{Status: r.StatusCode, Code: e.Code}
}

// Dispatch creates the campaign's dispatch. The sender makes it once per campaign.
func (c *Client) Dispatch(ctx context.Context, t tenant.ID, cp *campaign.Campaign) (uuid.UUID, error) {
	st, err := c.settings.Get(ctx, t)
	if err != nil {
		return uuid.Nil, err
	}
	plan := cp.Plan()
	var segment map[string]any
	if err := json.Unmarshal(plan.Segment, &segment); err != nil {
		return uuid.Nil, err
	}
	body := snd.CreateDispatchJSONRequestBody{
		CampaignId: cp.ID(), Name: cp.State().Name, Segment: segment, Languages: cp.Languages(),
		FallbackLanguage: st.Fallback, Timezone: st.Timezone, SendAt: c.now().UTC(), CampaignVars: map[string]string{},
	}
	if plan.Schedule != nil {
		body.SendAt = plan.Schedule.SendAt
	}
	if st.QuietStart != "" {
		qs, qe := st.QuietStart, st.QuietEnd
		body.QuietHoursStart, body.QuietHoursEnd = &qs, &qe
	}
	for _, ch := range plan.Channels {
		body.Channels = append(body.Channels, snd.Channel(ch))
	}
	mode := snd.All
	if plan.FirstAvailable() {
		mode = snd.FirstAvailable
	}
	body.ChannelMode = &mode
	for _, v := range plan.Variants {
		body.Variants = append(body.Variants, snd.Variant{Key: v.Key, Weight: v.Weight})
	}
	for _, lang := range cp.Languages() {
		if d := plan.CampaignVars.Discount; d != nil {
			body.CampaignVars["discount."+lang] = Discount(lang, *d)
		}
		if code := plan.CampaignVars.CouponCode; code != "" {
			body.CampaignVars["coupon_code."+lang] = code
		}
		if exp := plan.CampaignVars.ExpiryDate; exp != "" {
			body.CampaignVars["expiry_date."+lang] = Date(lang, exp)
		}
	}
	for _, p := range cp.Pieces() {
		body.Pieces = append(body.Pieces, snd.Piece{Channel: snd.Channel(p.Channel), Language: p.Language, Variant: p.Variant, Fields: p.Fields})
	}
	resp, err := c.api.CreateDispatchWithResponse(ctx, body)
	if err != nil {
		return uuid.Nil, err
	}
	if resp.JSON200 == nil {
		err := fail(resp.HTTPResponse, resp.Body)
		switch resp.StatusCode() {
		case http.StatusBadRequest, http.StatusRequestEntityTooLarge, http.StatusUnprocessableEntity:
			// The request itself is wrong; sending it again won't help (DECISIONS.md, 39).
			return uuid.Nil, &campaign.RejectedError{Code: err.Code}
		}
		return uuid.Nil, err
	}
	return resp.JSON200.Id, nil
}

// Discount formats a percentage: "%30" in Turkish, "30%" otherwise.
func Discount(lang string, pct int) string {
	if lang == "tr" {
		return "%" + strconv.Itoa(pct)
	}
	return strconv.Itoa(pct) + "%"
}

var trMonths = []string{"Ocak", "Şubat", "Mart", "Nisan", "Mayıs", "Haziran", "Temmuz", "Ağustos", "Eylül", "Ekim", "Kasım", "Aralık"}

// Date formats a YYYY-MM-DD date: "7 Aralık" in Turkish, "Dec 7" otherwise.
func Date(lang, iso string) string {
	d, err := time.Parse(time.DateOnly, iso)
	if err != nil {
		return iso
	}
	if lang == "tr" {
		return strconv.Itoa(d.Day()) + " " + trMonths[d.Month()-1]
	}
	return d.Format("Jan 2")
}

// Get returns the dispatch as JSON for the browser.
func (c *Client) Get(ctx context.Context, id uuid.UUID) (map[string]any, error) {
	resp, err := c.api.GetDispatchWithResponse(ctx, id)
	if err != nil {
		return nil, err
	}
	if resp.JSON200 == nil {
		return nil, fail(resp.HTTPResponse, resp.Body)
	}
	var out map[string]any
	return out, json.Unmarshal(resp.Body, &out)
}

// Control pauses, resumes or cancels.
func (c *Client) Control(ctx context.Context, id uuid.UUID, action string) (map[string]any, error) {
	resp, err := c.api.ControlDispatchWithResponse(ctx, id, snd.ControlDispatchParamsAction(action))
	if err != nil {
		return nil, err
	}
	if resp.JSON200 == nil {
		return nil, fail(resp.HTTPResponse, resp.Body)
	}
	var out map[string]any
	return out, json.Unmarshal(resp.Body, &out)
}

// Messages lists messages.
func (c *Client) Messages(ctx context.Context, id uuid.UUID, statuses []string, after *uuid.UUID, limit int) ([]snd.Message, error) {
	params := &snd.ListMessagesParams{After: after, Limit: &limit}
	if len(statuses) > 0 {
		st := make([]snd.MessageStatus, len(statuses))
		for i, s := range statuses {
			st[i] = snd.MessageStatus(s)
		}
		params.Status = &st
	}
	resp, err := c.api.ListMessagesWithResponse(ctx, id, params)
	if err != nil {
		return nil, err
	}
	if resp.JSON200 == nil {
		return nil, fail(resp.HTTPResponse, resp.Body)
	}
	return resp.JSON200.Messages, nil
}

// Retry queues messages again.
func (c *Client) Retry(ctx context.Context, id uuid.UUID, ids []uuid.UUID) (int, error) {
	resp, err := c.api.RetryMessagesWithResponse(ctx, id, snd.RetryMessagesJSONRequestBody{MessageIds: ids})
	if err != nil {
		return 0, err
	}
	if resp.JSON200 == nil {
		return 0, fail(resp.HTTPResponse, resp.Body)
	}
	return resp.JSON200.Queued, nil
}

// Breakers lists the breakers.
func (c *Client) Breakers(ctx context.Context) ([]snd.Breaker, error) {
	resp, err := c.api.ListBreakersWithResponse(ctx)
	if err != nil {
		return nil, err
	}
	if resp.JSON200 == nil {
		return nil, fail(resp.HTTPResponse, resp.Body)
	}
	return resp.JSON200.Breakers, nil
}

// SetBreaker changes a breaker's mode.
func (c *Client) SetBreaker(ctx context.Context, channel, mode string) (snd.Breaker, error) {
	resp, err := c.api.SetBreakerWithResponse(ctx, snd.Channel(channel), snd.SetBreakerJSONRequestBody{Mode: snd.SetBreakerJSONBodyMode(mode)})
	if err != nil {
		return snd.Breaker{}, err
	}
	if resp.JSON200 == nil {
		return snd.Breaker{}, fail(resp.HTTPResponse, resp.Body)
	}
	return *resp.JSON200, nil
}

// Suppress records an opt-out for a customer and channel.
func (c *Client) Suppress(ctx context.Context, customer uint64, channel, reason string) error {
	resp, err := c.api.SuppressWithResponse(ctx, snd.SuppressJSONRequestBody{Suppressions: []snd.Suppression{
		{CustomerId: customer, Channel: snd.Channel(channel), Reason: reason},
	}})
	if err != nil {
		return err
	}
	if resp.JSON200 == nil {
		return fail(resp.HTTPResponse, resp.Body)
	}
	return nil
}
