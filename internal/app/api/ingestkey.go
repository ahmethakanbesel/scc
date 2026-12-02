package api

import (
	"time"

	"github.com/ahmethakanbesel/smart-campaign-composer/internal/platform/pg"
	repository "github.com/ahmethakanbesel/smart-campaign-composer/internal/repository/ingestkey"
	service "github.com/ahmethakanbesel/smart-campaign-composer/internal/service/ingestkey"
)

var _ service.KeyStore = (*repository.Store)(nil)

func newKeys(db *pg.DB, now func() time.Time) *service.KeyService {
	return service.NewKeyService(repository.NewStore(db), now)
}
