// Package mockllm imitates the Claude Messages API, streaming included, so the stack and the tests run
// without an API key. Replies follow the prompt in use; scenarios produce invalid JSON, schema errors,
// refusals and slow replies on demand.
package mockllm

import (
	"context"

	"github.com/ahmethakanbesel/smart-campaign-composer/internal/platform/httpx"
	"github.com/ahmethakanbesel/smart-campaign-composer/internal/platform/run"
)

// New builds the service's components.
func New(_ context.Context, cfg *Config, env run.Env) ([]run.Component, error) {
	srv := httpx.NewServer(cfg.HTTPAddr, httpx.Instrument(env.Registry, NewServer(cfg).Handler()), cfg.Server)
	srv.WriteTimeout = 0 // streams and the slow scenario outlive the default
	return []run.Component{
		func(ctx context.Context) error { return httpx.Serve(ctx, srv, cfg.ShutdownTimeout) },
	}, nil
}
