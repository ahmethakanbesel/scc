package simulator

import (
	"time"

	"github.com/ahmethakanbesel/smart-campaign-composer/internal/platform/config"
)

// Config is the event simulator configuration.
type Config struct {
	config.Server

	Enabled         bool          `env:"SIM_ENABLED" default:"true" test:"false" prod:"false"`
	TenantSlugs     string        `env:"SIM_TENANTS" default:"acme-moda,beta-market" desc:"Seeded tenants to simulate"`
	EventsPerSecond int           `env:"SIM_EVENTS_PER_SECOND" default:"20"`
	BatchInterval   time.Duration `env:"SIM_BATCH_INTERVAL" default:"500ms" desc:"Events are sent in one batch per interval"`
	OptOutRate      float64       `env:"SIM_OPTOUT_RATE" default:"0.01"`
	SegmentationURL string        `env:"SEGMENTATION_URL" default:"http://segmentation:8080"`
	SenderURL       string        `env:"SENDER_URL" default:"http://sender:8080"`
	Customers       int           `env:"SEED_CUSTOMERS" default:"5000" desc:"Customers per seeded tenant"`
	AuthToken       string        `env:"INTERNAL_AUTH_TOKEN" default:"dev-internal-token"`
}
