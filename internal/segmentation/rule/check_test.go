package rule_test

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/google/go-cmp/cmp"

	"github.com/ahmethakanbesel/smart-campaign-composer/internal/segmentation/catalog"
	"github.com/ahmethakanbesel/smart-campaign-composer/internal/segmentation/rule"
)

var cat = catalog.New(catalog.Limits{MaxDepth: 3, MaxConditions: 5, MaxInValues: 3, MaxAmount: 365}, []string{"tr", "en"})

func TestCheckNormalizes(t *testing.T) {
	tests := []struct {
		name string
		in   string
		want string
	}{
		{
			name: "example rule",
			in:   `{"op":"and","conditions":[{"field":"city","operator":"eq","value":"İstanbul"},{"field":"last_cart_add_at","operator":"within_last","value":{"amount":30,"unit":"day"}},{"field":"cart_open","operator":"eq","value":true}]}`,
			want: `{"conditions":[{"field":"city","operator":"eq","value":"İstanbul"},{"field":"last_cart_add_at","operator":"within_last","value":{"amount":30,"unit":"day"}},{"field":"cart_open","operator":"eq","value":true}],"op":"and"}`,
		},
		{
			name: "enum values ignore case and take the catalog spelling",
			in:   `{"op":"or","conditions":[{"field":"loyalty_tier","operator":"in","value":["GOLD","Silver","gold"]}]}`,
			want: `{"conditions":[{"field":"loyalty_tier","operator":"in","value":["gold","silver"]}],"op":"or"}`,
		},
		{
			name: "any city, trimmed, in its own spelling",
			in:   `{"op":"and","conditions":[{"field":"city","operator":"eq","value":"  Düzce "}]}`,
			want: `{"conditions":[{"field":"city","operator":"eq","value":"Düzce"}],"op":"and"}`,
		},
		{
			name: "city list drops spellings of the same city",
			in:   `{"op":"and","conditions":[{"field":"city","operator":"not_in","value":["Şanlıurfa","SANLIURFA","Kahramanmaraş"]}]}`,
			want: `{"conditions":[{"field":"city","operator":"not_in","value":["Şanlıurfa","Kahramanmaraş"]}],"op":"and"}`,
		},
		{
			name: "plural units are accepted",
			in:   `{"op":"and","conditions":[{"field":"signup_at","operator":"not_within_last","value":{"amount":2,"unit":"weeks"}}]}`,
			want: `{"conditions":[{"field":"signup_at","operator":"not_within_last","value":{"amount":2,"unit":"week"}}],"op":"and"}`,
		},
		{
			name: "total limited to a window",
			in:   `{"op":"and","conditions":[{"field":"total_spent","operator":"gte","value":250,"within":{"amount":1,"unit":"months"}}]}`,
			want: `{"conditions":[{"field":"total_spent","operator":"gte","value":250,"within":{"amount":1,"unit":"month"}}],"op":"and"}`,
		},
		{
			name: "nested not and null check",
			in:   `{"op":"and","conditions":[{"op":"not","conditions":[{"field":"last_purchase_at","operator":"is_null"}]},{"field":"total_spent","operator":"between","value":{"min":100,"max":500.5}}]}`,
			want: `{"conditions":[{"conditions":[{"field":"last_purchase_at","operator":"is_null"}],"op":"not"},{"field":"total_spent","operator":"between","value":{"min":100,"max":500.5}}],"op":"and"}`,
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			r, problems := rule.Check([]byte(tt.in), cat)
			if len(problems) > 0 {
				t.Fatalf("Check() problems:\n%v", problems)
			}
			got, err := json.Marshal(r)
			if err != nil {
				t.Fatal(err)
			}
			if diff := cmp.Diff(tt.want, string(got)); diff != "" {
				t.Errorf("normalized rule (-want +got):\n%s", diff)
			}
		})
	}
}

