package mockprovider

import (
	"time"

	"github.com/ahmethakanbesel/smart-campaign-composer/internal/platform/config"
)

// Config is the mock provider configuration. Rates are between 0 and 1.
type Config struct {
	config.Server

	ErrorRate            float64       `env:"MOCK_ERROR_RATE" default:"0.05" test:"0" desc:"5xx responses"`
	RateLimitRate        float64       `env:"MOCK_RATE_LIMIT_RATE" default:"0.03" test:"0" desc:"429 responses"`
	RetryAfter           time.Duration `env:"MOCK_RETRY_AFTER" default:"2s" test:"10ms" desc:"Retry-After on a 429"`
	TimeoutRate          float64       `env:"MOCK_TIMEOUT_RATE" default:"0.01" test:"0" desc:"Replies slower than the client timeout"`
	AuthFailureRate      float64       `env:"MOCK_AUTH_FAILURE_RATE" default:"0" desc:"For the systemic-error demo"`
	InvalidRecipientRate float64       `env:"MOCK_INVALID_RECIPIENT_RATE" default:"0.01" test:"0" desc:"Permanent errors for one recipient"`
	LatencyMin           time.Duration `env:"MOCK_LATENCY_MIN" default:"20ms" test:"0s"`
	LatencyMax           time.Duration `env:"MOCK_LATENCY_MAX" default:"300ms" test:"0s"`
	CallbackURL          string        `env:"MOCK_CALLBACK_URL" default:"http://sender:8080/callbacks"`
	CallbackSigningKey   string        `env:"MOCK_CALLBACK_SIGNING_KEY" default:"dev-callback-key" desc:"Must match the sender's CALLBACK_SIGNING_KEY"`
	DeliveryDelayMax     time.Duration `env:"MOCK_DELIVERY_DELAY_MAX" default:"10s" test:"0s"`
	DeliveredRate        float64       `env:"MOCK_DELIVERED_RATE" default:"0.95"`
	OpenRate             float64       `env:"MOCK_OPEN_RATE" default:"0.30"`
	ClickRate            float64       `env:"MOCK_CLICK_RATE" default:"0.05"`
	StopRate             float64       `env:"MOCK_SMS_STOP_RATE" default:"0.005" test:"0" desc:"SMS recipients who reply with the opt-out keyword"`
	VariantSkew          float64       `env:"MOCK_VARIANT_SKEW" default:"0.2" test:"0" desc:"Makes variants perform differently"`
	APIKey               string        `env:"PROVIDER_API_KEY" default:"dev-provider-key" desc:"Key the sender must present"`
}
