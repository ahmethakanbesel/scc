package seed

import (
	"github.com/ahmethakanbesel/smart-campaign-composer/internal/platform/config"
)

// Config is the seed command configuration.
type Config struct {
	config.Server

	Customers         int    `env:"SEED_CUSTOMERS" default:"5000"`
	EventsPerCustomer int    `env:"SEED_EVENTS_PER_CUSTOMER" default:"20"`
	Tenants           int    `env:"SEED_TENANTS" default:"2" desc:"acme-moda, beta-market"`
	AdminEmail        string `env:"SEED_ADMIN_EMAIL" default:"admin@example.com"`
	AdminPassword     string `env:"SEED_ADMIN_PASSWORD" default:"admin"`
	APIDatabaseURL    string `env:"SEED_API_DATABASE_URL" default:"postgres://scc_owner:scc@postgres:5432/api?sslmode=disable" desc:"Seeds users and tenants as the owner"`
	SegmentationURL   string `env:"SEGMENTATION_URL" default:"http://segmentation:8080"`
	InternalAuthToken string `env:"INTERNAL_AUTH_TOKEN" default:"dev-internal-token"`
}
