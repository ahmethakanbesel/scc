package api

import (
	"time"

	httpapi "github.com/ahmethakanbesel/smart-campaign-composer/internal/httpapi/v1/public"
	"github.com/ahmethakanbesel/smart-campaign-composer/internal/platform/pg"
	"github.com/ahmethakanbesel/smart-campaign-composer/internal/platform/run"
	repository "github.com/ahmethakanbesel/smart-campaign-composer/internal/repository/idempotency"
)

func newIdempotency(db *pg.DB, ttl time.Duration, now func() time.Time, env run.Env) *httpapi.Idempotency {
	return httpapi.NewIdempotency(repository.NewStore(db), ttl, now, env.Log, env.Registry)
}
