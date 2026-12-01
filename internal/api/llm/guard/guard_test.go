package guard_test

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/ahmethakanbesel/smart-campaign-composer/internal/api/composer"
	"github.com/ahmethakanbesel/smart-campaign-composer/internal/api/llm/guard"
	"github.com/ahmethakanbesel/smart-campaign-composer/internal/platform/breaker"
)

type flaky struct {
	err   error
	resp  composer.Response
	calls int
}

func (f *flaky) Generate(context.Context, composer.Request) (composer.Response, error) {
	f.calls++
	return f.resp, f.err
}

func (f *flaky) Stream(ctx context.Context, req composer.Request, _ func(string) error) (composer.Response, error) {
	return f.Generate(ctx, req)
}

func newGuard(next composer.LLM) *guard.Guard {
	set := breaker.New([]string{guard.Name}, breaker.Settings{
		ConsecutiveFailures: 3, FailureRatio: 1, MinRequests: 100, OpenTimeout: time.Minute, HalfOpenRequests: 1,
	}, nil, time.Now, nil)
	return guard.New(next, set)
}

func TestOpensOnProviderFailures(t *testing.T) {
	down := &flaky{err: errors.New("503 from provider")}
	g := newGuard(down)
	for range 3 {
		_, _ = g.Generate(context.Background(), composer.Request{})
	}
	_, err := g.Generate(context.Background(), composer.Request{})
	if !errors.Is(err, composer.ErrUnavailable) || down.calls != 3 {
		t.Errorf("after 3 failures: err = %v, provider called %d times; want ErrUnavailable without a call", err, down.calls)
	}
}

func TestRefusalsDontCount(t *testing.T) {
	refusing := &flaky{resp: composer.Response{StopReason: composer.StopRefusal}}
	g := newGuard(refusing)
	for range 5 {
		if _, err := g.Generate(context.Background(), composer.Request{}); err != nil {
			t.Fatalf("a refusal opened the breaker: %v", err)
		}
	}
}
