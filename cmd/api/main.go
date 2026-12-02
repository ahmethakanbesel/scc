// Command api runs the api service.
//
// Usage: api [serve|healthcheck|migrate]
package main

import (
	"context"
	"fmt"
	"os"

	"github.com/ahmethakanbesel/smart-campaign-composer/internal/app/api"
	"github.com/ahmethakanbesel/smart-campaign-composer/internal/platform/config"
	"github.com/ahmethakanbesel/smart-campaign-composer/internal/platform/run"
)

func main() {
	if err := runMain(); err != nil {
		fmt.Fprintln(os.Stderr, "api:", err)
		os.Exit(1)
	}
}

func server(c *api.Config) *config.Server { return &c.Server }

func runMain() error {
	ctx := context.Background()
	cmd := "serve"
	if len(os.Args) > 1 {
		cmd = os.Args[1]
	}
	switch cmd {
	case "serve":
		return run.Main(ctx, "api", os.Environ(), os.Stderr, server, api.New)
	case "healthcheck":
		return run.Healthcheck(ctx, os.Environ())
	case "migrate":
		return run.Once(ctx, "api", os.Environ(), os.Stderr, server, api.Migrate)
	default:
		return fmt.Errorf("unknown command %q", cmd)
	}
}
