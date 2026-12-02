// Command simulator runs the simulator service.
//
// Usage: simulator [serve|healthcheck]
package main

import (
	"context"
	"fmt"
	"os"

	"github.com/ahmethakanbesel/smart-campaign-composer/internal/app/simulator"
	"github.com/ahmethakanbesel/smart-campaign-composer/internal/platform/config"
	"github.com/ahmethakanbesel/smart-campaign-composer/internal/platform/run"
)

func main() {
	if err := runMain(); err != nil {
		fmt.Fprintln(os.Stderr, "simulator:", err)
		os.Exit(1)
	}
}

func server(c *simulator.Config) *config.Server { return &c.Server }

func runMain() error {
	ctx := context.Background()
	cmd := "serve"
	if len(os.Args) > 1 {
		cmd = os.Args[1]
	}
	switch cmd {
	case "serve":
		return run.Main(ctx, "simulator", os.Environ(), os.Stderr, server, simulator.New)
	case "healthcheck":
		return run.Healthcheck(ctx, os.Environ())
	default:
		return fmt.Errorf("unknown command %q", cmd)
	}
}
