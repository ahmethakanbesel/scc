package personalize_test

import (
	"errors"
	"testing"

	"github.com/google/go-cmp/cmp"

	"github.com/ahmethakanbesel/smart-campaign-composer/internal/domain/personalize"
)

var maxLens = map[string]int{"first_name": 20, "city": 20, "link": 21}

func TestParseAndMeasure(t *testing.T) {
	tests := []struct {
		name     string
		in       string
		vars     []string
		maxLen   int
		suffixes []string
	}{
		{name: "plain text", in: "Merhaba!", maxLen: 8},
		{name: "variable at max length", in: "Hi {{ first_name }}", vars: []string{"first_name"}, maxLen: 3 + 20},
		{name: "default longer than max counts", in: `{{first_name | default: "Değerli müşterimiz, merhaba"}}`, vars: []string{"first_name"}, maxLen: 27},
		{name: "Turkish letters count as one character", in: "Şık ürün {{ link }}", vars: []string{"link"}, maxLen: 9 + 21},
		{name: "apostrophe suffix", in: "{{ city }}'da indirim", vars: []string{"city"}, maxLen: 20 + 11, suffixes: []string{"city"}},
		{name: "letter suffix", in: "{{ first_name }}e özel", vars: []string{"first_name"}, maxLen: 20 + 6, suffixes: []string{"first_name"}},
		{name: "comma after placeholder is fine", in: "{{ first_name }}, sana özel", vars: []string{"first_name"}, maxLen: 20 + 11},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			tpl, err := personalize.Parse(tt.in)
			if err != nil {
				t.Fatal(err)
			}
			got := []any{tpl.Variables(), tpl.MaxLen(maxLens), tpl.SuffixAfterPlaceholder()}
			want := []any{tt.vars, tt.maxLen, tt.suffixes}
			if diff := cmp.Diff(want, got); diff != "" {
				t.Errorf("variables, max length, suffixes (-want +got):\n%s", diff)
			}
		})
	}
}

func TestParseErrors(t *testing.T) {
	tests := []struct {
		name string
		in   string
		code string
	}{
		{name: "unclosed", in: "Hi {{ first_name", code: "unclosed_tag"},
		{name: "loop", in: "{% for x in y %}{{ x }}", code: "invalid_tag"},
		{name: "unknown filter", in: "{{ first_name | upcase }}", code: "invalid_tag"},
		{name: "expression", in: "{{ 1 + 1 }}", code: "invalid_tag"},
		{name: "stray close", in: "Hi }}", code: "invalid_tag"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			_, err := personalize.Parse(tt.in)
			var pe *personalize.ParseError
			if !errors.As(err, &pe) || pe.Code != tt.code {
				t.Errorf("Parse() error = %v, want code %q", err, tt.code)
			}
		})
	}
}

func TestRender(t *testing.T) {
	tpl, err := personalize.Parse(`{{ first_name | default: "Merhaba" }}, sepetin seni bekliyor: {{ link }}`)
	if err != nil {
		t.Fatal(err)
	}
	tests := []struct {
		name string
		vars map[string]string
		want string
	}{
		{name: "values", vars: map[string]string{"first_name": "Ayşe", "link": "https://s.demo/x"}, want: "Ayşe, sepetin seni bekliyor: https://s.demo/x"},
		{name: "empty uses default", vars: map[string]string{"first_name": " ", "link": "L"}, want: "Merhaba, sepetin seni bekliyor: L"},
		{name: "long value cut at a word", vars: map[string]string{"first_name": "Ayşe Gül Nur Fatma Zehra", "link": "L"}, want: "Ayşe Gül Nur Fatma, sepetin seni bekliyor: L"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := tpl.Render(tt.vars, maxLens); got != tt.want {
				t.Errorf("Render() = %q, want %q", got, tt.want)
			}
		})
	}
}
