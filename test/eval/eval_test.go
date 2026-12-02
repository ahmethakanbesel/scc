// Package eval runs the evaluation set: example briefs paired with the plan properties we expect
// (docs/llm.md, Evaluation). By default it runs against the mock LLM (the cases marked "mock"); with
// EVAL_REAL=1 and ANTHROPIC_API_KEY it runs every case against the real Claude API and reports the
// valid-output rate and how closely plans match.
package eval

import (
	"context"
	"encoding/json"
	"net/http/httptest"
	"os"
	"slices"
	"strings"
	"testing"
	"time"

	service "github.com/ahmethakanbesel/smart-campaign-composer/internal/service/composer"

	"github.com/ahmethakanbesel/smart-campaign-composer/internal/app/mockllm"
	"github.com/ahmethakanbesel/smart-campaign-composer/internal/client/llm/anthropic"
	"github.com/ahmethakanbesel/smart-campaign-composer/internal/domain/composer"
	"github.com/ahmethakanbesel/smart-campaign-composer/internal/domain/segmentation"
)

type expect struct {
	Fields   []string `json:"fields"`
	Values   []string `json:"values"`
	Channels []string `json:"channels"`
	// ChannelMode, when set, must match; for first_available the channels must also be in this order.
	ChannelMode string `json:"channel_mode"`
	Variants    int    `json:"variants"`
	Weights     []int  `json:"weights"`
	Discount    int    `json:"discount"`
	Coupon      string `json:"coupon"`
	Scheduled   *bool  `json:"scheduled"`
	Unsupported bool   `json:"unsupported"`
	// Windowed lists totals that must be limited to a window ("within").
	Windowed []string `json:"windowed"`
}

type evalCase struct {
	Name   string `json:"name"`
	Brief  string `json:"brief"`
	Mock   bool   `json:"mock"`
	Expect expect `json:"expect"`
	// Revisions are applied one by one to the plan from the brief; each result is scored like a plan,
	// so expectations include what the revision should have kept.
	Revisions []revision `json:"revisions"`
}

type revision struct {
	Instruction string `json:"instruction"`
	Expect      expect `json:"expect"`
}

// localRules checks rules in-process with the real catalog, as segmentation would.
type localRules struct{ cat *segmentation.Catalog }

func (l localRules) CheckRule(_ context.Context, raw json.RawMessage) (json.RawMessage, []composer.Problem, error) {
	r, problems := segmentation.Check(raw, l.cat)
	if len(problems) > 0 {
		out := make([]composer.Problem, len(problems))
		for i, p := range problems {
			out[i] = composer.Problem{Path: p.Path, Code: p.Code, Params: p.Params, Message: p.String()}
		}
		return nil, out, nil
	}
	b, err := r.MarshalJSON()
	return b, nil, err
}

func catalogFor(cat *segmentation.Catalog) composer.Catalog {
	out := composer.Catalog{RuleSchema: cat.RuleSchema()}
	for _, f := range cat.Fields() {
		ops := make([]string, len(f.Operators))
		for i, o := range f.Operators {
			ops[i] = string(o)
		}
		out.Fields = append(out.Fields, composer.Field{Name: f.Name, Type: string(f.Type), Operators: ops, Values: f.Values, Description: f.Description, Windowed: f.Windowed})
	}
	for _, v := range cat.Variables() {
		out.Variables = append(out.Variables, composer.Variable{Name: v.Name, Source: string(v.Source), MaxLen: v.MaxLen, Examples: v.Examples, Description: v.Description})
	}
	return out
}

// score returns which expectations held.
func score(p composer.Plan, e expect) map[string]bool {
	seg := string(p.Segment)
	out := map[string]bool{}
	for _, f := range e.Fields {
		out["field "+f] = strings.Contains(seg, `"field":"`+f+`"`)
	}
	for _, v := range e.Values {
		out["value "+v] = strings.Contains(seg, v)
	}
	if e.Channels != nil {
		got := slices.Clone(p.Channels)
		slices.Sort(got)
		want := slices.Clone(e.Channels)
		slices.Sort(want)
		out["channels"] = slices.Equal(got, want)
	}
	if e.ChannelMode != "" {
		mode := composer.ModeAll
		if p.FirstAvailable() {
			mode = composer.ModeFirstAvailable
		}
		out["channel_mode"] = mode == e.ChannelMode
		if e.ChannelMode == composer.ModeFirstAvailable {
			out["channel order"] = slices.Equal(p.Channels, e.Channels)
		}
	}
	if e.Variants > 0 {
		out["variants"] = len(p.Variants) == e.Variants
	}
	if e.Weights != nil {
		var w []int
		for _, v := range p.Variants {
			w = append(w, v.Weight)
		}
		out["weights"] = slices.Equal(w, e.Weights)
	}
	if e.Discount > 0 {
		out["discount"] = p.CampaignVars.Discount != nil && *p.CampaignVars.Discount == e.Discount
	}
	if e.Coupon != "" {
		out["coupon"] = p.CampaignVars.CouponCode == e.Coupon
	}
	if e.Scheduled != nil {
		out["schedule"] = (p.Schedule != nil) == *e.Scheduled
	}
	if e.Unsupported {
		out["unsupported reported"] = len(p.Unsupported) > 0
	}
	for _, f := range e.Windowed {
		out["window on "+f] = hasWindow(p.Segment, f)
	}
	return out
}

