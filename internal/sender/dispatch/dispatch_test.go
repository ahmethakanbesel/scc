package dispatch_test

import (
	"maps"
	"slices"
	"strings"
	"testing"
	"time"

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

func TestChoose(t *testing.T) {
	tests := []struct {
		name     string
		mode     string
		channels []string
		reasons  []string
		want     []string
	}{
		{name: "fallback, first channel reaches", mode: dispatch.ModeFirstAvailable, channels: []string{"sms", "email"},
			reasons: []string{"", ""}, want: []string{"", dispatch.SkipFallbackNotNeeded}},
		{name: "fallback, no phone", mode: dispatch.ModeFirstAvailable, channels: []string{"sms", "email"},
			reasons: []string{"missing_contact", ""}, want: []string{"missing_contact", ""}},
		{name: "fallback, no SMS consent", mode: dispatch.ModeFirstAvailable, channels: []string{"sms", "email"},
			reasons: []string{"no_consent", ""}, want: []string{"no_consent", ""}},
		{name: "fallback, invalid number", mode: dispatch.ModeFirstAvailable, channels: []string{"sms", "email"},
			reasons: []string{"invalid_contact", ""}, want: []string{"invalid_contact", ""}},
		{name: "fallback, nothing reaches", mode: dispatch.ModeFirstAvailable, channels: []string{"sms", "email"},
			reasons: []string{"missing_contact", "no_consent"}, want: []string{"missing_contact", "no_consent"}},
		{name: "fallback, only the first reaches", mode: dispatch.ModeFirstAvailable, channels: []string{"email", "sms"},
			reasons: []string{"", "missing_contact"}, want: []string{"", dispatch.SkipFallbackNotNeeded}},
		{name: "all sends on every channel that reaches", mode: dispatch.ModeAll, channels: []string{"sms", "email"},
			reasons: []string{"", ""}, want: []string{"", ""}},
		{name: "fallback with one channel is all", mode: dispatch.ModeFirstAvailable, channels: []string{"sms"},
			reasons: []string{""}, want: []string{""}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			d := dispatch.FromState(dispatch.State{Channels: tt.channels, ChannelMode: tt.mode})
			if got := d.Choose(tt.reasons); !slices.Equal(got, tt.want) {
				t.Errorf("Choose(%q) = %q, want %q", tt.reasons, got, tt.want)
			}
		})
	}
}

func TestFanoutPages(t *testing.T) {
	tests := []struct {
		name         string
		mode         string
		done         []string
		wantPending  []string
		wantChannels []string // read by the job named "sms"
	}{
		{name: "all: a job per channel", mode: dispatch.ModeAll, wantPending: []string{"sms", "email"}, wantChannels: []string{"sms"}},
		{name: "all: finished channels drop out", mode: dispatch.ModeAll, done: []string{"sms"}, wantPending: []string{"email"}, wantChannels: []string{"sms"}},
		{name: "fallback: one job reads every channel", mode: dispatch.ModeFirstAvailable, wantPending: []string{"sms"}, wantChannels: []string{"sms", "email"}},
		{name: "fallback: nothing left once read", mode: dispatch.ModeFirstAvailable, done: []string{"sms", "email"}, wantPending: nil, wantChannels: []string{"sms", "email"}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			d := dispatch.FromState(dispatch.State{Channels: []string{"sms", "email"}, ChannelMode: tt.mode, FanoutDone: tt.done})
			if got := d.PendingPages(); !slices.Equal(got, tt.wantPending) {
				t.Errorf("PendingPages() = %q, want %q", got, tt.wantPending)
			}
			if got := d.PageChannels("sms"); !slices.Equal(got, tt.wantChannels) {
				t.Errorf("PageChannels(sms) = %q, want %q", got, tt.wantChannels)
			}
		})
	}
}

func TestFrozenExpectedAudience(t *testing.T) {
	counts := map[string]int64{"sms": 125, "email": 420, "both": 120}
	tests := []struct {
		name     string
		mode     string
		channels []string
		want     map[string]int64
	}{
		{name: "all counts every reachable member", mode: dispatch.ModeAll, channels: []string{"sms", "email"}, want: map[string]int64{"sms": 125, "email": 420}},
		{name: "fallback leaves out those SMS reaches", mode: dispatch.ModeFirstAvailable, channels: []string{"sms", "email"}, want: map[string]int64{"sms": 125, "email": 300}},
		{name: "fallback the other way round", mode: dispatch.ModeFirstAvailable, channels: []string{"email", "sms"}, want: map[string]int64{"email": 420, "sms": 5}},
		{name: "one channel", mode: dispatch.ModeAll, channels: []string{"email"}, want: map[string]int64{"email": 420}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			d := dispatch.FromState(dispatch.State{Status: dispatch.Freezing, Channels: tt.channels, ChannelMode: tt.mode})
			if err := d.Frozen(counts, time.Now()); err != nil {
				t.Fatal(err)
			}
			if !maps.Equal(d.Members, tt.want) {
				t.Errorf("Members = %v, want %v", d.Members, tt.want)
			}
		})
	}
}
