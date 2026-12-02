package composer

import (
	"context"
	"encoding/json"
	"fmt"
	"maps"
	"strings"
	"time"

	"github.com/ahmethakanbesel/smart-campaign-composer/internal/domain/composer"
)

// revisionSchema wraps the plan schema: {"plan": <plan>, "changes": ["…"]}.
func revisionSchema(planDoc map[string]any) map[string]any {
	plan := maps.Clone(planDoc)
	defs := plan["$defs"]
	delete(plan, "$defs")
	delete(plan, "$schema")
	return map[string]any{
		"$schema":              "https://json-schema.org/draft/2020-12/schema",
		"$defs":                defs,
		"type":                 "object",
		"additionalProperties": false,
		"required":             []string{"plan", "changes"},
		"properties": map[string]any{
			"plan":    plan,
			"changes": map[string]any{"type": "array", "minItems": 1, "maxItems": 10, "items": map[string]any{"type": "string", "minLength": 1, "maxLength": 200}},
		},
	}
}

// RevisePlanInput is what a plan revision needs.
type RevisePlanInput struct {
	Current          composer.Plan
	Instruction      string
	Now              time.Time
	Timezone         string
	AllowedChannels  []string
	EnabledLanguages []string
	Call             composer.CallInfo
	Scenario         string
}

// PlanRevision is a proposed plan with what changed. Nothing is saved: the marketer accepts it.
type PlanRevision struct {
	Plan     composer.Plan
	Changes  []string
	Attempts int
	Problems []composer.Problem
}

func (in RevisePlanInput) userMessage() string {
	current, _ := json.Marshal(in.Current) // plain struct
	return fmt.Sprintf("<now>%s</now>\n<timezone>%s</timezone>\n<allowed_channels>%s</allowed_channels>\n<enabled_languages>%s</enabled_languages>\n<current_plan>\n%s\n</current_plan>\n<instruction>\n%s\n</instruction>",
		in.Now.Format(time.RFC3339), in.Timezone, strings.Join(in.AllowedChannels, ", "), strings.Join(in.EnabledLanguages, ", "), current, in.Instruction)
}

// RevisePlan asks the model to change a plan as instructed. The revised plan passes the same checks as
// a new one; failures go back to the model with their paths.
func (c *Composer) RevisePlan(ctx context.Context, in RevisePlanInput) (PlanRevision, error) {
	msgs := []composer.Message{{Role: composer.User, Text: in.userMessage()}}
	in.Call.PromptID, in.Call.PromptVersion = c.revisePrompt.ID, c.revisePrompt.Version
	in.Call.TemplateHash, in.Call.SchemaHash = c.revisePrompt.Hash, c.planSchemaHash
	in.Call.InputVars = map[string]any{"now": in.Now, "timezone": in.Timezone, "allowed_channels": in.AllowedChannels}
	var res PlanRevision
	for attempt := 1; attempt <= c.cfg.MaxRetries+1; attempt++ {
		res.Attempts = attempt
		call := in.Call
		call.Attempt = attempt
		resp, err := c.llm.Generate(ctx, composer.Request{
			Model: c.cfg.PlanModel, Effort: c.cfg.PlanEffort, MaxTokens: c.cfg.MaxTokens,
			System: c.reviseSystem, Messages: msgs, Scenario: in.Scenario, Call: call,
		})
		if err != nil {
			return res, err
		}
		if err := stopError(resp); err != nil {
			return res, err
		}
		plan, changes, problems, err := c.checkRevision(ctx, resp.Text, in)
		if err != nil {
			return res, err
		}
		if len(problems) == 0 {
			res.Plan, res.Changes, res.Problems = plan, changes, nil
			return res, nil
		}
		res.Problems = problems
		msgs = append(msgs, composer.Message{Role: composer.Assistant, Text: resp.Text}, composer.Message{Role: composer.User, Text: retryMessage(problems)})
	}
	return res, composer.ErrInvalid
}

func (c *Composer) checkRevision(ctx context.Context, text string, in RevisePlanInput) (composer.Plan, []string, []composer.Problem, error) {
	v, problems := extractJSON(text)
	if problems != nil {
		return composer.Plan{}, nil, problems, nil
	}
	if err := c.reviseSchema.Validate(v); err != nil {
		return composer.Plan{}, nil, schemaProblems(err), nil
	}
	obj, _ := v.(map[string]any) // the schema guarantees an object
	var changes []string
	for _, ch := range obj["changes"].([]any) { //nolint:forcetypeassert // checked by the schema
		changes = append(changes, ch.(string)) //nolint:forcetypeassert // checked by the schema
	}
	plan, problems, err := c.checkPlanValue(ctx, obj["plan"], in.AllowedChannels, in.Now)
	for i := range problems {
		problems[i].Path = "/plan" + problems[i].Path
	}
	return plan, changes, problems, err
}