func TestCheckProblems(t *testing.T) {
	tests := []struct {
		name string
		in   string
		want []string // "path code"
	}{
		{name: "not JSON", in: `{`, want: []string{" invalid_json"}},
		{name: "root is not an object", in: `[]`, want: []string{" not_object"}},
		{name: "unknown field", in: `{"op":"and","conditions":[{"field":"email","operator":"eq","value":"x"}]}`, want: []string{"/conditions/0/field unknown_field"}},
		{name: "operator not allowed for type", in: `{"op":"and","conditions":[{"field":"last_cart_add_at","operator":"contains","value":1}]}`, want: []string{"/conditions/0/operator operator_not_allowed"}},
		{name: "unknown enum value", in: `{"op":"and","conditions":[{"field":"loyalty_tier","operator":"eq","value":"diamond"}]}`, want: []string{"/conditions/0/value unknown_value"}},
		{name: "injection attempt stays a value", in: `{"op":"and","conditions":[{"field":"loyalty_tier","operator":"eq","value":"'; DROP TABLE customers; --"}]}`, want: []string{"/conditions/0/value unknown_value"}},
		{name: "empty city", in: `{"op":"and","conditions":[{"field":"city","operator":"eq","value":"   "}]}`, want: []string{"/conditions/0/value value_type"}},
		{name: "city that is too long", in: `{"op":"and","conditions":[{"field":"city","operator":"eq","value":"` + strings.Repeat("a", 61) + `"}]}`, want: []string{"/conditions/0/value value_type"}},
		{name: "city that isn't text", in: `{"op":"and","conditions":[{"field":"city","operator":"in","value":["Bursa",34]}]}`, want: []string{"/conditions/0/value/1 value_type"}},
		{name: "value missing", in: `{"op":"and","conditions":[{"field":"total_orders","operator":"gt"}]}`, want: []string{"/conditions/0 value_required"}},
		{name: "value given to is_null", in: `{"op":"and","conditions":[{"field":"last_purchase_at","operator":"is_null","value":1}]}`, want: []string{"/conditions/0/value value_not_allowed"}},
		{name: "wrong value type", in: `{"op":"and","conditions":[{"field":"cart_open","operator":"eq","value":"yes"}]}`, want: []string{"/conditions/0/value value_type"}},
		{name: "negative number", in: `{"op":"and","conditions":[{"field":"total_orders","operator":"gt","value":-1}]}`, want: []string{"/conditions/0/value value_type"}},
		{name: "amount out of range", in: `{"op":"and","conditions":[{"field":"signup_at","operator":"within_last","value":{"amount":400,"unit":"day"}}]}`, want: []string{"/conditions/0/value/amount amount_out_of_range"}},
		{name: "unknown unit", in: `{"op":"and","conditions":[{"field":"signup_at","operator":"within_last","value":{"amount":4,"unit":"year"}}]}`, want: []string{"/conditions/0/value/unit unknown_unit"}},
		{name: "range order", in: `{"op":"and","conditions":[{"field":"total_spent","operator":"between","value":{"min":5,"max":1}}]}`, want: []string{"/conditions/0/value range_order"}},
		{name: "too many in values", in: `{"op":"and","conditions":[{"field":"city","operator":"in","value":["Bursa","Ankara","Konya","Adana"]}]}`, want: []string{"/conditions/0/value too_many_values"}},
		{name: "not needs one item", in: `{"op":"not","conditions":[{"field":"cart_open","operator":"eq","value":true},{"field":"cart_open","operator":"eq","value":false}]}`, want: []string{"/conditions not_needs_one_item"}},
		{name: "empty group", in: `{"op":"and","conditions":[]}`, want: []string{"/conditions empty_group"}},
		{name: "bad group op", in: `{"op":"xor","conditions":[{"field":"cart_open","operator":"eq","value":true}]}`, want: []string{"/op invalid_group_op"}},
		{name: "unknown key", in: `{"op":"and","conditions":[{"field":"cart_open","operator":"eq","value":true,"sql":"1=1"}]}`, want: []string{"/conditions/0/sql unknown_key"}},
		{name: "too deep", in: `{"op":"and","conditions":[{"op":"and","conditions":[{"op":"and","conditions":[{"op":"and","conditions":[{"field":"cart_open","operator":"eq","value":true}]}]}]}]}`, want: []string{"/conditions/0/conditions/0/conditions/0 too_deep"}},
		{name: "within on a field that isn't a total", in: `{"op":"and","conditions":[{"field":"city","operator":"eq","value":"Bursa","within":{"amount":1,"unit":"month"}}]}`, want: []string{"/conditions/0/within within_not_allowed"}},
		{name: "within with an unknown unit", in: `{"op":"and","conditions":[{"field":"total_orders","operator":"gte","value":2,"within":{"amount":1,"unit":"year"}}]}`, want: []string{"/conditions/0/within/unit unknown_unit"}},
		{name: "within amount out of range", in: `{"op":"and","conditions":[{"field":"total_spent","operator":"gte","value":2,"within":{"amount":0,"unit":"day"}}]}`, want: []string{"/conditions/0/within/amount amount_out_of_range"}},
		{name: "too many conditions", in: `{"op":"and","conditions":[` + repeat(`{"field":"cart_open","operator":"eq","value":true}`, 6) + `]}`, want: []string{" too_many_conditions"}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			_, problems := rule.Check([]byte(tt.in), cat)
			got := make([]string, len(problems))
			for i, p := range problems {
				got[i] = p.Path + " " + p.Code
			}
			if diff := cmp.Diff(tt.want, got); diff != "" {
				t.Errorf("problems (-want +got):\n%s\n%v", diff, problems)
			}
		})
	}
}

func TestProblemMessageSuggests(t *testing.T) {
	_, problems := rule.Check([]byte(`{"op":"and","conditions":[{"field":"loyalty_tier","operator":"eq","value":"golld"}]}`), cat)
	want := "/conditions/0/value: golld is not a value of loyalty_tier (did you mean gold?); allowed: bronze, silver, gold, platinum"
	if got := problems.Error(); got != want {
		t.Errorf("message = %q, want %q", got, want)
	}
}

func TestHashSeesWindow(t *testing.T) {
	ever, _ := rule.Check([]byte(`{"op":"and","conditions":[{"field":"total_spent","operator":"gte","value":250}]}`), cat)
	month, _ := rule.Check([]byte(`{"op":"and","conditions":[{"field":"total_spent","operator":"gte","value":250,"within":{"amount":1,"unit":"month"}}]}`), cat)
	if ever.Hash() == month.Hash() {
		t.Error("a total with and without a window have the same hash")
	}
}

func TestHashIgnoresSpelling(t *testing.T) {
	a, _ := rule.Check([]byte(`{"op":"and","conditions":[{"field":"loyalty_tier","operator":"eq","value":"gold"}]}`), cat)
	b, _ := rule.Check([]byte(`{"conditions":[{"value":"GOLD","operator":"eq","field":"loyalty_tier"}],"op":"and"}`), cat)
	if a.Hash() != b.Hash() {
		t.Error("equal rules have different hashes")
	}
}

func repeat(s string, n int) string {
	return strings.TrimSuffix(strings.Repeat(s+",", n), ",")
}
