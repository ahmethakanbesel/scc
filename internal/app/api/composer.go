package api

import (
	"context"
	"sync"

	"github.com/ahmethakanbesel/smart-campaign-composer/internal/client/segmentation"
	"github.com/ahmethakanbesel/smart-campaign-composer/internal/domain/composer"
	service "github.com/ahmethakanbesel/smart-campaign-composer/internal/service/composer"
)

var _ service.RuleChecker = (*segmentation.Client)(nil)

// lazyComposer builds the composer on first use: it needs the segmentation catalog, which may not be
// reachable when the api starts. A failed build is retried on the next call.
type lazyComposer struct {
	mu    sync.Mutex
	c     *service.Composer
	build func(ctx context.Context) (*service.Composer, error)
}

func newComposer(llm composer.LLM, seg *segmentation.Client, cfg *Config) *lazyComposer {
	return &lazyComposer{build: func(ctx context.Context) (*service.Composer, error) {
		cat, err := seg.Catalog(ctx)
		if err != nil {
			return nil, err
		}
		return service.New(llm, seg, cat, service.Config{
			PlanModel: cfg.LLMModelPlan, PlanEffort: cfg.LLMEffortPlan, ContentModel: cfg.LLMModelContent, ContentEffort: cfg.LLMEffortContent,
			MaxTokens: cfg.LLMMaxTokens, MaxRetries: cfg.LLMValidationMaxRetries, MaxVariants: cfg.MaxVariants,
		})
	}}
}

func (l *lazyComposer) get(ctx context.Context) (*service.Composer, error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.c != nil {
		return l.c, nil
	}
	c, err := l.build(ctx)
	if err != nil {
		return nil, err
	}
	l.c = c
	return c, nil
}
