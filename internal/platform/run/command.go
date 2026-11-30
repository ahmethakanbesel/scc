package run

import (
	"context"
	"fmt"
	"io"
	"log/slog"

	"github.com/ahmethakanbesel/smart-campaign-composer/internal/platform/config"
	"github.com/ahmethakanbesel/smart-campaign-composer/internal/platform/logging"
)

// Once loads the configuration of type C and runs a one-shot command such as migrate.
func Once[C any](ctx context.Context, name string, environ []string, stderr io.Writer, server func(*C) *config.Server, fn func(context.Context, *C, *slog.Logger) error) error {
	cfg := new(C)
	if _, err := config.Load(cfg, environ); err != nil {
		return fmt.Errorf("configuration: %w", err)
	}
	srv := server(cfg)
	log, err := logging.New(stderr, srv.LogLevel, srv.LogFormat, name)
	if err != nil {
		return err
	}
	return fn(ctx, cfg, log)
}
