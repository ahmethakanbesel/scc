// Opt-outs are passed on to segmentation. The suppression row stops sending at once; the opt-out
// job, queued in the same transaction, records the consent change so future segments leave the
// customer out (DECISIONS.md, 3).

package sender

import (
	"context"
	"time"

	"github.com/ahmethakanbesel/smart-campaign-composer/internal/platform/tenant"
)

// Consent records consent changes in segmentation.
type Consent interface {
	Withdraw(ctx context.Context, t tenant.ID, customer uint64, channel, source string, at time.Time) error
}
