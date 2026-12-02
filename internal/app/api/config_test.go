package api_test

import (
	"strings"
	"testing"

	"github.com/ahmethakanbesel/smart-campaign-composer/internal/app/api"
	"github.com/ahmethakanbesel/smart-campaign-composer/internal/platform/config"
)

func TestLLMBaseURL(t *testing.T) {
	tests := []struct {
		name    string
		environ []string
		want    string
	}{
		{name: "no key uses the mock LLM", want: "http://mockllm:8080"},
		{name: "a key alone uses the real API", environ: []string{"ANTHROPIC_API_KEY=sk-test"}, want: ""},
		{name: "base URL wins over a key", environ: []string{"ANTHROPIC_API_KEY=sk-test", "ANTHROPIC_BASE_URL=http://proxy:8080"}, want: "http://proxy:8080"},
		{name: "base URL wins without a key", environ: []string{"ANTHROPIC_BASE_URL=http://proxy:8080"}, want: "http://proxy:8080"},
		{name: "mock URL can be moved", environ: []string{"MOCK_LLM_URL=http://localhost:9999"}, want: "http://localhost:9999"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			var cfg api.Config
			if _, err := config.Load(&cfg, tt.environ); err != nil {
				t.Fatalf("Load() error = %v", err)
			}
			if got := cfg.LLMBaseURL(); got != tt.want {
				t.Errorf("LLMBaseURL() = %q, want %q", got, tt.want)
			}
		})
	}
}

func TestValidateRefusesMockLLMInProd(t *testing.T) {
	var cfg api.Config
	_, err := config.Load(&cfg, []string{"APP_ENV=prod", "ANTHROPIC_API_KEY=sk-test", "ANTHROPIC_BASE_URL=http://mockllm:8080"})
	if err == nil || !strings.Contains(err.Error(), "a mock is not allowed in prod") {
		t.Fatalf("Load() error = %v, want the mock refused in prod", err)
	}
}
