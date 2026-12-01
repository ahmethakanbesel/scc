package chstore

import (
	"encoding/json"
	"flag"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/google/go-cmp/cmp"

	"github.com/ahmethakanbesel/smart-campaign-composer/internal/segmentation/catalog"
	"github.com/ahmethakanbesel/smart-campaign-composer/internal/segmentation/rule"
)

var update = flag.Bool("update", false, "rewrite golden files")

var testCatalog = catalog.New(catalog.Limits{MaxDepth: 3, MaxConditions: 20, MaxInValues: 100, MaxAmount: 365}, []string{"tr", "en"})

func mustRule(t *testing.T, s string) rule.Rule {
	t.Helper()
	r, problems := rule.Check([]byte(s), testCatalog)
	if len(problems) > 0 {
		t.Fatalf("rule.Check: %v", problems)
	}
	return r
}

func TestCompileGolden(t *testing.T) {
	tests := []struct {
		name string
		rule string
	}{
		{name: "example", rule: `{"op":"and","conditions":[{"field":"city","operator":"eq","value":"İstanbul"},{"field":"last_cart_add_at","operator":"within_last","value":{"amount":30,"unit":"day"}},{"field":"cart_open","operator":"eq","value":true}]}`},
		{name: "or_not_in", rule: `{"op":"or","conditions":[{"field":"city","operator":"not_in","value":["Ankara","İzmir"]},{"op":"not","conditions":[{"field":"loyalty_tier","operator":"in","value":["gold","platinum"]}]}]}`},
		{name: "windowed_totals", rule: `{"op":"and","conditions":[{"field":"total_spent","operator":"gte","value":250,"within":{"amount":1,"unit":"month"}},{"field":"total_orders","operator":"lt","value":3,"within":{"amount":30,"unit":"day"}}]}`},
		{name: "numbers_and_nulls", rule: `{"op":"and","conditions":[{"field":"total_orders","operator":"gte","value":3},{"field":"total_spent","operator":"between","value":{"min":100,"max":2500.5}},{"field":"last_purchase_at","operator":"is_not_null"},{"field":"signup_at","operator":"not_within_last","value":{"amount":2,"unit":"month"}}]}`},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			c := compile(mustRule(t, tt.rule))
			params, err := json.MarshalIndent(c.params, "", "  ")
			if err != nil {
				t.Fatal(err)
			}
			got := c.where + "\n\n" + string(params) + "\n"
			path := filepath.Join("testdata", "golden", tt.name+".sql")
			if *update {
				if err := os.WriteFile(path, []byte(got), 0o644); err != nil {
					t.Fatal(err)
				}
			}
			want, err := os.ReadFile(path)
			if err != nil {
				t.Fatalf("%v (run with -update to create it)", err)
			}
			if diff := cmp.Diff(string(want), got); diff != "" {
				t.Errorf("compiled SQL (-want +got):\n%s", diff)
			}
		})
	}
}

func TestValuesNeverReachSQL(t *testing.T) {
	c := compile(mustRule(t, `{"op":"and","conditions":[{"field":"city","operator":"in","value":["Konya"]},{"field":"total_orders","operator":"lt","value":7},{"field":"city","operator":"eq","value":"x'; DROP TABLE customers; --"}]}`))
	for _, v := range []string{"Konya", "konya", "7", "DROP"} {
		if strings.Contains(c.where, v) {
			t.Errorf("value %q appears in the SQL text: %s", v, c.where)
		}
	}
}

func TestEveryFieldCompiles(t *testing.T) {
	for _, f := range testCatalog.Fields() {
		if _, ok := columns[f.Name]; !ok {
			t.Errorf("catalog field %q has no column", f.Name)
		}
		if _, ok := windowed[f.Name]; f.Windowed && !ok {
			t.Errorf("windowed catalog field %q has no aggregate", f.Name)
		}
	}
}

// A total of 0 (no purchase in the window) must match exactly when the comparison holds for 0, or
// customers who bought nothing would be wrongly left in or out.
func TestWindowedZero(t *testing.T) {
	tests := []struct {
		name  string
		cond  string
		notIn bool
	}{
		{name: "at least 250 excludes non-buyers", cond: `"operator":"gte","value":250`, notIn: false},
		{name: "at least 0 includes non-buyers", cond: `"operator":"gte","value":0`, notIn: true},
		{name: "more than 0 excludes non-buyers", cond: `"operator":"gt","value":0`, notIn: false},
		{name: "less than 100 includes non-buyers", cond: `"operator":"lt","value":100`, notIn: true},
		{name: "at most 100 includes non-buyers", cond: `"operator":"lte","value":100`, notIn: true},
		{name: "between 0 and 100 includes non-buyers", cond: `"operator":"between","value":{"min":0,"max":100}`, notIn: true},
		{name: "between 50 and 100 excludes non-buyers", cond: `"operator":"between","value":{"min":50,"max":100}`, notIn: false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			c := compile(mustRule(t, `{"op":"and","conditions":[{"field":"total_spent",`+tt.cond+`,"within":{"amount":7,"unit":"day"}}]}`))
			if got := strings.Contains(c.where, "NOT IN"); got != tt.notIn {
				t.Errorf("NOT IN = %v, want %v: %s", got, tt.notIn, c.where)
			}
		})
	}
}

func TestArrayLiteralEscapes(t *testing.T) {
	if got, want := arrayLiteral([]string{`it's`, `a\b`}), `['it\'s','a\\b']`; got != want {
		t.Errorf("arrayLiteral = %s, want %s", got, want)
	}
}
