// Command simulator runs the simulator service.
package main

import (
	"context"
	"fmt"
	"os"

	"github.com/ahmethakanbesel/smart-campaign-composer/internal/platform/config"
	"github.com/ahmethakanbesel/smart-campaign-composer/internal/platform/run"
	"github.com/ahmethakanbesel/smart-campaign-composer/internal/simulator"
)

func main() {
	if err := runMain(); err != nil {
		fmt.Fprintln(os.Stderr, "simulator:", err)
		os.Exit(1)
	}
}

func runMain() error {
	return run.Main(context.Background(), "simulator", os.Environ(), os.Stderr,
		func(c *simulator.Config) *config.Server { return &c.Server }, simulator.New)
}
