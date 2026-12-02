package api

import (
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/ahmethakanbesel/smart-campaign-composer/internal/platform/config"
)

// Config is the api service configuration.
type Config struct {
	config.Server
	config.Internal
	config.Breaker
	config.Valkey

	DatabaseURL        string `env:"DATABASE_URL" default:"postgres://scc_app:scc@postgres:5432/api?sslmode=disable" required:"prod" desc:"Connects as scc_app (not the owner, no BYPASSRLS)"`
	MigrateDatabaseURL string `env:"MIGRATE_DATABASE_URL" default:"postgres://scc_owner:scc@postgres:5432/api?sslmode=disable" required:"prod" desc:"Used only by the migrate command; owns the tables"`
	DatabaseMaxConns   int32  `env:"DATABASE_MAX_CONNS" default:"20"`
	DatabaseMinConns   int32  `env:"DATABASE_MIN_CONNS" default:"2"`

	PublicBaseURL   string        `env:"PUBLIC_BASE_URL" default:"http://localhost:8080"`
	SessionSecret   string        `env:"SESSION_SECRET" test:"test-session-secret" required:"prod" desc:"Generated at start when empty (dev)"`
	SessionTTL      time.Duration `env:"SESSION_TTL" default:"12h"`
	CookieSecure    bool          `env:"COOKIE_SECURE" default:"false" prod:"true"`
	SegmentationURL string        `env:"SEGMENTATION_URL" default:"http://segmentation:8080"`
	SenderURL       string        `env:"SENDER_URL" default:"http://sender:8080"`

	LLMProvider             string        `env:"LLM_PROVIDER" default:"anthropic"`
	AnthropicAPIKey         string        `env:"ANTHROPIC_API_KEY" required:"prod" desc:"Read from .env"`
	AnthropicBaseURL        string        `env:"ANTHROPIC_BASE_URL" desc:"Overrides the endpoint; empty means the real API with a key, the mock LLM without one"`
	MockLLMURL              string        `env:"MOCK_LLM_URL" default:"http://mockllm:8080" prod:"" desc:"Used when ANTHROPIC_API_KEY is empty"`
	LLMModelPlan            string        `env:"LLM_MODEL_PLAN" default:"claude-sonnet-5-5" desc:"Model for plan extraction"`
	LLMModelContent         string        `env:"LLM_MODEL_CONTENT" default:"claude-sonnet-5-5" desc:"Model for content generation"`
	LLMEffortPlan           string        `env:"LLM_EFFORT_PLAN" default:"medium" desc:"low, medium or high"`
	LLMEffortContent        string        `env:"LLM_EFFORT_CONTENT" default:"low" desc:"low, medium or high"`
	LLMFallbacks            string        `env:"LLM_FALLBACKS" default:"default" desc:"Server-side refusal fallback; empty turns it off"`
	LLMMaxTokens            int64         `env:"LLM_MAX_TOKENS" default:"16000"`
	LLMTimeout              time.Duration `env:"LLM_TIMEOUT" default:"120s" test:"5s"`
	LLMSDKMaxRetries        int           `env:"LLM_SDK_MAX_RETRIES" default:"2" test:"0" desc:"SDK retries (network, 429, 5xx)"`
	LLMValidationMaxRetries int           `env:"LLM_VALIDATION_MAX_RETRIES" default:"2" desc:"Retries when output fails our checks"`
	LLMMaxConcurrency       int           `env:"LLM_MAX_CONCURRENCY" default:"4" desc:"Content calls in parallel"`
	LLMCallsRetention       time.Duration `env:"LLM_CALLS_RETENTION" default:"720h"`

	IdempotencyTTL           time.Duration `env:"IDEMPOTENCY_TTL" default:"24h"`
	UnsubscribeSigningKey    string        `env:"UNSUBSCRIBE_SIGNING_KEY" default:"dev-unsubscribe-key" required:"prod"`
	UnsubscribeRatePerMinute int           `env:"UNSUBSCRIBE_RATE_PER_MINUTE" default:"30" desc:"Per IP"`
	MaxVariants              int           `env:"MAX_VARIANTS" default:"10" desc:"Also goes into the LLM schema"`

	OutboxWorkers     int           `env:"OUTBOX_WORKERS" default:"4" desc:"Launch handover jobs in parallel (DECISIONS.md, 39)"`
	OutboxMaxAttempts int           `env:"OUTBOX_MAX_ATTEMPTS" default:"25" test:"3" desc:"Handover attempts before the campaign is marked as not handed over"`
	OutboxBackoffBase time.Duration `env:"OUTBOX_BACKOFF_BASE" default:"1s" test:"10ms"`
	OutboxBackoffMax  time.Duration `env:"OUTBOX_BACKOFF_MAX" default:"5m" test:"100ms"`
}

var efforts = []string{"low", "medium", "high"}

// Validate checks values that tags can't express.
func (c *Config) Validate(stage config.Stage) error {
	var errs []error
	if !slices.Contains(efforts, c.LLMEffortPlan) {
		errs = append(errs, fmt.Errorf("LLM_EFFORT_PLAN: %q is not one of %v", c.LLMEffortPlan, efforts))
	}
	if !slices.Contains(efforts, c.LLMEffortContent) {
		errs = append(errs, fmt.Errorf("LLM_EFFORT_CONTENT: %q is not one of %v", c.LLMEffortContent, efforts))
	}
	if c.MaxVariants < 1 || c.MaxVariants > 26 {
		errs = append(errs, fmt.Errorf("MAX_VARIANTS: %d is outside 1..26", c.MaxVariants))
	}
	if stage == config.Prod && strings.Contains(c.LLMBaseURL(), "mockllm") {
		errs = append(errs, errors.New("ANTHROPIC_BASE_URL: a mock is not allowed in prod"))
	}
	return errors.Join(errs...)
}

// LLMBaseURL is the endpoint the Anthropic adapter calls. ANTHROPIC_BASE_URL wins when set; otherwise
// a key means the real Claude API (empty) and no key means the mock LLM, so setting only the key in .env
// is enough to switch.
func (c *Config) LLMBaseURL() string {
	switch {
	case c.AnthropicBaseURL != "":
		return c.AnthropicBaseURL
	case c.AnthropicAPIKey != "":
		return ""
	default:
		return c.MockLLMURL
	}
}
