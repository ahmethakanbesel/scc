package config

import "time"

// Server holds what every Go service needs: addresses, timeouts and logging.
type Server struct {
	Env             string        `env:"APP_ENV" default:"dev" desc:"dev, test or prod"`
	HTTPAddr        string        `env:"HTTP_ADDR" default:":8080" desc:"API port"`
	AdminAddr       string        `env:"ADMIN_ADDR" default:":9090" desc:"/metrics, /healthz, /readyz, /version"`
	ReadTimeout     time.Duration `env:"HTTP_READ_TIMEOUT" default:"15s"`
	WriteTimeout    time.Duration `env:"HTTP_WRITE_TIMEOUT" default:"30s" desc:"Switched off per request on live-update routes"`
	IdleTimeout     time.Duration `env:"HTTP_IDLE_TIMEOUT" default:"60s"`
	ShutdownTimeout time.Duration `env:"SHUTDOWN_TIMEOUT" default:"20s" desc:"Graceful shutdown"`
	LogLevel        string        `env:"LOG_LEVEL" default:"debug" test:"warn" prod:"info"`
	LogFormat       string        `env:"LOG_FORMAT" default:"text" prod:"json"`
	RandomSeed      int64         `env:"RANDOM_SEED" test:"42" desc:"Makes mocks, seed data and the simulator repeatable; empty is random"`
}

// Internal holds what services that call each other need.
type Internal struct {
	AuthToken      string        `env:"INTERNAL_AUTH_TOKEN" default:"dev-internal-token" required:"prod" desc:"Signs tokens our services send to each other"`
	ClientTimeout  time.Duration `env:"HTTP_CLIENT_TIMEOUT" default:"5s" desc:"Calls between our services"`
	RetryAttempts  uint          `env:"HTTP_RETRY_MAX_ATTEMPTS" default:"3" test:"2"`
	RetryBaseDelay time.Duration `env:"HTTP_RETRY_BASE_DELAY" default:"200ms" test:"10ms"`
	RetryMaxDelay  time.Duration `env:"HTTP_RETRY_MAX_DELAY" default:"2s" test:"50ms"`
	RetryAfterMax  time.Duration `env:"RETRY_AFTER_MAX" default:"15m" test:"1s" desc:"Longest wait accepted from a Retry-After header"`
}

// Breaker configures circuit breakers.
type Breaker struct {
	ConsecutiveFailures uint32        `env:"BREAKER_CONSECUTIVE_FAILURES" default:"5"`
	FailureRatio        float64       `env:"BREAKER_FAILURE_RATIO" default:"0.5"`
	MinRequests         uint32        `env:"BREAKER_MIN_REQUESTS" default:"20"`
	OpenTimeout         time.Duration `env:"BREAKER_OPEN_TIMEOUT" default:"30s" test:"500ms"`
	HalfOpenRequests    uint32        `env:"BREAKER_HALF_OPEN_REQUESTS" default:"3"`
	Shared              bool          `env:"BREAKER_SHARED" default:"true" desc:"Share breaker state through Valkey"`
	StateTTL            time.Duration `env:"BREAKER_STATE_TTL" default:"24h"`
	LockTTL             time.Duration `env:"BREAKER_LOCK_TTL" default:"2s"`
}

// Valkey configures the Valkey client.
type Valkey struct {
	URL string `env:"VALKEY_URL" default:"redis://valkey:6379/0"`
}
