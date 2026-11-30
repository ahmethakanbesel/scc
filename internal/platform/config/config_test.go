package config_test

import (
	"testing"
	"time"

	"github.com/google/go-cmp/cmp"

	"github.com/ahmethakanbesel/smart-campaign-composer/internal/platform/config"
)

type sample struct {
	config.Server
	Token   string        `env:"TOKEN" default:"dev-token" required:"prod"`
	Timeout time.Duration `env:"TIMEOUT" default:"5s" test:"1s"`
	BaseURL string        `env:"BASE_URL" default:"http://mock"`
}

type loaded struct {
	Stage   config.Stage
	Level   string
	Timeout time.Duration
	Token   string
	BaseURL string
}

func TestLoad(t *testing.T) {
	tests := []struct {
		name    string
		environ []string
		want    loaded
	}{
		{name: "dev defaults", want: loaded{config.Dev, "debug", 5 * time.Second, "dev-token", "http://mock"}},
		{name: "test stage defaults", environ: []string{"APP_ENV=test"}, want: loaded{config.Test, "warn", time.Second, "dev-token", "http://mock"}},
		{name: "environment wins over stage", environ: []string{"APP_ENV=test", "TIMEOUT=3s"}, want: loaded{config.Test, "warn", 3 * time.Second, "dev-token", "http://mock"}},
		{name: "empty value switches a default off", environ: []string{"BASE_URL="}, want: loaded{config.Dev, "debug", 5 * time.Second, "dev-token", ""}},
		{name: "prod with token", environ: []string{"APP_ENV=prod", "TOKEN=secret"}, want: loaded{config.Prod, "info", 5 * time.Second, "secret", "http://mock"}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			var cfg sample
			stage, err := config.Load(&cfg, tt.environ)
			if err != nil {
				t.Fatalf("Load() error = %v", err)
			}
			got := loaded{stage, cfg.LogLevel, cfg.Timeout, cfg.Token, cfg.BaseURL}
			if diff := cmp.Diff(tt.want, got); diff != "" {
				t.Errorf("Load() mismatch (-want +got):\n%s", diff)
			}
		})
	}
}

func TestLoadErrors(t *testing.T) {
	tests := []struct {
		name    string
		environ []string
	}{
		{name: "prod requires token", environ: []string{"APP_ENV=prod"}},
		{name: "prod refuses an empty token", environ: []string{"APP_ENV=prod", "TOKEN="}},
		{name: "unknown stage", environ: []string{"APP_ENV=staging"}},
		{name: "bad duration", environ: []string{"TIMEOUT=soon"}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			var cfg sample
			if _, err := config.Load(&cfg, tt.environ); err == nil {
				t.Fatal("Load() error = nil, want an error")
			}
		})
	}
}
