// Command segmentation runs the segmentation service.
package main

import (
	"context"
	"fmt"
	"os"

	"github.com/ahmethakanbesel/smart-campaign-composer/internal/platform/config"
	"github.com/ahmethakanbesel/smart-campaign-composer/internal/platform/run"
	"github.com/ahmethakanbesel/smart-campaign-composer/internal/segmentation"
)

func main() {
	if err := runMain(); err != nil {
		fmt.Fprintln(os.Stderr, "segmentation:", err)
		os.Exit(1)
	}
}

func runMain() error {
	return run.Main(context.Background(), "segmentation", os.Environ(), os.Stderr,
		func(c *segmentation.Config) *config.Server { return &c.Server }, segmentation.New)
}
