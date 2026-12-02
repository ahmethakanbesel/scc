// Command sender runs the sender service.
//
// Usage: sender [serve|healthcheck|migrate]
package main

import (
	"context"
	"fmt"
	"os"

	"github.com/ahmethakanbesel/smart-campaign-composer/internal/app/sender"
	"github.com/ahmethakanbesel/smart-campaign-composer/internal/platform/config"
	"github.com/ahmethakanbesel/smart-campaign-composer/internal/platform/run"
)

func main() {
	if err := runMain(); err != nil {
		fmt.Fprintln(os.Stderr, "sender:", err)
		os.Exit(1)
	}
}

func server(c *sender.Config) *config.Server { return &c.Server }

func runMain() error {
	ctx := context.Background()
	cmd := "serve"
	if len(os.Args) > 1 {
		cmd = os.Args[1]
	}
	switch cmd {
	case "serve":
		return run.Main(ctx, "sender", os.Environ(), os.Stderr, server, sender.New)
	case "healthcheck":
		return run.Healthcheck(ctx, os.Environ())
	case "migrate":
		return run.Once(ctx, "sender", os.Environ(), os.Stderr, server, sender.Migrate)
	default:
		return fmt.Errorf("unknown command %q", cmd)
	}
}
