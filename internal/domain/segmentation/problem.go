package segmentation

import (
	"fmt"
	"sort"
	"strings"
)

// Problem is one reason a rule was rejected. Path is a JSON pointer into the rule; Code and Params are
// stable so the UI can translate them; String gives an English sentence for the LLM retry message.
type Problem struct {
	Path   string         `json:"path"`
	Code   string         `json:"code"`
	Params map[string]any `json:"params,omitempty"`
}

// Problem codes.
const (
	CodeInvalidJSON        = "invalid_json"
	CodeNotObject          = "not_object"
	CodeUnknownKey         = "unknown_key"
	CodeMissingKey         = "missing_key"
	CodeInvalidGroupOp     = "invalid_group_op"
	CodeNotNeedsOne        = "not_needs_one_item"
	CodeEmptyGroup         = "empty_group"
	CodeUnknownField       = "unknown_field"
	CodeOperatorNotAllowed = "operator_not_allowed"
	CodeValueRequired      = "value_required"
	CodeValueNotAllowed    = "value_not_allowed"
	CodeValueType          = "value_type"
	CodeUnknownValue       = "unknown_value"
	CodeTooDeep            = "too_deep"
	CodeTooManyConditions  = "too_many_conditions"
	CodeTooManyValues      = "too_many_values"
	CodeAmountOutOfRange   = "amount_out_of_range"
	CodeUnknownUnit        = "unknown_unit"
	CodeRangeOrder         = "range_order"
	CodeEmptyValues        = "empty_values"
	CodeWithinNotAllowed   = "within_not_allowed"
)

var messages = map[string]string{
	CodeInvalidJSON:        "is not valid JSON: {error}",
	CodeNotObject:          "must be an object",
	CodeUnknownKey:         "has an unknown key {key}",
	CodeMissingKey:         "is missing {key}",
	CodeInvalidGroupOp:     "{op} is not a group operator; use and, or or not",
	CodeNotNeedsOne:        "a not group must hold exactly one item, found {count}",
	CodeEmptyGroup:         "a group needs at least one item",
	CodeUnknownField:       "{field} is not a known field; known fields: {known}",
	CodeOperatorNotAllowed: "{operator} is not allowed for {type} field {field}; allowed: {allowed}",
	CodeValueRequired:      "{operator} needs a value",
	CodeValueNotAllowed:    "{operator} takes no value",
	CodeValueType:          "must be {expected}",
	CodeUnknownValue:       "{value} is not a value of {field}{suggestion}; allowed: {allowed}",
	CodeTooDeep:            "groups are nested deeper than {max} levels",
	CodeTooManyConditions:  "the rule has {count} conditions; at most {max} are allowed",
	CodeTooManyValues:      "the list has {count} values; at most {max} are allowed",
	CodeAmountOutOfRange:   "amount must be between 1 and {max}",
	CodeUnknownUnit:        "{unit} is not a unit; use day, week or month",
	CodeRangeOrder:         "min must not be greater than max",
	CodeEmptyValues:        "the list needs at least one value",
	CodeWithinNotAllowed:   "{field} can't be limited to a window; within works only on totals",
}

// String renders the problem as "<path>: <message>".
func (p Problem) String() string {
	msg := messages[p.Code]
	if msg == "" {
		msg = p.Code
	}
	keys := make([]string, 0, len(p.Params))
	for k := range p.Params {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	for _, k := range keys {
		msg = strings.ReplaceAll(msg, "{"+k+"}", fmt.Sprint(p.Params[k]))
	}
	msg = strings.ReplaceAll(msg, "{suggestion}", "")
	path := p.Path
	if path == "" {
		path = "/"
	}
	return path + ": " + msg
}

// CheckError lists the problems found in a rule; it is an error when not empty.
type CheckError []Problem

// Error joins the problems, one per line.
func (ps CheckError) Error() string {
	lines := make([]string, len(ps))
	for i, p := range ps {
		lines[i] = p.String()
	}
	return strings.Join(lines, "\n")
}
