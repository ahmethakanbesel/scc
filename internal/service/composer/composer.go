package composer

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"sort"
	"strings"

	"github.com/ahmethakanbesel/smart-campaign-composer/internal/domain/composer"

	"github.com/santhosh-tekuri/jsonschema/v6"

	"github.com/ahmethakanbesel/smart-campaign-composer/prompts"
)

// Config selects models and limits per call (DECISIONS.md, 35).
type Config struct {
	PlanModel     string
	PlanEffort    string
	ContentModel  string
	ContentEffort string
	MaxTokens     int64
	MaxRetries    int
	MaxVariants   int
}

// Composer runs plan extraction and content generation.
type Composer struct {
	llm   composer.LLM
	rules RuleChecker
	cfg   Config

	planPrompt     prompts.Prompt
	planSystem     string
	planSchema     *jsonschema.Schema
	planSchemaHash string

	contentPrompt prompts.Prompt
	contentSystem string
	maxLens       map[string]int
	campaignVars  map[string]bool // variables whose value comes from the plan

	revisePrompt   prompts.Prompt
	reviseSystem   string
	reviseSchema   *jsonschema.Schema
	contentRevise  prompts.Prompt
	contentReviseS string
}

// New prepares the prompts and schemas from the catalog. The rendered system prompts stay the same
// between calls so they can be cached.
func New(llm composer.LLM, rules RuleChecker, cat composer.Catalog, cfg Config) (*Composer, error) {
	c := &Composer{llm: llm, rules: rules, cfg: cfg, maxLens: map[string]int{}, campaignVars: map[string]bool{}}
	for _, v := range cat.Variables {
		c.maxLens[v.Name] = v.MaxLen
		if v.Source == "campaign" {
			c.campaignVars[v.Name] = true
		}
	}

	var err error
	if c.planPrompt, err = prompts.Load(prompts.PlanExtraction, 3); err != nil {
		return nil, err
	}
	if c.contentPrompt, err = prompts.Load(prompts.ContentGeneration, 1); err != nil {
		return nil, err
	}
	schemaDoc := planSchema(cat, cfg.MaxVariants)
	schemaJSON, err := json.Marshal(schemaDoc)
	if err != nil {
		return nil, err
	}
	if c.planSchema, err = compileSchema(schemaDoc); err != nil {
		return nil, fmt.Errorf("plan schema: %w", err)
	}
	c.planSchemaHash = hash(schemaJSON)
	c.planSystem = c.planPrompt.Render(map[string]string{"catalog": catalogText(cat), "schema": string(schemaJSON)})

	contentSchema, err := json.Marshal(c.contentSchema(composer.Channels))
	if err != nil {
		return nil, err
	}
	c.contentSystem = c.contentPrompt.Render(map[string]string{
		"variables": variablesText(cat), "schema": string(contentSchema),
	})

	if c.revisePrompt, err = prompts.Load(prompts.PlanRevision, 3); err != nil {
		return nil, err
	}
	if c.contentRevise, err = prompts.Load(prompts.ContentRevision, 1); err != nil {
		return nil, err
	}
	reviseDoc := revisionSchema(schemaDoc)
	reviseJSON, err := json.Marshal(reviseDoc)
	if err != nil {
		return nil, err
	}
	if c.reviseSchema, err = compileSchema(reviseDoc); err != nil {
		return nil, fmt.Errorf("revision schema: %w", err)
	}
	c.reviseSystem = c.revisePrompt.Render(map[string]string{"catalog": catalogText(cat), "schema": string(reviseJSON)})
	c.contentReviseS = c.contentRevise.Render(map[string]string{"variables": variablesText(cat), "schema": string(contentSchema)})
	return c, nil
}

// PlanResult is the outcome of plan extraction.
type PlanResult struct {
	Plan     composer.Plan
	Attempts int
	Problems []composer.Problem // left when every attempt failed
}

