// Command mockllm runs the mockllm service.
package main

import (
	"context"
	"fmt"
	"os"

	"github.com/ahmethakanbesel/smart-campaign-composer/internal/mockllm"
	"github.com/ahmethakanbesel/smart-campaign-composer/internal/platform/config"
	"github.com/ahmethakanbesel/smart-campaign-composer/internal/platform/run"
)

func main() {
	if err := runMain(); err != nil {
		fmt.Fprintln(os.Stderr, "mockllm:", err)
		os.Exit(1)
	}
}

func runMain() error {
	return run.Main(context.Background(), "mockllm", os.Environ(), os.Stderr,
		func(c *mockllm.Config) *config.Server { return &c.Server }, mockllm.New)
}