// hasWindow reports whether some condition on field carries "within".
func hasWindow(segment json.RawMessage, field string) bool {
	var g struct {
		Conditions []json.RawMessage `json:"conditions"`
	}
	if json.Unmarshal(segment, &g) != nil {
		return false
	}
	for _, raw := range g.Conditions {
		var c struct {
			Field  string          `json:"field"`
			Within json.RawMessage `json:"within"`
		}
		if json.Unmarshal(raw, &c) == nil && c.Field == field && c.Within != nil {
			return true
		}
		if hasWindow(raw, field) {
			return true
		}
	}
	return false
}

func TestEvaluationSet(t *testing.T) {
	raw, err := os.ReadFile("cases.json")
	if err != nil {
		t.Fatal(err)
	}
	var cases []evalCase
	if err := json.Unmarshal(raw, &cases); err != nil {
		t.Fatal(err)
	}
	real := os.Getenv("EVAL_REAL") == "1" //nolint:forbidigo // the eval is configured by its runner
	opts := anthropic.Options{Timeout: 2 * time.Minute, MaxRetries: 2, Fallbacks: "default"}
	model := "claude-sonnet-5-5"
	if real {
		opts.APIKey = os.Getenv("ANTHROPIC_API_KEY") //nolint:forbidigo // the eval reads its key directly
		if opts.APIKey == "" {
			t.Skip("EVAL_REAL=1 needs ANTHROPIC_API_KEY")
		}
		if m := os.Getenv("LLM_MODEL_PLAN"); m != "" { //nolint:forbidigo // compare models without code changes
			model = m
		}
	} else {
		mock := httptest.NewServer(mockllm.NewServer(&mockllm.Config{DefaultScenario: mockllm.Valid}).Handler())
		defer mock.Close()
		opts.APIKey, opts.BaseURL = "mock", mock.URL
	}
	cat := segmentation.New(segmentation.Limits{MaxDepth: 3, MaxConditions: 20, MaxInValues: 100, MaxAmount: 365}, []string{"tr", "en"})
	comp, err := service.New(anthropic.New(opts, time.Now), localRules{cat}, catalogFor(cat), service.Config{
		PlanModel: model, PlanEffort: "medium", MaxTokens: 16000, MaxRetries: 2, MaxVariants: 10,
	})
	if err != nil {
		t.Fatal(err)
	}

	var valid, checks, passed int
	now := time.Date(2026, 12, 1, 14, 0, 0, 0, time.FixedZone("TRT", 3*3600))
	for _, c := range cases {
		if !real && !c.Mock {
			continue
		}
		t.Run(c.Name, func(t *testing.T) {
			res, err := comp.ExtractPlan(context.Background(), service.PlanInput{
				Brief: c.Brief, Now: now, Timezone: "Europe/Istanbul", AllowedChannels: []string{"sms", "email"}, EnabledLanguages: []string{"tr", "en"},
			})
			if err != nil {
				t.Errorf("no valid plan after %d attempts: %v %v", res.Attempts, err, res.Problems)
				return
			}
			valid++
			judge := func(label string, p composer.Plan, e expect, attempts int) {
				var failed []string
				for name, ok := range score(p, e) {
					checks++
					if ok {
						passed++
					} else {
						failed = append(failed, name)
					}
				}
				t.Logf("%s: attempts %d; failed checks: %v", label, attempts, failed)
				if !real && len(failed) > 0 {
					t.Errorf("%s: the mock should satisfy every check; failed: %v", label, failed)
				}
			}
			judge("plan", res.Plan, c.Expect, res.Attempts)
			plan := res.Plan
			for _, r := range c.Revisions {
				rev, err := comp.RevisePlan(context.Background(), service.RevisePlanInput{
					Current: plan, Instruction: r.Instruction, Now: now, Timezone: "Europe/Istanbul",
					AllowedChannels: []string{"sms", "email"}, EnabledLanguages: []string{"tr", "en"},
				})
				if err != nil {
					t.Errorf("revision %q: no valid plan after %d attempts: %v %v", r.Instruction, rev.Attempts, err, rev.Problems)
					return
				}
				valid++
				judge("revision "+r.Instruction, rev.Plan, r.Expect, rev.Attempts)
				plan = rev.Plan
			}
		})
	}
	t.Logf("valid plans and revisions %d; checks passed %d/%d", valid, passed, checks)
	if real && checks > 0 && float64(passed)/float64(checks) < 0.8 {
		t.Errorf("plan match %.0f%% is below 80%%", 100*float64(passed)/float64(checks))
	}
}
