// Package mockprovider wires the mockprovider service.
package mockprovider

import (
	"context"
	"net/http"

	"github.com/ahmethakanbesel/smart-campaign-composer/internal/platform/httpx"
	"github.com/ahmethakanbesel/smart-campaign-composer/internal/platform/run"
)

// New builds the service's components.
func New(_ context.Context, cfg *Config, _ run.Env) ([]run.Component, error) {
	mux := http.NewServeMux()
	srv := httpx.NewServer(cfg.HTTPAddr, mux, cfg.Server)
	return []run.Component{
		func(ctx context.Context) error { return httpx.Serve(ctx, srv, cfg.ShutdownTimeout) },
	}, nil
}
