package run

import (
	"context"
	"fmt"
	"net"
	"net/http"
	"time"

	"github.com/ahmethakanbesel/smart-campaign-composer/internal/platform/config"
)

// Healthcheck asks the local admin server whether the service is ready. Distroless images have no
// shell or curl, so container health checks run the binary itself: `<binary> healthcheck`.
func Healthcheck(ctx context.Context, environ []string) error {
	var cfg struct{ config.Server }
	if _, err := config.Load(&cfg, environ); err != nil {
		return err
	}
	_, port, err := net.SplitHostPort(cfg.AdminAddr)
	if err != nil {
		return fmt.Errorf("ADMIN_ADDR: %w", err)
	}
	ctx, cancel := context.WithTimeout(ctx, 3*time.Second)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, "http://127.0.0.1:"+port+"/readyz", http.NoBody)
	if err != nil {
		return err
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		return err
	}
	defer func() { _ = resp.Body.Close() }()
	if resp.StatusCode != http.StatusOK {
		return fmt.Errorf("not ready: %s", resp.Status)
	}
	return nil
}
