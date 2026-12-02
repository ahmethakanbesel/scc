// Package recorder wraps any composer.LLM and writes every call to llm_calls and to metrics
// (docs/llm.md). The brief itself is never logged.
package recorder

import (
	"context"
	"encoding/json"
	"errors"
	"log/slog"

	"github.com/google/uuid"
	"github.com/prometheus/client_golang/prometheus"

	"github.com/ahmethakanbesel/smart-campaign-composer/internal/domain/composer"
	"github.com/ahmethakanbesel/smart-campaign-composer/internal/platform/pg"
	"github.com/ahmethakanbesel/smart-campaign-composer/internal/platform/tenant"
)

var _ composer.LLM = (*Recorder)(nil)

// Recorder is the wrapper.
type Recorder struct {
	next     composer.LLM
	db       *pg.DB
	provider string
	log      *slog.Logger
	requests *prometheus.CounterVec
	tokens   *prometheus.CounterVec
	latency  *prometheus.HistogramVec
	ttft     *prometheus.HistogramVec
	retries  *prometheus.CounterVec
}

// New wraps next.
func New(next composer.LLM, db *pg.DB, provider string, reg prometheus.Registerer, log *slog.Logger) *Recorder {
	r := &Recorder{
		next: next, db: db, provider: provider, log: log,
		requests: prometheus.NewCounterVec(prometheus.CounterOpts{Name: "scc_llm_requests_total", Help: "LLM calls by prompt and outcome."}, []string{"prompt", "model", "outcome"}),
		tokens:   prometheus.NewCounterVec(prometheus.CounterOpts{Name: "scc_llm_tokens_total", Help: "LLM tokens by prompt and kind."}, []string{"prompt", "kind"}),
		latency:  prometheus.NewHistogramVec(prometheus.HistogramOpts{Name: "scc_llm_request_duration_seconds", Help: "LLM call duration.", Buckets: prometheus.ExponentialBuckets(0.25, 2, 10)}, []string{"prompt"}),
	}
	r.ttft = prometheus.NewHistogramVec(prometheus.HistogramOpts{Name: "scc_llm_time_to_first_token_seconds", Help: "Time until streamed text starts.",
		Buckets: prometheus.ExponentialBuckets(0.1, 2, 10)}, []string{"prompt"})
	r.retries = prometheus.NewCounterVec(prometheus.CounterOpts{Name: "scc_llm_validation_retries_total", Help: "Calls that retried an answer which failed the checks."}, []string{"prompt"})
	reg.MustRegister(r.requests, r.tokens, r.latency, r.ttft, r.retries)
	return r
}

// Generate calls next and records the call.
func (r *Recorder) Generate(ctx context.Context, req composer.Request) (composer.Response, error) {
	resp, err := r.next.Generate(ctx, req)
	r.record(ctx, req, resp, err)
	return resp, err
}

// Stream calls next and records the call.
func (r *Recorder) Stream(ctx context.Context, req composer.Request, onText func(string) error) (composer.Response, error) {
	resp, err := r.next.Stream(ctx, req, onText)
	r.record(ctx, req, resp, err)
	return resp, err
}

func outcome(resp composer.Response, err error) string {
	switch {
	case errors.Is(err, context.Canceled), errors.Is(err, context.DeadlineExceeded):
		return "timeout"
	case err != nil:
		return "error"
	case resp.StopReason == composer.StopRefusal:
		return "refusal"
	case resp.StopReason == composer.StopMaxTokens:
		return "truncated"
	}
	return "reply" // checked afterwards; invalid replies show up as retries (attempt > 1)
}

func (r *Recorder) record(ctx context.Context, req composer.Request, resp composer.Response, err error) {
	out := outcome(resp, err)
	model := resp.Model
	if model == "" {
		model = req.Model
	}
	r.requests.WithLabelValues(req.Call.PromptID, model, out).Inc()
	r.tokens.WithLabelValues(req.Call.PromptID, "input").Add(float64(resp.InputTokens))
	r.tokens.WithLabelValues(req.Call.PromptID, "output").Add(float64(resp.OutputTokens))
	r.tokens.WithLabelValues(req.Call.PromptID, "cache_read").Add(float64(resp.CacheReadTokens))
	r.latency.WithLabelValues(req.Call.PromptID).Observe(resp.Latency.Seconds())
	if resp.TTFT > 0 {
		r.ttft.WithLabelValues(req.Call.PromptID).Observe(resp.TTFT.Seconds())
	}
	if req.Call.Attempt > 1 {
		r.retries.WithLabelValues(req.Call.PromptID).Inc()
	}

	t, terr := tenant.From(ctx)
	if terr != nil {
		return
	}
	vars, _ := json.Marshal(req.Call.InputVars) // plain values
	var ttft *int64
	if resp.TTFT > 0 {
		ms := resp.TTFT.Milliseconds()
		ttft = &ms
	}
	werr := r.db.InTenant(context.WithoutCancel(ctx), t, func(tx pg.Tx) error {
		id, err := uuid.NewV7()
		if err != nil {
			return err
		}
		_, err = tx.Exec(ctx, `INSERT INTO llm_calls (id, campaign_id, prompt_id, prompt_version, template_hash, schema_hash, provider, model, effort,
			max_tokens, input_vars, raw_output, stop_reason, outcome, attempt, input_tokens, output_tokens, cache_read_tokens, latency_ms, ttft_ms)
			VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11, $12, $13, $14, $15, $16, $17, $18, $19, $20)`,
			id, req.Call.CampaignID, req.Call.PromptID, req.Call.PromptVersion, req.Call.TemplateHash, req.Call.SchemaHash, r.provider,
			model, req.Effort, req.MaxTokens, vars, resp.Text, resp.StopReason, out, req.Call.Attempt,
			resp.InputTokens, resp.OutputTokens, resp.CacheReadTokens, resp.Latency.Milliseconds(), ttft)
		return err
	})
	if werr != nil {
		r.log.ErrorContext(ctx, "llm call not recorded", "error", werr)
	}
}
