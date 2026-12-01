package composer

import (
	"fmt"
	"sort"
	"strings"
)

// Problem is one reason a reply was rejected. Code and Params are stable for the UI; Message is
// English for the retry prompt and logs.
type Problem struct {
	Path    string         `json:"path"`
	Code    string         `json:"code"`
	Params  map[string]any `json:"params,omitempty"`
	Message string         `json:"message"`
}

// Problem codes added by the composer (rule codes come from segmentation).
const (
	CodeNotJSON           = "not_json"
	CodeSchema            = "schema"
	CodeChannelNotAllowed = "channel_not_allowed"
	CodeWeightsSum        = "weights_sum"
	CodeDuplicateVariant  = "duplicate_variant"
	CodeTooManyVariants   = "too_many_variants"
	CodeScheduleInPast    = "schedule_in_past"
	CodeScheduleTooFar    = "schedule_too_far"
	CodeTooLong           = "too_long"
	CodeUnknownVariable   = "unknown_variable"
	CodeInvalidTemplate   = "invalid_template"
	CodeSuffix            = "suffix_after_placeholder"
	CodeLinkMissing       = "link_missing"
	CodeHTMLNotAllowed    = "html_not_allowed"
	CodeEmpty             = "empty"
	// CodeCampaignValueMissing: a campaign placeholder the plan sets no value for.
	CodeCampaignValueMissing = "campaign_value_missing"
	// Literal contact details: the only link is {{ link }}, and content never carries contact data.
	CodeURLNotAllowed   = "url_not_allowed"
	CodeEmailNotAllowed = "email_address_not_allowed"
	CodePhoneNotAllowed = "phone_number_not_allowed"
)

func problem(path, code, msg string, params map[string]any) Problem {
	return Problem{Path: path, Code: code, Params: params, Message: msg}
}

// retryMessage asks the model to fix its previous reply.
func retryMessage(problems []Problem) string {
	sorted := append([]Problem(nil), problems...)
	sort.SliceStable(sorted, func(i, j int) bool { return sorted[i].Path < sorted[j].Path })
	var b strings.Builder
	b.WriteString("Your previous answer did not pass the checks. Fix these problems and answer again with the complete JSON object only:\n")
	for _, p := range sorted {
		path := p.Path
		if path == "" {
			path = "/"
		}
		fmt.Fprintf(&b, "- %s: %s\n", path, p.Message)
	}
	return b.String()
}
