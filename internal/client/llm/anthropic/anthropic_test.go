package anthropic_test

import (
	"context"
	"encoding/json"
	"errors"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	service "github.com/ahmethakanbesel/smart-campaign-composer/internal/service/composer"

	"github.com/ahmethakanbesel/smart-campaign-composer/internal/app/mockllm"
	"github.com/ahmethakanbesel/smart-campaign-composer/internal/client/llm/anthropic"
	"github.com/ahmethakanbesel/smart-campaign-composer/internal/domain/composer"
)

type acceptRules struct{}

func (acceptRules) CheckRule(_ context.Context, r json.RawMessage) (json.RawMessage, []composer.Problem, error) {
	return r, nil, nil
}

func newComposer(t *testing.T) *service.Composer {
	t.Helper()
	mock := httptest.NewServer(mockllm.NewServer(&mockllm.Config{DefaultScenario: mockllm.Valid}).Handler())
	t.Cleanup(mock.Close)
	llm := anthropic.New(anthropic.Options{APIKey: "test", BaseURL: mock.URL, Timeout: 5 * time.Second, Fallbacks: "default"}, time.Now)
	cat := composer.Catalog{
		RuleSchema: map[string]any{"$ref": "#/$defs/group_1", "$defs": map[string]any{"group_1": map[string]any{"type": "object"}}},
		Variables: []composer.Variable{
			{Name: "first_name", MaxLen: 20}, {Name: "discount", MaxLen: 4}, {Name: "link", MaxLen: 21},
		},
	}
	c, err := service.New(llm, acceptRules{}, cat, service.Config{
		PlanModel: "claude-sonnet-5-5", PlanEffort: "medium", ContentModel: "claude-sonnet-5-5", ContentEffort: "low",
		MaxTokens: 4000, MaxRetries: 2, MaxVariants: 10,
	})
	if err != nil {
		t.Fatal(err)
	}
	return c
}

const brief = "Son 30 günde sepetine ürün ekleyip alışveriş yapmayan İstanbul'daki kullanıcılara %30 indirim hatırlatması gönder. Samimi ama kısa olsun. İki versiyon dene: biri aciliyet, biri samimi, yarı yarıya."

func TestPlanThroughTheMock(t *testing.T) {
	tests := []struct {
		scenario     string
		wantAttempts int
	}{
		{scenario: mockllm.Valid, wantAttempts: 1},
		{scenario: mockllm.InvalidJSON, wantAttempts: 2},
		{scenario: mockllm.SchemaError, wantAttempts: 2},
	}
	c := newComposer(t)
	for _, tt := range tests {
		t.Run(tt.scenario, func(t *testing.T) {
			res, err := c.ExtractPlan(context.Background(), service.PlanInput{
				Brief: brief, Now: time.Date(2026, 11, 30, 14, 0, 0, 0, time.UTC), Timezone: "Europe/Istanbul",
				AllowedChannels: []string{"sms", "email"}, EnabledLanguages: []string{"tr", "en"}, Scenario: tt.scenario,
			})
			if err != nil {
				t.Fatalf("ExtractPlan() = %v, problems %v", err, res.Problems)
			}
			p := res.Plan
			if res.Attempts != tt.wantAttempts || len(p.Variants) != 2 || p.Variants[0].Weight != 50 || *p.CampaignVars.Discount != 30 ||
				len(p.Channels) != 2 || !strings.Contains(string(p.Segment), "cart_open") || !strings.Contains(string(p.Segment), "İstanbul") {
				t.Errorf("attempts = %d, plan = %+v, segment = %s", res.Attempts, p, p.Segment)
			}
		})
	}
}

func TestRefusal(t *testing.T) {
	_, err := newComposer(t).ExtractPlan(context.Background(), service.PlanInput{Brief: brief, Now: time.Now(), AllowedChannels: []string{"sms"}, Scenario: mockllm.Refusal})
	if !errors.Is(err, composer.ErrRefused) {
		t.Errorf("err = %v, want ErrRefused", err)
	}
}

