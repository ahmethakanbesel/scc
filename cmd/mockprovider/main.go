// Command mockprovider runs the mockprovider service.
//
// Usage: mockprovider [serve|healthcheck]
package main

import (
	"context"
	"fmt"
	"os"

	"github.com/ahmethakanbesel/smart-campaign-composer/internal/app/mockprovider"
	"github.com/ahmethakanbesel/smart-campaign-composer/internal/platform/config"
	"github.com/ahmethakanbesel/smart-campaign-composer/internal/platform/run"
)

func main() {
	if err := runMain(); err != nil {
		fmt.Fprintln(os.Stderr, "mockprovider:", err)
		os.Exit(1)
	}
}

func server(c *mockprovider.Config) *config.Server { return &c.Server }

func runMain() error {
	ctx := context.Background()
	cmd := "serve"
	if len(os.Args) > 1 {
		cmd = os.Args[1]
	}
	switch cmd {
	case "serve":
		return run.Main(ctx, "mockprovider", os.Environ(), os.Stderr, server, mockprovider.New)
	case "healthcheck":
		return run.Healthcheck(ctx, os.Environ())
	default:
		return fmt.Errorf("unknown command %q", cmd)
	}
}
