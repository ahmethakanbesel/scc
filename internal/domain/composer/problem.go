package composer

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

// NewProblem returns a problem at path (a JSON pointer) with a code, a message for the model and
// params for the UI.
func NewProblem(path, code, msg string, params map[string]any) Problem {
	return Problem{Path: path, Code: code, Params: params, Message: msg}
}
