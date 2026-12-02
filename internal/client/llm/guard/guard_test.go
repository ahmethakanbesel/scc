package guard_test

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/ahmethakanbesel/smart-campaign-composer/internal/client/llm/guard"
	"github.com/ahmethakanbesel/smart-campaign-composer/internal/domain/composer"
	"github.com/ahmethakanbesel/smart-campaign-composer/internal/platform/breaker"
)

type flaky struct {
	calls int
	err   error
	resp  composer.Response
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

func TestOpensAfterProviderFailures(t *testing.T) {
	llm := &flaky{err: errors.New("connection refused")}
	g := newGuard(llm)
	for range 3 {
		_, _ = g.Generate(context.Background(), composer.Request{})
	}
	_, err := g.Generate(context.Background(), composer.Request{})
	if !errors.Is(err, composer.ErrUnavailable) || llm.calls != 3 {
		t.Errorf("err = %v after %d calls; want ErrUnavailable without calling the provider again", err, llm.calls)
	}
}

func TestRefusalsDontCount(t *testing.T) {
	llm := &flaky{resp: composer.Response{StopReason: composer.StopRefusal}}
	g := newGuard(llm)
	for range 5 {
		if _, err := g.Generate(context.Background(), composer.Request{}); err != nil {
			t.Fatalf("err = %v; a refusal is an answer, not a provider failure", err)
		}
	}
}
