// Package providerclient sends messages to the SMS/email provider over HTTP and classifies every
// outcome into an error class (DECISIONS.md, 15).
package providerclient

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"strconv"
	"time"

	"github.com/ahmethakanbesel/smart-campaign-composer/internal/sender/delivery"
)

var _ delivery.Provider = (*Client)(nil)

// Client calls POST {base}/v1/messages.
type Client struct {
	base   string
	apiKey string
	http   *http.Client
	now    func() time.Time
}

// New returns a client.
func New(base, apiKey string, timeout time.Duration, now func() time.Time) *Client {
	return &Client{base: base, apiKey: apiKey, http: &http.Client{Timeout: timeout}, now: now}
}

type sendBody struct {
	Channel string            `json:"channel"`
	To      string            `json:"to"`
	Subject string            `json:"subject,omitempty"`
	Preview string            `json:"preview,omitempty"`
	Text    string            `json:"text,omitempty"`
	HTML    string            `json:"html,omitempty"`
	Headers map[string]string `json:"headers,omitempty"`
	Ref     string            `json:"ref"`
	Variant string            `json:"variant,omitempty"`
}

// Send sends one message.
func (c *Client) Send(ctx context.Context, req delivery.Request) delivery.Result {
	start := c.now()
	body, _ := json.Marshal(sendBody{ // plain struct
		Channel: req.Channel, To: req.To, Subject: req.Subject, Preview: req.Preview, Text: req.Text, HTML: req.HTML,
		Headers: unsubscribeHeaders(req.Unsubscribe), Ref: req.Ref, Variant: req.Variant,
	})
	hr, err := http.NewRequestWithContext(ctx, http.MethodPost, c.base+"/v1/messages", bytes.NewReader(body))
	if err != nil {
		return delivery.Result{Class: delivery.Systemic, Error: err.Error()}
	}
	hr.Header.Set("Content-Type", "application/json")
	hr.Header.Set("Authorization", "Bearer "+c.apiKey)
	hr.Header.Set("Idempotency-Key", req.IdempotencyKey)
	resp, err := c.http.Do(hr)
	res := delivery.Result{Duration: c.now().Sub(start)}
	if err != nil {
		// Timeouts and connection errors: the outcome is unknown, so retry with the same key.
		res.Class, res.Error = delivery.Retryable, errorText(err)
		return res
	}
	defer func() { _ = resp.Body.Close() }()
	raw, _ := io.ReadAll(io.LimitReader(resp.Body, 64<<10))
	res.HTTPStatus = resp.StatusCode
	var parsed struct {
		ID   string `json:"id"`
		Code string `json:"code"`
	}
	_ = json.Unmarshal(raw, &parsed)
	res.ProviderMessageID, res.Error = parsed.ID, parsed.Code
	res.Class = Classify(resp.StatusCode, parsed.Code)
	if resp.StatusCode == http.StatusTooManyRequests {
		res.RetryAfter = RetryAfter(resp.Header.Get("Retry-After"), c.now())
	}
	if res.Error == "" && res.Class != delivery.Success {
		res.Error = "http_" + strconv.Itoa(resp.StatusCode)
	}
	return res
}

// Classify maps a provider response to an error class.
func Classify(status int, code string) delivery.Class {
	switch {
	case status >= 200 && status < 300:
		return delivery.Success
	case status == http.StatusRequestTimeout, status == http.StatusTooManyRequests, status >= 500:
		return delivery.Retryable
	case status == http.StatusUnauthorized, status == http.StatusForbidden:
		return delivery.Systemic
	case code == "invalid_recipient", code == "mailbox_rejected", status == http.StatusUnprocessableEntity:
		return delivery.Permanent
	}
	return delivery.Permanent // other 4xx: our request is wrong for this message; retrying won't help
}

// RetryAfter reads a Retry-After header in seconds or as an HTTP date.
func RetryAfter(h string, now time.Time) time.Duration {
	if h == "" {
		return 0
	}
	if secs, err := strconv.ParseFloat(h, 64); err == nil && secs >= 0 {
		return time.Duration(secs * float64(time.Second))
	}
	if t, err := http.ParseTime(h); err == nil {
		return max(t.Sub(now), 0)
	}
	return 0
}

func errorText(err error) string {
	var ne interface{ Timeout() bool }
	if errors.As(err, &ne) && ne.Timeout() {
		return "timeout"
	}
	return "connection_error"
}

// unsubscribeHeaders are the one-click unsubscribe headers of RFC 8058 for an email.
func unsubscribeHeaders(link string) map[string]string {
	if link == "" {
		return nil
	}
	return map[string]string{"List-Unsubscribe": "<" + link + ">", "List-Unsubscribe-Post": "List-Unsubscribe=One-Click"}
}
