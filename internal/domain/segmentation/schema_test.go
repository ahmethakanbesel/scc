package segmentation_test

import (
	"bytes"
	"encoding/json"
	"testing"

	"github.com/santhosh-tekuri/jsonschema/v6"

	"github.com/ahmethakanbesel/smart-campaign-composer/internal/domain/segmentation"
)

func TestRuleSchema(t *testing.T) {
	cat := segmentation.New(segmentation.Limits{MaxDepth: 2, MaxConditions: 20, MaxInValues: 5, MaxAmount: 365}, []string{"tr", "en"})
	raw, err := json.Marshal(cat.RuleSchema())
	if err != nil {
		t.Fatal(err)
	}
	doc, err := jsonschema.UnmarshalJSON(bytes.NewReader(raw))
	if err != nil {
		t.Fatal(err)
	}
	c := jsonschema.NewCompiler()
	if err := c.AddResource("rule.json", doc); err != nil {
		t.Fatal(err)
	}
	schema, err := c.Compile("rule.json")
	if err != nil {
		t.Fatalf("schema does not compile: %v", err)
	}

	tests := []struct {
		name  string
		rule  string
		valid bool
	}{
		{name: "example", valid: true, rule: `{"op":"and","conditions":[{"field":"city","operator":"eq","value":"İstanbul"},{"field":"last_cart_add_at","operator":"within_last","value":{"amount":30,"unit":"day"}},{"field":"cart_open","operator":"eq","value":true}]}`},
		{name: "nested within depth", valid: true, rule: `{"op":"or","conditions":[{"op":"not","conditions":[{"field":"last_purchase_at","operator":"is_null"}]}]}`},
		{name: "too deep", valid: false, rule: `{"op":"or","conditions":[{"op":"and","conditions":[{"op":"and","conditions":[{"field":"cart_open","operator":"eq","value":true}]}]}]}`},
		{name: "wrong operator for field", valid: false, rule: `{"op":"and","conditions":[{"field":"cart_open","operator":"gt","value":true}]}`},
		{name: "any city", valid: true, rule: `{"op":"and","conditions":[{"field":"city","operator":"in","value":["Düzce","Paris"]}]}`},
		{name: "empty city", valid: false, rule: `{"op":"and","conditions":[{"field":"city","operator":"eq","value":""}]}`},
		{name: "unknown tier", valid: false, rule: `{"op":"and","conditions":[{"field":"loyalty_tier","operator":"eq","value":"diamond"}]}`},
		{name: "total in a window", valid: true, rule: `{"op":"and","conditions":[{"field":"total_spent","operator":"gte","value":250,"within":{"amount":1,"unit":"month"}}]}`},
		{name: "window on a field that isn't a total", valid: false, rule: `{"op":"and","conditions":[{"field":"city","operator":"eq","value":"Bursa","within":{"amount":1,"unit":"month"}}]}`},
		{name: "value on is_null", valid: false, rule: `{"op":"and","conditions":[{"field":"last_purchase_at","operator":"is_null","value":1}]}`},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			inst, err := jsonschema.UnmarshalJSON(bytes.NewReader([]byte(tt.rule)))
			if err != nil {
				t.Fatal(err)
			}
			if got := schema.Validate(inst) == nil; got != tt.valid {
				t.Errorf("valid = %v, want %v (%v)", got, tt.valid, schema.Validate(inst))
			}
		})
	}
}
