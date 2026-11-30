// Command mockprovider runs the mockprovider service.
package main

import (
	"context"
	"fmt"
	"os"

	"github.com/ahmethakanbesel/smart-campaign-composer/internal/mockprovider"
	"github.com/ahmethakanbesel/smart-campaign-composer/internal/platform/config"
	"github.com/ahmethakanbesel/smart-campaign-composer/internal/platform/run"
)

func main() {
	if err := runMain(); err != nil {
		fmt.Fprintln(os.Stderr, "mockprovider:", err)
		os.Exit(1)
	}
}

func runMain() error {
	return run.Main(context.Background(), "mockprovider", os.Environ(), os.Stderr,
		func(c *mockprovider.Config) *config.Server { return &c.Server }, mockprovider.New)
}