func TestContentStreamsThroughTheMock(t *testing.T) {
	discount := 30
	plan := composer.Plan{Channels: []string{"sms", "email"}, Tone: "samimi", CampaignVars: composer.CampaignVars{Discount: &discount}}
	tests := []struct {
		lang, scenario string
		variant        composer.Variant
		wantAttempts   int
	}{
		{lang: "tr", scenario: mockllm.Valid, variant: composer.Variant{Key: "A", Angle: "aciliyet", Weight: 50}, wantAttempts: 1},
		{lang: "en", scenario: mockllm.Valid, variant: composer.Variant{Key: "B", Angle: "friendly reminder", Weight: 50}, wantAttempts: 1},
		{lang: "tr", scenario: mockllm.SchemaError, variant: composer.Variant{Key: "B", Angle: "samimi", Weight: 50}, wantAttempts: 2},
	}
	c := newComposer(t)
	for _, tt := range tests {
		t.Run(tt.lang+"/"+tt.variant.Key+"/"+tt.scenario, func(t *testing.T) {
			var chunks int
			res, err := c.GenerateContent(context.Background(), service.ContentInput{Brief: brief, Plan: plan, Language: tt.lang, Variant: tt.variant, Scenario: tt.scenario},
				func(string) error { chunks++; return nil })
			if err != nil {
				t.Fatalf("GenerateContent() = %v, problems %v", err, res.Problems)
			}
			if res.Attempts != tt.wantAttempts || len(res.Pieces) != 2 || chunks < 2 {
				t.Errorf("attempts = %d, pieces = %d, chunks = %d", res.Attempts, len(res.Pieces), chunks)
			}
		})
	}
}

func TestRevisionsThroughTheMock(t *testing.T) {
	c := newComposer(t)
	ctx := context.Background()
	now := time.Date(2026, 11, 30, 14, 0, 0, 0, time.UTC)
	first, err := c.ExtractPlan(ctx, service.PlanInput{Brief: brief, Now: now, Timezone: "Europe/Istanbul", AllowedChannels: []string{"sms", "email"}, EnabledLanguages: []string{"tr", "en"}})
	if err != nil {
		t.Fatal(err)
	}
	rev, err := c.RevisePlan(ctx, service.RevisePlanInput{
		Current: first.Plan, Instruction: "Ankara'yı da ekle, indirim %40 olsun", Now: now, Timezone: "Europe/Istanbul",
		AllowedChannels: []string{"sms", "email"}, EnabledLanguages: []string{"tr", "en"},
	})
	if err != nil {
		t.Fatalf("RevisePlan() = %v %v", err, rev.Problems)
	}
	seg := string(rev.Plan.Segment)
	if !strings.Contains(seg, "Ankara") || !strings.Contains(seg, "İstanbul") || *rev.Plan.CampaignVars.Discount != 40 || len(rev.Changes) < 2 ||
		!strings.Contains(seg, "cart_open") {
		t.Errorf("revision = %s, discount %v, changes %v", seg, *rev.Plan.CampaignVars.Discount, rev.Changes)
	}

	discount := 30
	plan := composer.Plan{Channels: []string{"sms"}, Tone: "samimi", CampaignVars: composer.CampaignVars{Discount: &discount}}
	res, err := c.GenerateContent(ctx, service.ContentInput{
		Brief: brief, Plan: plan, Language: "tr", Variant: composer.Variant{Key: "A", Angle: "samimi", Weight: 100},
		Instruction: "Ücretsiz kargoyu da belirt", Current: map[string]map[string]string{"sms": {"text": "Merhaba {{ link }}"}},
	}, func(string) error { return nil })
	if err != nil || !strings.Contains(res.Pieces[0].Fields["text"], "kargo") {
		t.Errorf("content revision = %v, %v", res.Pieces, err)
	}
}
