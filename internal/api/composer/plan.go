package composer

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"slices"
	"strings"
	"time"
)

// Plan is a campaign plan (docs/llm.md).
type Plan struct {
	Name         string          `json:"name"`
	Segment      json.RawMessage `json:"segment"`
	Channels     []string        `json:"channels"`
	ChannelMode  string          `json:"channel_mode,omitempty"` // ModeAll or ModeFirstAvailable; empty in plans saved before it existed means ModeAll
	Schedule     *Schedule       `json:"schedule"`
	Variants     []Variant       `json:"variants"`
	Tone         string          `json:"tone"`
	CampaignVars CampaignVars    `json:"campaign_vars"`
	Assumptions  []string        `json:"assumptions"`
	Unsupported  []string        `json:"unsupported"`
}

// Schedule is when to send; nil means as soon as approved.
type Schedule struct {
	SendAt time.Time `json:"send_at"`
}

// Variant is one A/B version.
type Variant struct {
	Key    string `json:"key"`
	Angle  string `json:"angle"`
	Weight int    `json:"weight"`
}

// CampaignVars are values the brief states; content uses them as placeholders.
type CampaignVars struct {
	Discount   *int   `json:"discount,omitempty"`
	CouponCode string `json:"coupon_code,omitempty"`
	ExpiryDate string `json:"expiry_date,omitempty"`
}

// Has reports whether the plan gives the campaign variable a value. Content may use a campaign
// placeholder only then; otherwise it would be sent empty ("use code  at checkout").
func (v CampaignVars) Has(name string) bool {
	switch name {
	case "discount":
		return v.Discount != nil
	case "coupon_code":
		return v.CouponCode != ""
	case "expiry_date":
		return v.ExpiryDate != ""
	}
	return false
}

// Catalog is what the composer knows about segmentation: field and variable definitions and the
// rule schema. It carries no customer data.
type Catalog struct {
	Fields     []Field
	Variables  []Variable
	RuleSchema map[string]any
}

// Field is a segment field.
type Field struct {
	Name        string
	Type        string
	Operators   []string
	Values      []string
	Description string
	Windowed    bool // a total a condition can limit to a recent window with "within"
}

// Variable is a content placeholder.
type Variable struct {
	Name        string
	Source      string
	MaxLen      int
	Examples    map[string]string
	Description string
}

// RuleChecker checks a segment rule (segmentation's POST /rules/validate) and returns it normalized.
type RuleChecker interface {
	CheckRule(ctx context.Context, rule json.RawMessage) (json.RawMessage, []Problem, error)
}

// Channels the product can send on.
var Channels = []string{"sms", "email"}

// Channel modes (DECISIONS.md, 41).
const (
	// ModeAll sends on every channel of the plan.
	ModeAll = "all"
	// ModeFirstAvailable reads the channels as an order of preference: each customer gets one message,
	// on the first channel that can reach them.
	ModeFirstAvailable = "first_available"
)

// FirstAvailable reports whether the plan sends each customer at most one message, on the first of its
// channels that can reach them.
func (p Plan) FirstAvailable() bool {
	return p.ChannelMode == ModeFirstAvailable && len(p.Channels) > 1
}

const maxScheduleAhead = 90 * 24 * time.Hour

func planSchema(cat Catalog, maxVariants int) map[string]any {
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
			"channels":     map[string]any{"type": "array", "minItems": 1, "uniqueItems": true, "items": map[string]any{"enum": Channels}},
			"channel_mode": map[string]any{"enum": []string{ModeAll, ModeFirstAvailable}},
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
	Call             CallInfo
	Scenario         string
}

func (in PlanInput) userMessage() string {
	return fmt.Sprintf("<now>%s</now>\n<timezone>%s</timezone>\n<allowed_channels>%s</allowed_channels>\n<enabled_languages>%s</enabled_languages>\n<brief>\n%s\n</brief>",
		in.Now.Format(time.RFC3339), in.Timezone, strings.Join(in.AllowedChannels, ", "), strings.Join(in.EnabledLanguages, ", "), in.Brief)
}

