package composer

import (
	"encoding/json"
	"fmt"
	"slices"
	"strings"
	"unicode/utf8"

	"github.com/ahmethakanbesel/smart-campaign-composer/internal/domain/emailhtml"
	"github.com/ahmethakanbesel/smart-campaign-composer/internal/domain/personalize"
)

// Email field limits (FEATURES.md, F4).
var emailLimits = map[string]int{"subject": 80, "preview": 140, "headline": 80, "button": 30, "body": 1200}

// EmailFields in display order.
var EmailFields = []string{"subject", "preview", "headline", "body", "button"}

// ContentInput is what one content call needs: one language and one variant, every channel.
type ContentInput struct {
	Brief    string
	Plan     Plan
	Language string
	Variant  Variant
	Call     CallInfo
	Scenario string
	// Instruction and Current turn the call into a revision of the current content.
	Instruction string
	Current     map[string]map[string]string // channel → fields
}

// Piece is the content of one channel for one language and variant.
type Piece struct {
	Channel  string
	Fields   map[string]string
	Problems []Problem
}

func (c *Composer) contentSchema(channels []string) map[string]any {
	str := func(max int) map[string]any {
		return map[string]any{"type": "string", "minLength": 1, "maxLength": max * 3}
	}
	props := map[string]any{}
	if slices.Contains(channels, "sms") {
		props["sms"] = map[string]any{"type": "object", "additionalProperties": false, "required": []string{"text"},
			"properties": map[string]any{"text": str(personalize.SMSLimit)}}
	}
	if slices.Contains(channels, "email") {
		emailProps := map[string]any{}
		for _, f := range EmailFields {
			emailProps[f] = str(emailLimits[f])
		}
		props["email"] = map[string]any{"type": "object", "additionalProperties": false, "required": EmailFields, "properties": emailProps}
	}
	return map[string]any{
		"$schema": "https://json-schema.org/draft/2020-12/schema", "type": "object", "additionalProperties": false,
		"required": slices.Clone(channels), "properties": props,
	}
}

func (in ContentInput) userMessage() string {
	var vars []string
	if in.Plan.CampaignVars.Discount != nil {
		vars = append(vars, fmt.Sprintf("discount: %d%%", *in.Plan.CampaignVars.Discount))
	}
	if in.Plan.CampaignVars.CouponCode != "" {
		vars = append(vars, "coupon_code: "+in.Plan.CampaignVars.CouponCode)
	}
	if in.Plan.CampaignVars.ExpiryDate != "" {
		vars = append(vars, "expiry_date: "+in.Plan.CampaignVars.ExpiryDate)
	}
	return fmt.Sprintf(`<language>%s</language>
<channels>%s</channels>
<sms_limit>%d</sms_limit>
<variant key="%s">%s</variant>
<tone>%s</tone>
<campaign_values>%s</campaign_values>
<brief>
%s
</brief>`, in.Language, strings.Join(in.Plan.Channels, ", "), personalize.SMSBudget(in.Language),
		in.Variant.Key, in.Variant.Angle, in.Plan.Tone, strings.Join(vars, "; "), in.Brief) + in.revision()
}

func (in ContentInput) revision() string {
	if in.Instruction == "" {
		return ""
	}
	current, _ := json.Marshal(in.Current) // plain maps
	return "\n<current_content>\n" + string(current) + "\n</current_content>\n<instruction>\n" + in.Instruction + "\n</instruction>"
}