// ExtractPlan asks the model for a plan and retries with the problems until it passes or the retries
// run out (ErrInvalid, with the last problems).
func (c *Composer) ExtractPlan(ctx context.Context, in PlanInput) (PlanResult, error) {
	msgs := []composer.Message{{Role: composer.User, Text: in.userMessage()}}
	in.Call.PromptID, in.Call.PromptVersion = c.planPrompt.ID, c.planPrompt.Version
	in.Call.TemplateHash, in.Call.SchemaHash = c.planPrompt.Hash, c.planSchemaHash
	in.Call.InputVars = map[string]any{"now": in.Now, "timezone": in.Timezone, "allowed_channels": in.AllowedChannels, "enabled_languages": in.EnabledLanguages}
	var res PlanResult
	for attempt := 1; attempt <= c.cfg.MaxRetries+1; attempt++ {
		res.Attempts = attempt
		call := in.Call
		call.Attempt = attempt
		resp, err := c.llm.Generate(ctx, composer.Request{
			Model: c.cfg.PlanModel, Effort: c.cfg.PlanEffort, MaxTokens: c.cfg.MaxTokens,
			System: c.planSystem, Messages: msgs, Scenario: in.Scenario, Call: call,
		})
		if err != nil {
			return res, err
		}
		if err := stopError(resp); err != nil {
			return res, err
		}
		plan, problems, err := c.checkPlanReply(ctx, resp.Text, in)
		if err != nil {
			return res, err
		}
		if len(problems) == 0 {
			res.Plan, res.Problems = plan, nil
			return res, nil
		}
		res.Problems = problems
		msgs = append(msgs, composer.Message{Role: composer.Assistant, Text: resp.Text}, composer.Message{Role: composer.User, Text: retryMessage(problems)})
	}
	return res, composer.ErrInvalid
}

// ContentResult is the outcome of one content call.
type ContentResult struct {
	Pieces   []composer.Piece
	Attempts int
	Problems []composer.Problem
}

// GenerateContent writes every channel for one language and variant, streaming text to onText. With an
// instruction it revises in.Current instead. Pieces that still fail after the retries are returned
// with their problems for manual editing.
func (c *Composer) GenerateContent(ctx context.Context, in ContentInput, onText func(string) error) (ContentResult, error) {
	msgs := []composer.Message{{Role: composer.User, Text: in.userMessage()}}
	system, prompt := c.contentSystem, c.contentPrompt
	if in.Instruction != "" {
		system, prompt = c.contentReviseS, c.contentRevise
	}
	in.Call.PromptID, in.Call.PromptVersion = prompt.ID, prompt.Version
	in.Call.TemplateHash = prompt.Hash
	in.Call.SchemaHash = c.planSchemaHash
	in.Call.InputVars = map[string]any{"language": in.Language, "variant": in.Variant, "channels": in.Plan.Channels, "tone": in.Plan.Tone}
	var res ContentResult
	for attempt := 1; attempt <= c.cfg.MaxRetries+1; attempt++ {
		res.Attempts = attempt
		call := in.Call
		call.Attempt = attempt
		resp, err := c.llm.Stream(ctx, composer.Request{
			Model: c.cfg.ContentModel, Effort: c.cfg.ContentEffort, MaxTokens: c.cfg.MaxTokens,
			System: system, Messages: msgs, Scenario: in.Scenario, Call: call,
		}, onText)
		if err != nil {
			return res, err
		}
		if err := stopError(resp); err != nil {
			return res, err
		}
		pieces, problems := c.checkContentReply(resp.Text, in)
		if pieces != nil {
			res.Pieces = pieces
		}
		res.Problems = problems
		if len(problems) == 0 {
			return res, nil
		}
		msgs = append(msgs, composer.Message{Role: composer.Assistant, Text: resp.Text}, composer.Message{Role: composer.User, Text: retryMessage(problems)})
	}
	return res, composer.ErrInvalid
}

func stopError(resp composer.Response) error {
	switch resp.StopReason {
	case composer.StopRefusal:
		return composer.ErrRefused
	case composer.StopMaxTokens:
		return composer.ErrTruncated
	}
	return nil
}

func catalogText(cat composer.Catalog) string {
	var b strings.Builder
	for _, f := range cat.Fields {
		fmt.Fprintf(&b, "- `%s` (%s): %s. Operators: %s.", f.Name, f.Type, f.Description, strings.Join(f.Operators, ", "))
		if len(f.Values) > 0 {
			fmt.Fprintf(&b, " Values: %s.", strings.Join(f.Values, ", "))
		}
		if f.Windowed {
			b.WriteString(` Add "within": {"amount", "unit"} to count only purchases in that recent window.`)
		}
		b.WriteString("\n")
	}
	return strings.TrimRight(b.String(), "\n")
}

func variablesText(cat composer.Catalog) string {
	vars := append([]composer.Variable(nil), cat.Variables...)
	sort.SliceStable(vars, func(i, j int) bool { return vars[i].Source < vars[j].Source })
	var b strings.Builder
	for _, v := range vars {
		fmt.Fprintf(&b, "- `{{ %s }}` (%s, up to %d characters): %s. Example: %s / %s\n", v.Name, v.Source, v.MaxLen, v.Description, v.Examples["tr"], v.Examples["en"])
	}
	return strings.TrimRight(b.String(), "\n")
}

func hash(b []byte) string {
	sum := sha256.Sum256(b)
	return hex.EncodeToString(sum[:])
}
