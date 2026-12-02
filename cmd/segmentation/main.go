// Command segmentation runs the segmentation service.
//
// Usage: segmentation [serve|healthcheck|migrate]
package main

import (
	"context"
	"fmt"
	"os"

	"github.com/ahmethakanbesel/smart-campaign-composer/internal/app/segmentation"
	"github.com/ahmethakanbesel/smart-campaign-composer/internal/platform/config"
	"github.com/ahmethakanbesel/smart-campaign-composer/internal/platform/run"
)

func main() {
	if err := runMain(); err != nil {
		fmt.Fprintln(os.Stderr, "segmentation:", err)
		os.Exit(1)
	}
}

func server(c *segmentation.Config) *config.Server { return &c.Server }

func runMain() error {
	ctx := context.Background()
	cmd := "serve"
	if len(os.Args) > 1 {
		cmd = os.Args[1]
	}
	switch cmd {
	case "serve":
		return run.Main(ctx, "segmentation", os.Environ(), os.Stderr, server, segmentation.New)
	case "healthcheck":
		return run.Healthcheck(ctx, os.Environ())
	case "migrate":
		return run.Once(ctx, "segmentation", os.Environ(), os.Stderr, server, segmentation.Migrate)
	default:
		return fmt.Errorf("unknown command %q", cmd)
	}
}
