package sender

import (
	"github.com/ahmethakanbesel/smart-campaign-composer/internal/client/provider"
	"github.com/ahmethakanbesel/smart-campaign-composer/internal/client/segmentation"
	repository "github.com/ahmethakanbesel/smart-campaign-composer/internal/repository/sender"
	service "github.com/ahmethakanbesel/smart-campaign-composer/internal/service/sender"
)

// Storage and clients implement the interfaces the use cases declare without importing them, so the
// wiring checks it.
var (
	_ service.DispatchStore  = (*repository.Store)(nil)
	_ service.FanoutStore    = (*repository.Store)(nil)
	_ service.FeederStore    = (*repository.Store)(nil)
	_ service.DeliveryStore  = (*repository.Store)(nil)
	_ service.Limiter        = (*repository.Limiter)(nil)
	_ service.Provider       = (*provider.Client)(nil)
	_ service.Members        = (*segmentation.Client)(nil)
	_ service.Consent        = (*segmentation.Client)(nil)
	_ service.ConsentChecker = (*segmentation.Client)(nil)
)
