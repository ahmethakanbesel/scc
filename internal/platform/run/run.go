// Package run starts a service process: configuration, logging, signals, and the admin server next to
// the service's own components.
package run

import (
	"context"
	"fmt"
	"io"
	"log/slog"
	"os/signal"
	"syscall"

	"github.com/prometheus/client_golang/prometheus"
	"github.com/prometheus/client_golang/prometheus/collectors"
	"golang.org/x/sync/errgroup"

	"github.com/ahmethakanbesel/smart-campaign-composer/internal/platform/buildinfo"
	"github.com/ahmethakanbesel/smart-campaign-composer/internal/platform/config"
	"github.com/ahmethakanbesel/smart-campaign-composer/internal/platform/httpx"
	"github.com/ahmethakanbesel/smart-campaign-composer/internal/platform/logging"
)

// Env is what a service gets when it starts.
type Env struct {
	Stage    config.Stage
	Log      *slog.Logger
	Info     buildinfo.Info
	Registry *prometheus.Registry
	// Clients makes HTTP clients whose calls to other services are counted.
	Clients *httpx.ClientMetrics
	// Ready registers a readiness check served on /readyz.
	Ready func(name string, check httpx.Check)
}

// Component is a long-running part of a service. It returns when ctx is cancelled.
type Component func(ctx context.Context) error

// Service builds a service's components from its loaded configuration.
type Service[C any] func(ctx context.Context, cfg *C, env Env) ([]Component, error)

// Main loads the configuration of type C, builds the service and runs it with the admin server until
// SIGINT or SIGTERM. server must point into cfg's config.Server.
func Main[C any](ctx context.Context, name string, environ []string, stderr io.Writer, server func(*C) *config.Server, build Service[C]) error {
	ctx, stop := signal.NotifyContext(ctx, syscall.SIGINT, syscall.SIGTERM)
	defer stop()

	cfg := new(C)
	stage, err := config.Load(cfg, environ)
	if err != nil {
		return fmt.Errorf("configuration: %w", err)
	}
	srv := server(cfg)
	log, err := logging.New(stderr, srv.LogLevel, srv.LogFormat, name)
	if err != nil {
		return err
	}

	info := buildinfo.Get(name)
	reg := prometheus.NewRegistry()
	reg.MustRegister(collectors.NewGoCollector(), collectors.NewProcessCollector(collectors.ProcessCollectorOpts{}))
	reg.MustRegister(prometheus.NewGaugeFunc(prometheus.GaugeOpts{
		Name:        "scc_build_info",
		Help:        "Build information; always 1.",
		ConstLabels: prometheus.Labels{"service": name, "commit": info.Short()},
	}, func() float64 { return 1 }))
	checks := map[string]httpx.Check{}

	components, err := build(ctx, cfg, Env{
		Stage:    stage,
		Log:      log,
		Info:     info,
		Registry: reg,
		Clients:  httpx.NewClientMetrics(reg),
		Ready:    func(name string, check httpx.Check) { checks[name] = check },
	})
	if err != nil {
		return err
	}

	admin := httpx.NewServer(srv.AdminAddr, httpx.AdminHandler(info, reg, checks), *srv)
	components = append(components, func(ctx context.Context) error {
		return httpx.Serve(ctx, admin, srv.ShutdownTimeout)
	})

	log.InfoContext(ctx, "starting", "stage", stage, "commit", info.Short())
	g, gctx := errgroup.WithContext(ctx)
	for _, c := range components {
		g.Go(func() error { return c(gctx) })
	}
	err = g.Wait()
	log.InfoContext(ctx, "stopped")
	return err
}
