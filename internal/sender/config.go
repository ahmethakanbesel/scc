package sender

import (
	"errors"
	"strings"
	"time"

	"github.com/ahmethakanbesel/smart-campaign-composer/internal/platform/config"
)

// Config is the sender service configuration.
type Config struct {
	config.Server
	config.Internal
	config.Breaker
	config.Valkey

	DatabaseURL        string `env:"DATABASE_URL" default:"postgres://scc_app:scc@postgres:5432/sender?sslmode=disable" required:"prod" desc:"Connects as scc_app (not the owner, no BYPASSRLS)"`
	MigrateDatabaseURL string `env:"MIGRATE_DATABASE_URL" default:"postgres://scc_owner:scc@postgres:5432/sender?sslmode=disable" required:"prod" desc:"Used only by the migrate command; owns the tables"`
	DatabaseMaxConns   int32  `env:"DATABASE_MAX_CONNS" default:"20"`
	DatabaseMinConns   int32  `env:"DATABASE_MIN_CONNS" default:"2"`

	SegmentationURL       string        `env:"SEGMENTATION_URL" default:"http://segmentation:8080"`
	ProviderURL           string        `env:"PROVIDER_URL" default:"http://mockprovider:8080"`
	ProviderAPIKey        string        `env:"PROVIDER_API_KEY" default:"dev-provider-key" required:"prod"`
	ProviderTimeout       time.Duration `env:"PROVIDER_TIMEOUT" default:"10s" test:"500ms"`
	CallbackSigningKey    string        `env:"CALLBACK_SIGNING_KEY" default:"dev-callback-key" required:"prod" desc:"Verifies provider callback signatures"`
	CallbackMaxAge        time.Duration `env:"CALLBACK_MAX_AGE" default:"5m" test:"1m" desc:"Older signatures are rejected"`
	CallbackMaxBodyBytes  int64         `env:"CALLBACK_MAX_BODY_BYTES" default:"65536"`
	TrackingBaseURL       string        `env:"TRACKING_BASE_URL" default:"https://s.demo" desc:"Short-link domain; fixed length, counts toward the 160 characters"`
	PublicBaseURL         string        `env:"PUBLIC_BASE_URL" default:"http://localhost:8080" desc:"Where email unsubscribe links point (the web app)"`
	UnsubscribeSigningKey string        `env:"UNSUBSCRIBE_SIGNING_KEY" default:"dev-unsubscribe-key" required:"prod" desc:"Signs email unsubscribe links; same value as the api's"`
	RateLimitSMS          int           `env:"RATE_LIMIT_SMS_PER_SECOND" default:"100"`
	RateLimitEmail        int           `env:"RATE_LIMIT_EMAIL_PER_SECOND" default:"100"`
	WorkersSMS            int           `env:"WORKERS_SMS" default:"20" desc:"River workers, delivery_sms queue"`
	WorkersEmail          int           `env:"WORKERS_EMAIL" default:"20" desc:"River workers, delivery_email queue"`
	WorkersControl        int           `env:"WORKERS_CONTROL" default:"5" desc:"Launch, freeze, snapshot polling, fan-out"`
	WorkersCallbacks      int           `env:"WORKERS_CALLBACKS" default:"5" desc:"Stored provider events, unsubscribes"`
	WorkersMaintenance    int           `env:"WORKERS_MAINTENANCE" default:"2" desc:"Stats, clean-up, stuck snapshots"`
	FeederInterval        time.Duration `env:"FEEDER_INTERVAL" default:"200ms" test:"10ms" desc:"How often the feeder fills the ready queue"`
	FeederQueueTarget     int           `env:"FEEDER_QUEUE_TARGET" default:"200" test:"20" desc:"Ready delivery jobs kept per channel"`
	FeederQuantum         int           `env:"FEEDER_QUANTUM" default:"20" test:"5" desc:"Messages admitted per tenant per turn"`
	SendMaxAttempts       int           `env:"SEND_MAX_ATTEMPTS" default:"8" test:"3" desc:"429, quiet-hours and breaker waits don't count"`
	SendBackoffBase       time.Duration `env:"SEND_BACKOFF_BASE" default:"2s" test:"10ms"`
	SendBackoffMax        time.Duration `env:"SEND_BACKOFF_MAX" default:"5m" test:"100ms"`
	SendDeadline          time.Duration `env:"SEND_DEADLINE" default:"24h" test:"10s" desc:"Total time limit per message"`
	ConsentRecheckAfter   time.Duration `env:"CONSENT_RECHECK_AFTER" default:"15m" test:"0s"`
	FanoutPageSize        int           `env:"FANOUT_PAGE_SIZE" default:"1000" test:"50"`
	SnapshotPollBase      time.Duration `env:"SNAPSHOT_POLL_BASE" default:"1s"`
	SnapshotPollMax       time.Duration `env:"SNAPSHOT_POLL_MAX" default:"30s"`
	SnapshotStaleAfter    time.Duration `env:"SNAPSHOT_STALE_AFTER" default:"10m" test:"2s" desc:"A snapshot stuck in running is requested again"`
	JobMaxAttempts        int           `env:"JOB_MAX_ATTEMPTS" default:"10" desc:"Default for other jobs"`
}

// Validate checks values that tags can't express.
func (c *Config) Validate(stage config.Stage) error {
	if stage == config.Prod && strings.Contains(c.ProviderURL, "mockprovider") {
		return errors.New("PROVIDER_URL: a mock is not allowed in prod")
	}
	return nil
}
