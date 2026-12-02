package segmentation

import (
	repository "github.com/ahmethakanbesel/smart-campaign-composer/internal/repository/segmentation"
	service "github.com/ahmethakanbesel/smart-campaign-composer/internal/service/segmentation"
)

// The repository implements the interfaces the use cases declare without importing them, so the wiring
// checks it.
var (
	_ service.Counter       = (*repository.Store)(nil)
	_ service.SnapshotStore = (*repository.Store)(nil)
	_ service.Writer        = (*repository.Store)(nil)
	_ service.Writer        = (*repository.KafkaWriter)(nil)
	_ service.Cache         = (*repository.Cache)(nil)
)
