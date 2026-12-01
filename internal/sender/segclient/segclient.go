// Package segclient reads frozen segments from the segmentation service. Calls are idempotent, so
// short failures are retried in the call (retry-go); longer ones are left to the job (DECISIONS.md, 15).
package segclient

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"time"

	"github.com/avast/retry-go/v5"
	"github.com/google/uuid"

	seg "github.com/ahmethakanbesel/smart-campaign-composer/internal/gen/segmentationapi"
	"github.com/ahmethakanbesel/smart-campaign-composer/internal/platform/internaltoken"
	"github.com/ahmethakanbesel/smart-campaign-composer/internal/platform/tenant"
	"github.com/ahmethakanbesel/smart-campaign-composer/internal/sender/delivery"
	"github.com/ahmethakanbesel/smart-campaign-composer/internal/sender/fanout"
	"github.com/ahmethakanbesel/smart-campaign-composer/internal/sender/optout"
)

var (
	_ fanout.Members          = (*Client)(nil)
	_ optout.Consent          = (*Client)(nil)
	_ delivery.ConsentChecker = (*Client)(nil)
)

// Retry bounds the in-call retries.
type Retry struct {
	Attempts uint
	Base     time.Duration
	Max      time.Duration
}

// Client is the segmentation client.
type Client struct {
	api   *seg.ClientWithResponses
	retry Retry
}

// New returns a client.
func New(baseURL string, signer *internaltoken.Signer, timeout time.Duration, r Retry) (*Client, error) {
	api, err := seg.NewClientWithResponses(baseURL,
		seg.WithHTTPClient(&http.Client{Timeout: timeout}),
		seg.WithRequestEditorFn(func(ctx context.Context, req *http.Request) error {
			t, err := tenant.From(ctx)
			if err != nil {
				return err
			}
			req.Header.Set("Authorization", "Bearer "+signer.Sign(t, "sender"))
			return nil
		}))
	return &Client{api: api, retry: r}, err
}

// statusError is an unexpected response; 5xx ones are retried.
type statusError struct {
	op     string
	status int
	body   string
}

func (e *statusError) Error() string {
	return fmt.Sprintf("segmentation %s: %d %s", e.op, e.status, e.body)
}

func (c *Client) do(ctx context.Context, fn func() error) error {
	return retry.New(
		retry.Context(ctx), retry.Attempts(max(c.retry.Attempts, 1)), retry.Delay(c.retry.Base), retry.MaxDelay(c.retry.Max),
		retry.DelayType(retry.FullJitterBackoffDelay), retry.LastErrorOnly(true),
		retry.RetryIf(func(err error) bool {
			var se *statusError
			if ok := asStatus(err, &se); ok {
				return se.status >= 500
			}
			return true // network errors
		}),
	).Do(fn)
}

func asStatus(err error, target **statusError) bool {
	se, ok := err.(*statusError) //nolint:errorlint // returned unwrapped by this package
	if ok {
		*target = se
	}
	return ok
}

// Snapshot requests the snapshot (idempotent) and returns its status.
func (c *Client) Snapshot(ctx context.Context, t tenant.ID, id uuid.UUID, segment json.RawMessage, asOf time.Time) (string, map[string]int64, error) {
	ctx = tenant.With(ctx, t)
	var rule seg.Rule
	if err := json.Unmarshal(segment, &rule); err != nil {
		return "", nil, err
	}
	var out *seg.Snapshot
	err := c.do(ctx, func() error {
		resp, err := c.api.CreateSnapshotWithResponse(ctx, seg.CreateSnapshotJSONRequestBody{SnapshotId: id, Rule: rule, AsOf: asOf})
		if err != nil {
			return err
		}
		if resp.JSON202 == nil {
			return &statusError{op: "snapshot", status: resp.StatusCode(), body: string(resp.Body)}
		}
		out = resp.JSON202
		return nil
	})
	if err != nil {
		return "", nil, err
	}
	return string(out.Status), out.Members, nil
}

// Page reads members of a ready snapshot.
func (c *Client) Page(ctx context.Context, t tenant.ID, id uuid.UUID, channel string, after uint64, limit int) (fanout.Page, error) {
	ctx = tenant.With(ctx, t)
	var page fanout.Page
	err := c.do(ctx, func() error {
		resp, err := c.api.ListSnapshotMembersWithResponse(ctx, id, &seg.ListSnapshotMembersParams{Channel: seg.Channel(channel), After: &after, Limit: &limit})
		if err != nil {
			return err
		}
		if resp.JSON200 == nil {
			return &statusError{op: "members", status: resp.StatusCode(), body: string(resp.Body)}
		}
		p := resp.JSON200
		page = fanout.Page{Next: p.NextAfter, Done: p.Done, Members: make([]fanout.Member, 0, len(p.Members))}
		for _, m := range p.Members {
			page.Members = append(page.Members, fanout.Member{
				CustomerID: m.CustomerId, Contact: m.Contact, Language: m.Language, Timezone: m.Timezone,
				Consent: m.Consent != nil && *m.Consent, Variables: m.Variables,
			})
		}
		return nil
	})
	return page, err
}

// Withdraw records that a customer withdrew consent for a channel. The change id is derived from the
// opt-out, so a retried job stores it once.
func (c *Client) Withdraw(ctx context.Context, t tenant.ID, customer uint64, channel, source string, at time.Time) error {
	ctx = tenant.With(ctx, t)
	id := uuid.NewSHA1(t.UUID(), []byte(fmt.Sprintf("optout|%d|%s", customer, channel)))
	key := id.String()
	return c.do(ctx, func() error {
		resp, err := c.api.IngestConsentWithResponse(ctx, &seg.IngestConsentParams{IdempotencyKey: &key}, seg.IngestConsentJSONRequestBody{
			Changes: []seg.ConsentChange{{ChangeId: id, CustomerId: customer, Channel: seg.Channel(channel), Granted: false, Source: &source, ChangedAt: at}},
		})
		if err != nil {
			return err
		}
		if resp.JSON200 == nil || resp.JSON200.Retry > 0 {
			return &statusError{op: "consent", status: resp.StatusCode(), body: string(resp.Body)}
		}
		return nil
	})
}

// HasConsent reads the customer's current consent for a channel.
func (c *Client) HasConsent(ctx context.Context, t tenant.ID, customer uint64, channel string) (bool, error) {
	ctx = tenant.With(ctx, t)
	var ok bool
	err := c.do(ctx, func() error {
		resp, err := c.api.GetConsentWithResponse(ctx, customer)
		if err != nil {
			return err
		}
		if resp.JSON200 == nil {
			return &statusError{op: "consent", status: resp.StatusCode(), body: string(resp.Body)}
		}
		ok = resp.JSON200.Channels[channel]
		return nil
	})
	return ok, err
}
