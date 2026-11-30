// Command sender runs the sender service.
package main

import (
	"context"
	"fmt"
	"os"

	"github.com/ahmethakanbesel/smart-campaign-composer/internal/platform/config"
	"github.com/ahmethakanbesel/smart-campaign-composer/internal/platform/run"
	"github.com/ahmethakanbesel/smart-campaign-composer/internal/sender"
)

func main() {
	if err := runMain(); err != nil {
		fmt.Fprintln(os.Stderr, "sender:", err)
		os.Exit(1)
	}
}

func runMain() error {
	return run.Main(context.Background(), "sender", os.Environ(), os.Stderr,
		func(c *sender.Config) *config.Server { return &c.Server }, sender.New)
}
