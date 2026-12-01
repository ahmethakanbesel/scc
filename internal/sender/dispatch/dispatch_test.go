package dispatch_test

import (
	"strings"
	"testing"

	"github.com/google/uuid"

	"github.com/ahmethakanbesel/smart-campaign-composer/internal/sender/dispatch"
)

func TestVariantSplitFollowsWeights(t *testing.T) {
	d := dispatch.FromState(dispatch.State{ID: uuid.MustParse("0193a0c0-0000-7000-8000-000000000001"),
		Variants: []dispatch.Variant{{Key: "A", Weight: 70}, {Key: "B", Weight: 30}}})
	counts := map[string]int{}
	for id := uint64(1); id <= 10000; id++ {
		counts[d.VariantFor(id)]++
	}
	if counts["A"] < 6700 || counts["A"] > 7300 {
		t.Errorf("A got %d of 10000, want about 7000", counts["A"])
	}
	again := dispatch.FromState(dispatch.State{ID: d.ID, Variants: d.Variants})
	if d.VariantFor(42) != again.VariantFor(42) {
		t.Error("variant choice is not stable")
	}
}

func TestMoney(t *testing.T) {
	tests := []struct {
		lang   string
		amount float64
		want   string
	}{
		{"tr", 1299.9, "1.299,90 TL"},
		{"en", 1299.9, "TRY 1,299.90"},
		{"tr", 99, "99,00 TL"},
		{"en", 1234567.5, "TRY 1,234,567.50"},
	}
	for _, tt := range tests {
		if got := dispatch.Money(tt.lang, tt.amount); got != tt.want {
			t.Errorf("Money(%s, %v) = %q, want %q", tt.lang, tt.amount, got, tt.want)
		}
	}
}

func TestRender(t *testing.T) {
	d := dispatch.FromState(dispatch.State{
		CampaignVars: map[string]string{"discount.tr": "%30", "discount.en": "30%"},
		Pieces: map[string]map[string]string{
			dispatch.PieceKey("sms", "tr", "A"):   {"text": `{{ first_name | default: "Merhaba" }}, {{ discount }} indirim: {{ link }}`},
			dispatch.PieceKey("email", "en", "A"): {"subject": "Hi {{ first_name }}", "preview": "p", "headline": "<b>{{ first_name }}</b>", "body": "One.\n\nTwo.", "button": "Go"},
		},
	})
	sms, err := d.Render("sms", "tr", "A", map[string]string{"first_name": ""}, "https://s.demo/abcdef", "")
	if err != nil {
		t.Fatal(err)
	}
	if sms.Text != "Merhaba, %30 indirim: https://s.demo/abcdef\nÇıkış: RET yaz, 3434'e gönder" || len([]rune(sms.Text)) > 160 {
		t.Errorf("sms = %q", sms.Text)
	}
	email, err := d.Render("email", "en", "A", map[string]string{"first_name": "Emma"}, "L", "U")
	if err != nil {
		t.Fatal(err)
	}
	if email.Subject != "Hi Emma" || !strings.Contains(email.HTML, "&lt;b&gt;Emma&lt;/b&gt;") || strings.Count(email.HTML, "<p ") != 3 {
		t.Errorf("email = %+v", email)
	}
}

func TestHTMLBodyEscapesCustomerValues(t *testing.T) {
	d := dispatch.FromState(dispatch.State{Pieces: map[string]map[string]string{
		dispatch.PieceKey("email", "en", "A"): {"subject": "s", "preview": "p", "headline": "h", "button": "b",
			"body": "<p>Hi <strong>{{ first_name }}</strong></p>"},
	}})
	r, err := d.Render("email", "en", "A", map[string]string{"first_name": `<img src=x onerror=alert(1)>`}, "L", "U")
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(r.HTML, "<img") || !strings.Contains(r.HTML, "<strong>&lt;img") {
		t.Errorf("customer value became markup: %s", r.HTML)
	}
}