// checkBusiness applies the business rules to a plan that matches the schema: channels the user may
// use, variant keys and weights, schedule window. Segment rules are checked by segmentation.
func checkBusiness(p Plan, allowedChannels []string, maxVariants int, now time.Time) []Problem {
	var out []Problem
	for i, ch := range p.Channels {
		if !slices.Contains(allowedChannels, ch) {
			out = append(out, problem(fmt.Sprintf("/channels/%d", i), CodeChannelNotAllowed,
				fmt.Sprintf("channel %s is not allowed; allowed channels: %s", ch, strings.Join(allowedChannels, ", ")), map[string]any{"channel": ch}))
		}
	}
	if len(p.Variants) > maxVariants {
		out = append(out, problem("/variants", CodeTooManyVariants, fmt.Sprintf("at most %d variants are allowed", maxVariants), map[string]any{"max": maxVariants}))
	}
	sum := 0
	keys := map[string]bool{}
	for i, v := range p.Variants {
		sum += v.Weight
		if keys[v.Key] {
			out = append(out, problem(fmt.Sprintf("/variants/%d/key", i), CodeDuplicateVariant, "variant keys must be unique", map[string]any{"key": v.Key}))
		}
		keys[v.Key] = true
	}
	if sum != 100 {
		out = append(out, problem("/variants", CodeWeightsSum, fmt.Sprintf("variant weights add up to %d; they must add up to 100", sum), map[string]any{"sum": sum}))
	}
	if p.Schedule != nil {
		switch {
		case !p.Schedule.SendAt.After(now):
			out = append(out, problem("/schedule/send_at", CodeScheduleInPast, "send_at must be in the future; use null to send right away", nil))
		case p.Schedule.SendAt.Sub(now) > maxScheduleAhead:
			out = append(out, problem("/schedule/send_at", CodeScheduleTooFar, "send_at must be within 90 days", nil))
		}
	}
	return out
}

func (c *Composer) checkPlanReply(ctx context.Context, text string, in PlanInput) (Plan, []Problem, error) {
	v, problems := extractJSON(text)
	if problems != nil {
		return Plan{}, problems, nil
	}
	return c.checkPlanValue(ctx, v, in.AllowedChannels, in.Now)
}

// CheckPlan runs a hand-edited plan through the same checks as Claude's: schema, segment rule,
// business rules. It returns the plan with its segment normalized.
func (c *Composer) CheckPlan(ctx context.Context, p Plan, allowedChannels []string, now time.Time) (Plan, []Problem, error) {
	if p.Assumptions == nil {
		p.Assumptions = []string{}
	}
	if p.Unsupported == nil {
		p.Unsupported = []string{}
	}
	if p.ChannelMode == "" {
		p.ChannelMode = ModeAll
	}
	raw, err := json.Marshal(p)
	if err != nil {
		return Plan{}, nil, err
	}
	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.UseNumber()
	var v any
	if err := dec.Decode(&v); err != nil {
		return Plan{}, nil, err
	}
	return c.checkPlanValue(ctx, v, allowedChannels, now)
}

func (c *Composer) checkPlanValue(ctx context.Context, v any, allowedChannels []string, now time.Time) (Plan, []Problem, error) {
	if err := c.planSchema.Validate(v); err != nil {
		return Plan{}, schemaProblems(err), nil
	}
	raw, _ := json.Marshal(v) // re-encoding a decoded value can't fail
	var p Plan
	if err := json.Unmarshal(raw, &p); err != nil {
		return Plan{}, []Problem{problem("", CodeSchema, err.Error(), nil)}, nil
	}
	normalized, ruleProblems, err := c.rules.CheckRule(ctx, p.Segment)
	if err != nil {
		return Plan{}, nil, err
	}
	var problems []Problem
	for _, rp := range ruleProblems {
		rp.Path = "/segment" + rp.Path
		problems = append(problems, rp)
	}
	if len(ruleProblems) == 0 {
		p.Segment = normalized
	}
	problems = append(problems, checkBusiness(p, allowedChannels, c.cfg.MaxVariants, now)...)
	if !p.FirstAvailable() {
		p.ChannelMode = ModeAll // a fallback needs two channels; with one it is the same as all
	}
	return p, problems, nil
}