// CheckPiece checks one channel's fields: template syntax, known placeholders, campaign placeholders
// the plan gives a value, limits at maximum length, the link, no literal links or contact details,
// and (for Turkish) no suffix after a placeholder. It is used for generated and hand-edited content
// alike; vars are the plan's campaign values.
func (c *Composer) CheckPiece(channel, language string, fields map[string]string, vars CampaignVars) []Problem {
	var out []Problem
	check := func(field, text string, limit int, wantLink bool) {
		path := "/" + channel + "/" + field
		if field == "body" && emailhtml.IsHTML(text) {
			// Hand edits may use simple formatting; anything outside the allowed tags is refused and
			// the length counts the visible text.
			if emailhtml.Clean(text) != text {
				out = append(out, problem(path, CodeHTMLNotAllowed, "use only simple formatting: paragraphs, bold, italic, lists", nil))
				return
			}
			text = emailhtml.Text(text)
		}
		if strings.TrimSpace(text) == "" {
			out = append(out, problem(path, CodeEmpty, field+" must not be empty", nil))
			return
		}
		tpl, err := personalize.Parse(text)
		if err != nil {
			out = append(out, problem(path, CodeInvalidTemplate, "invalid placeholder: "+err.Error(), nil))
			return
		}
		for _, name := range tpl.Variables() {
			if _, ok := c.maxLens[name]; !ok {
				out = append(out, problem(path, CodeUnknownVariable, fmt.Sprintf("{{ %s }} is not an allowed placeholder", name), map[string]any{"variable": name}))
			} else if c.campaignVars[name] && !vars.Has(name) {
				out = append(out, problem(path, CodeCampaignValueMissing, fmt.Sprintf("the plan sets no %s, so {{ %s }} would be empty; leave it out and don't mention it", name, name), map[string]any{"variable": name}))
			}
		}
		out = append(out, contactProblems(path, text)...)
		if n := tpl.MaxLen(c.maxLens); n > limit {
			out = append(out, problem(path, CodeTooLong, fmt.Sprintf("%s is %d characters with placeholders at their longest; the limit is %d", field, n, limit),
				map[string]any{"length": n, "limit": limit}))
		}
		hasLink := slices.Contains(tpl.Variables(), "link")
		if wantLink && !hasLink {
			out = append(out, problem(path, CodeLinkMissing, "the SMS must contain {{ link }}", nil))
		}
		if !wantLink && hasLink {
			out = append(out, problem(path, CodeUnknownVariable, "{{ link }} belongs only in the SMS; the email button links to it", map[string]any{"variable": "link"}))
		}
		if language == "tr" {
			for _, name := range tpl.SuffixAfterPlaceholder() {
				out = append(out, problem(path, CodeSuffix, fmt.Sprintf("{{ %s }} is directly followed by a suffix or apostrophe; rephrase so nothing is attached to the placeholder", name), map[string]any{"variable": name}))
			}
		}
	}
	switch channel {
	case "sms":
		check("text", fields["text"], personalize.SMSBudget(language), true)
	case "email":
		for _, f := range EmailFields {
			check(f, fields[f], emailLimits[f], false)
		}
	}
	return out
}

func (c *Composer) checkContentReply(text string, in ContentInput) ([]Piece, []Problem) {
	v, problems := extractJSON(text)
	if problems != nil {
		return nil, problems
	}
	schema, err := compileSchema(c.contentSchema(in.Plan.Channels))
	if err != nil {
		return nil, []Problem{problem("", CodeSchema, err.Error(), nil)}
	}
	if err := schema.Validate(v); err != nil {
		return nil, schemaProblems(err)
	}
	obj, _ := v.(map[string]any) // extractJSON guarantees an object
	var pieces []Piece
	for _, ch := range in.Plan.Channels {
		raw, _ := obj[ch].(map[string]any)
		fields := map[string]string{}
		for k, val := range raw {
			s, _ := val.(string)
			fields[k] = s
		}
		p := Piece{Channel: ch, Fields: fields, Problems: c.CheckPiece(ch, in.Language, fields, in.Plan.CampaignVars)}
		problems = append(problems, p.Problems...)
		pieces = append(pieces, p)
	}
	return pieces, problems
}

// Length reports a field's length with placeholders at their longest (for the UI counters).
func (c *Composer) Length(text string) int {
	tpl, err := personalize.Parse(text)
	if err != nil {
		return utf8.RuneCountInString(text)
	}
	return tpl.MaxLen(c.maxLens)
}
