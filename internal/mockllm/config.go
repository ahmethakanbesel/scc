package mockllm

import (
	"time"

	"github.com/ahmethakanbesel/smart-campaign-composer/internal/platform/config"
)

// Config is the mock LLM configuration.
type Config struct {
	config.Server

	TokenDelay      time.Duration `env:"MOCKLLM_TOKEN_DELAY" default:"15ms" test:"0s" desc:"Streaming speed"`
	DefaultScenario string        `env:"MOCKLLM_DEFAULT_SCENARIO" default:"valid" desc:"valid, invalid_json, schema_error, refusal or slow"`
}
