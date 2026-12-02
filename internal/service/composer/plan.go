package composer

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"time"

	"github.com/ahmethakanbesel/smart-campaign-composer/internal/domain/composer"
)

// RuleChecker checks a segment rule (segmentation's POST /rules/validate) and returns it normalized.
type RuleChecker interface {
	CheckRule(ctx context.Context, rule json.RawMessage) (json.RawMessage, []composer.Problem, error)
}

func planSchema(cat composer.Catalog, maxVariants int) map[string]any {
	defs, _ := cat.RuleSchema["$defs"].(map[string]any)
	root, _ := cat.RuleSchema["$ref"].(string)
	str := func(max int) map[string]any {
		return map[string]any{"type": "string", "minLength": 1, "maxLength": max}
	}
	return map[string]any{
		"$schema":              "https://json-schema.org/draft/2020-12/schema",
		"$defs":                defs,
		"type":                 "object",
		"additionalProperties": false,
		"required":             []string{"name", "segment", "channels", "channel_mode", "schedule", "variants", "tone", "campaign_vars", "assumptions", "unsupported"},
		"properties": map[string]any{
			"name":         str(80),
			"segment":      map[string]any{"$ref": root},
			"channels":     map[string]any{"type": "array", "minItems": 1, "uniqueItems": true, "items": map[string]any{"enum": composer.Channels}},
			"channel_mode": map[string]any{"enum": []string{composer.ModeAll, composer.ModeFirstAvailable}},
			"schedule": map[string]any{"oneOf": []any{
				map[string]any{"type": "null"},
				map[string]any{"type": "object", "additionalProperties": false, "required": []string{"send_at"},
					"properties": map[string]any{"send_at": map[string]any{"type": "string", "format": "date-time"}}},
			}},
			"variants": map[string]any{"type": "array", "minItems": 1, "maxItems": maxVariants, "items": map[string]any{
				"type": "object", "additionalProperties": false, "required": []string{"key", "angle", "weight"},
				"properties": map[string]any{
					"key":    map[string]any{"type": "string", "pattern": "^[A-Z]$"},
					"angle":  str(120),
					"weight": map[string]any{"type": "integer", "minimum": 1, "maximum": 100},
				},
			}},
			"tone": str(120),
			"campaign_vars": map[string]any{"type": "object", "additionalProperties": false, "properties": map[string]any{
				"discount":    map[string]any{"type": "integer", "minimum": 1, "maximum": 100},
				"coupon_code": map[string]any{"type": "string", "pattern": "^[A-Z0-9]{3,16}$"},
				"expiry_date": map[string]any{"type": "string", "format": "date"},
			}},
			"assumptions": map[string]any{"type": "array", "maxItems": 10, "items": str(300)},
			"unsupported": map[string]any{"type": "array", "maxItems": 10, "items": str(300)},
		},
	}
}

// PlanInput is what plan extraction needs.
type PlanInput struct {
	Brief            string
	Now              time.Time
	Timezone         string
	AllowedChannels  []string
	EnabledLanguages []string
	Call             composer.CallInfo
	Scenario         string
}

func (in PlanInput) userMessage() string {
	return fmt.Sprintf("<now>%s</now>\n<timezone>%s</timezone>\n<allowed_channels>%s</allowed_channels>\n<enabled_languages>%s</enabled_languages>\n<brief>\n%s\n</brief>",
		in.Now.Format(time.RFC3339), in.Timezone, strings.Join(in.AllowedChannels, ", "), strings.Join(in.EnabledLanguages, ", "), in.Brief)
}

func (c *Composer) checkPlanReply(ctx context.Context, text string, in PlanInput) (composer.Plan, []composer.Problem, error) {
	v, problems := extractJSON(text)
	if problems != nil {
		return composer.Plan{}, problems, nil
	}
	return c.checkPlanValue(ctx, v, in.AllowedChannels, in.Now)
}

// CheckPlan runs a hand-edited plan through the same checks as Claude's: schema, segment rule,
// business rules. It returns the plan with its segment normalized.
func (c *Composer) CheckPlan(ctx context.Context, p composer.Plan, allowedChannels []string, now time.Time) (composer.Plan, []composer.Problem, error) {
	if p.Assumptions == nil {
		p.Assumptions = []string{}
	}
	if p.Unsupported == nil {
		p.Unsupported = []string{}
	}
	if p.ChannelMode == "" {
		p.ChannelMode = composer.ModeAll
	}
	raw, err := json.Marshal(p)
	if err != nil {
		return composer.Plan{}, nil, err
	}
	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.UseNumber()
	var v any
	if err := dec.Decode(&v); err != nil {
		return composer.Plan{}, nil, err
	}
	return c.checkPlanValue(ctx, v, allowedChannels, now)
}

func (c *Composer) checkPlanValue(ctx context.Context, v any, allowedChannels []string, now time.Time) (composer.Plan, []composer.Problem, error) {
	if err := c.planSchema.Validate(v); err != nil {
		return composer.Plan{}, schemaProblems(err), nil
	}
	raw, _ := json.Marshal(v) // re-encoding a decoded value can't fail
	var p composer.Plan
	if err := json.Unmarshal(raw, &p); err != nil {
		return composer.Plan{}, []composer.Problem{composer.NewProblem("", composer.CodeSchema, err.Error(), nil)}, nil
	}
	normalized, ruleProblems, err := c.rules.CheckRule(ctx, p.Segment)
	if err != nil {
		return composer.Plan{}, nil, err
	}
	var problems []composer.Problem
	for _, rp := range ruleProblems {
		rp.Path = "/segment" + rp.Path
		problems = append(problems, rp)
	}
	if len(ruleProblems) == 0 {
		p.Segment = normalized
	}
	problems = append(problems, composer.CheckRules(p, allowedChannels, c.cfg.MaxVariants, now)...)
	if !p.FirstAvailable() {
		p.ChannelMode = composer.ModeAll // a fallback needs two channels; with one it is the same as all
	}
	return p, problems, nil
}
