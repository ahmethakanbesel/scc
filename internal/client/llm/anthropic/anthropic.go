// Package anthropic implements composer.LLM with the official Go SDK. The mock LLM speaks the same
// Messages API, so pointing the base URL at it is all a test or demo needs (DECISIONS.md, 9).
package anthropic

import (
	"context"
	"strings"
	"time"

	sdk "github.com/anthropics/anthropic-sdk-go/v2"
	"github.com/anthropics/anthropic-sdk-go/v2/option"
	"github.com/anthropics/anthropic-sdk-go/v2/shared/constant"

	"github.com/ahmethakanbesel/smart-campaign-composer/internal/domain/composer"
)

var _ composer.LLM = (*Client)(nil)

// Options configure the client.
type Options struct {
	APIKey     string
	BaseURL    string // empty uses the real API
	MaxRetries int
	Timeout    time.Duration
	// Fallbacks is "default" to opt into the server-side refusal fallback, or empty (DECISIONS.md, 35).
	Fallbacks string
}

// Client calls the Messages API.
type Client struct {
	sdk       sdk.Client
	fallbacks string
	now       func() time.Time
}

// ScenarioHeader selects a mock LLM scenario; the real API ignores it and it is only sent when set.
const ScenarioHeader = "X-Mock-Scenario"

// New returns a client.
func New(o Options, now func() time.Time) *Client {
	opts := []option.RequestOption{option.WithAPIKey(o.APIKey), option.WithMaxRetries(o.MaxRetries), option.WithRequestTimeout(o.Timeout)}
	if o.BaseURL != "" {
		opts = append(opts, option.WithBaseURL(o.BaseURL))
	}
	return &Client{sdk: sdk.NewClient(opts...), fallbacks: o.Fallbacks, now: now}
}

func (c *Client) params(req composer.Request) (sdk.BetaMessageNewParams, []option.RequestOption) {
	msgs := make([]sdk.BetaMessageParam, 0, len(req.Messages))
	for _, m := range req.Messages {
		block := sdk.NewBetaTextBlock(m.Text)
		if m.Role == composer.Assistant {
			msgs = append(msgs, sdk.BetaMessageParam{OfAssistant: &sdk.BetaAssistantMessageParam{Content: []sdk.BetaContentBlockParamUnion{block}}})
			continue
		}
		msgs = append(msgs, sdk.NewBetaUserMessage(block))
	}
	p := sdk.BetaMessageNewParams{
		Model:     req.Model,
		MaxTokens: req.MaxTokens,
		Messages:  msgs,
		// The system prompt is identical between calls of the same kind; cache it.
		System:       []sdk.BetaTextBlockParam{{Text: req.System, CacheControl: sdk.NewBetaCacheControlEphemeralParam()}},
		OutputConfig: sdk.BetaOutputConfigParam{Effort: sdk.BetaOutputConfigEffort(req.Effort)},
	}
	if c.fallbacks == "default" {
		p.Fallbacks = sdk.BetaFallbacksParamUnion{OfDefault: constant.ValueOf[constant.Default]()}
		p.Betas = append(p.Betas, sdk.AnthropicBetaServerSideFallback2026_07_01)
	}
	var opts []option.RequestOption
	if req.Scenario != "" {
		opts = append(opts, option.WithHeader(ScenarioHeader, req.Scenario))
	}
	return p, opts
}

// Generate sends one request and waits for the whole reply.
func (c *Client) Generate(ctx context.Context, req composer.Request) (composer.Response, error) {
	p, opts := c.params(req)
	start := c.now()
	msg, err := c.sdk.Beta.Messages.New(ctx, p, opts...)
	if err != nil {
		return composer.Response{}, err
	}
	resp := toResponse(msg)
	resp.Latency = c.now().Sub(start)
	return resp, nil
}

// Stream sends one request and passes text to onText as it arrives.
func (c *Client) Stream(ctx context.Context, req composer.Request, onText func(string) error) (composer.Response, error) {
	p, opts := c.params(req)
	start := c.now()
	stream := c.sdk.Beta.Messages.NewStreaming(ctx, p, opts...)
	defer func() { _ = stream.Close() }()
	var msg sdk.BetaMessage
	var ttft time.Duration
	for stream.Next() {
		ev := stream.Current()
		if err := msg.Accumulate(ev); err != nil {
			return composer.Response{}, err
		}
		delta, ok := ev.AsAny().(sdk.BetaRawContentBlockDeltaEvent)
		if !ok {
			continue
		}
		text, ok := delta.Delta.AsAny().(sdk.BetaTextDelta)
		if !ok || text.Text == "" {
			continue
		}
		if ttft == 0 {
			ttft = c.now().Sub(start)
		}
		if err := onText(text.Text); err != nil {
			return composer.Response{}, err
		}
	}
	if err := stream.Err(); err != nil {
		return composer.Response{}, err
	}
	resp := toResponse(&msg)
	resp.Latency, resp.TTFT = c.now().Sub(start), ttft
	return resp, nil
}

func toResponse(msg *sdk.BetaMessage) composer.Response {
	var b strings.Builder
	for _, block := range msg.Content {
		if t, ok := block.AsAny().(sdk.BetaTextBlock); ok {
			b.WriteString(t.Text)
		}
	}
	return composer.Response{
		Text:            b.String(),
		StopReason:      string(msg.StopReason),
		Model:           msg.Model,
		InputTokens:     msg.Usage.InputTokens,
		OutputTokens:    msg.Usage.OutputTokens,
		CacheReadTokens: msg.Usage.CacheReadInputTokens,
	}
}
