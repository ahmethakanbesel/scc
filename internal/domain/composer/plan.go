package composer

import (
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

// CheckRules applies the business rules to a plan that matches the schema: channels the user may
// use, variant keys and weights, schedule window. Segment rules are checked by segmentation.
func CheckRules(p Plan, allowedChannels []string, maxVariants int, now time.Time) []Problem {
	var out []Problem
	for i, ch := range p.Channels {
		if !slices.Contains(allowedChannels, ch) {
			out = append(out, NewProblem(fmt.Sprintf("/channels/%d", i), CodeChannelNotAllowed,
				fmt.Sprintf("channel %s is not allowed; allowed channels: %s", ch, strings.Join(allowedChannels, ", ")), map[string]any{"channel": ch}))
		}
	}
	if len(p.Variants) > maxVariants {
		out = append(out, NewProblem("/variants", CodeTooManyVariants, fmt.Sprintf("at most %d variants are allowed", maxVariants), map[string]any{"max": maxVariants}))
	}
	sum := 0
	keys := map[string]bool{}
	for i, v := range p.Variants {
		sum += v.Weight
		if keys[v.Key] {
			out = append(out, NewProblem(fmt.Sprintf("/variants/%d/key", i), CodeDuplicateVariant, "variant keys must be unique", map[string]any{"key": v.Key}))
		}
		keys[v.Key] = true
	}
	if sum != 100 {
		out = append(out, NewProblem("/variants", CodeWeightsSum, fmt.Sprintf("variant weights add up to %d; they must add up to 100", sum), map[string]any{"sum": sum}))
	}
	if p.Schedule != nil {
		switch {
		case !p.Schedule.SendAt.After(now):
			out = append(out, NewProblem("/schedule/send_at", CodeScheduleInPast, "send_at must be in the future; use null to send right away", nil))
		case p.Schedule.SendAt.Sub(now) > maxScheduleAhead:
			out = append(out, NewProblem("/schedule/send_at", CodeScheduleTooFar, "send_at must be within 90 days", nil))
		}
	}
	return out
}
