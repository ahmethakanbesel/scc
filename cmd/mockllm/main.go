// Command mockllm runs the mockllm service.
//
// Usage: mockllm [serve|healthcheck]
package main

import (
	"context"
	"fmt"
	"os"

	"github.com/ahmethakanbesel/smart-campaign-composer/internal/app/mockllm"
	"github.com/ahmethakanbesel/smart-campaign-composer/internal/platform/config"
	"github.com/ahmethakanbesel/smart-campaign-composer/internal/platform/run"
)

func main() {
	if err := runMain(); err != nil {
		fmt.Fprintln(os.Stderr, "mockllm:", err)
		os.Exit(1)
	}
}

func server(c *mockllm.Config) *config.Server { return &c.Server }

func runMain() error {
	ctx := context.Background()
	cmd := "serve"
	if len(os.Args) > 1 {
		cmd = os.Args[1]
	}
	switch cmd {
	case "serve":
		return run.Main(ctx, "mockllm", os.Environ(), os.Stderr, server, mockllm.New)
	case "healthcheck":
		return run.Healthcheck(ctx, os.Environ())
	default:
		return fmt.Errorf("unknown command %q", cmd)
	}
}
