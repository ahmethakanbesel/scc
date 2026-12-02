// Package guard puts a circuit breaker in front of any composer.LLM (DECISIONS.md, 16). Provider
// failures (network errors, timeouts, 5xx and 429 after the SDK's own retries) count; the model's
// answers, including refusals, don't. While the breaker is open, calls fail at once with
// composer.ErrUnavailable and the marketer can write by hand.
package guard

import (
	"context"
	"errors"

	"github.com/ahmethakanbesel/smart-campaign-composer/internal/domain/composer"
	"github.com/ahmethakanbesel/smart-campaign-composer/internal/platform/breaker"
)

var _ composer.LLM = (*Guard)(nil)

// Name of the breaker.
const Name = "llm"

// Guard is the wrapper.
type Guard struct {
	next     composer.LLM
	breakers *breaker.Set
}

// New wraps next.
func New(next composer.LLM, breakers *breaker.Set) *Guard {
	return &Guard{next: next, breakers: breakers}
}

func (g *Guard) call(ctx context.Context, fn func() (composer.Response, error)) (composer.Response, error) {
	var resp composer.Response
	var err error
	open := g.breakers.Execute(ctx, Name, func() bool {
		resp, err = fn()
		// A cancelled request says nothing about the provider.
		return err != nil && !errors.Is(err, context.Canceled)
	})
	if open {
		return composer.Response{}, composer.ErrUnavailable
	}
	return resp, err
}

// Generate calls next through the breaker.
func (g *Guard) Generate(ctx context.Context, req composer.Request) (composer.Response, error) {
	return g.call(ctx, func() (composer.Response, error) { return g.next.Generate(ctx, req) })
}

// Stream calls next through the breaker.
func (g *Guard) Stream(ctx context.Context, req composer.Request, onText func(string) error) (composer.Response, error) {
	return g.call(ctx, func() (composer.Response, error) { return g.next.Stream(ctx, req, onText) })
}
