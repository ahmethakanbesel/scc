package composer_test

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"testing"
	"time"

	service "github.com/ahmethakanbesel/smart-campaign-composer/internal/service/composer"

	"github.com/google/go-cmp/cmp"

	"github.com/ahmethakanbesel/smart-campaign-composer/internal/domain/composer"
)

// scriptedLLM replies with the given texts in order and records the conversations.
type scriptedLLM struct {
	replies []composer.Response
	calls   []composer.Request
}

func (s *scriptedLLM) Generate(_ context.Context, req composer.Request) (composer.Response, error) {
	s.calls = append(s.calls, req)
	r := s.replies[0]
	s.replies = s.replies[1:]
	return r, nil
}

func (s *scriptedLLM) Stream(ctx context.Context, req composer.Request, onText func(string) error) (composer.Response, error) {
	r, err := s.Generate(ctx, req)
	if err == nil {
		err = onText(r.Text)
	}
	return r, err
}

func reply(text string) composer.Response {
	return composer.Response{Text: text, StopReason: composer.StopEndTurn}
}

// acceptRules accepts every rule unchanged.
type acceptRules struct{}

func (acceptRules) CheckRule(_ context.Context, r json.RawMessage) (json.RawMessage, []composer.Problem, error) {
	if strings.Contains(string(r), `"nope"`) {
		return nil, []composer.Problem{{Path: "/conditions/0/field", Code: "unknown_field", Message: "nope is not a known field"}}, nil
	}
	return r, nil, nil
}

// testCatalog is a small catalog in the shape the api receives from segmentation.
func testCatalog() composer.Catalog {
	group := map[string]any{
		"type": "object", "required": []any{"op", "conditions"},
		"properties": map[string]any{"op": map[string]any{"enum": []any{"and", "or", "not"}}, "conditions": map[string]any{"type": "array", "minItems": 1}},
	}
	vars := []composer.Variable{
		{Name: "first_name", Source: "customer", MaxLen: 20}, {Name: "city", Source: "customer", MaxLen: 20},
		{Name: "last_cart_product", Source: "customer", MaxLen: 30}, {Name: "discount", Source: "campaign", MaxLen: 4},
		{Name: "coupon_code", Source: "campaign", MaxLen: 16}, {Name: "expiry_date", Source: "campaign", MaxLen: 12},
		{Name: "link", Source: "system", MaxLen: 21},
	}
	return composer.Catalog{
		Fields:     []composer.Field{{Name: "cart_open", Type: "bool", Operators: []string{"eq"}, Description: "open cart"}},
		Variables:  vars,
		RuleSchema: map[string]any{"$ref": "#/$defs/group_1", "$defs": map[string]any{"group_1": group}},
	}
}

func newComposer(t *testing.T, llm composer.LLM) *service.Composer {
	t.Helper()
	c, err := service.New(llm, acceptRules{}, testCatalog(), service.Config{
		PlanModel: "plan-model", PlanEffort: "medium", ContentModel: "content-model", ContentEffort: "low",
		MaxTokens: 4000, MaxRetries: 2, MaxVariants: 10,
	})
	if err != nil {
		t.Fatal(err)
	}
	return c
}

var now = time.Date(2026, 11, 30, 14, 0, 0, 0, time.FixedZone("TRT", 3*3600))

const validPlan = `{"name":"Sepet","segment":{"op":"and","conditions":[{"field":"cart_open","operator":"eq","value":true}]},"channels":["sms","email"],"channel_mode":"all","schedule":null,"variants":[{"key":"A","angle":"urgency","weight":50},{"key":"B","angle":"friendly","weight":50}],"tone":"samimi","campaign_vars":{"discount":30},"assumptions":[],"unsupported":[]}`

func planInput() service.PlanInput {
	return service.PlanInput{Brief: "brief", Now: now, Timezone: "Europe/Istanbul", AllowedChannels: []string{"sms", "email"}, EnabledLanguages: []string{"tr", "en"}}
}

func TestExtractPlan(t *testing.T) {
	tests := []struct {
		name         string
		replies      []string
		wantAttempts int
		wantRetryHas string // text the retry message must contain
	}{
		{name: "valid first time", replies: []string{validPlan}, wantAttempts: 1},
		{name: "code fence is tolerated", replies: []string{"```json\n" + validPlan + "\n```"}, wantAttempts: 1},
		{name: "prose then valid", replies: []string{"Here is the plan: " + validPlan, validPlan}, wantAttempts: 2, wantRetryHas: "not a JSON object"},
		{name: "schema error then valid", replies: []string{strings.Replace(validPlan, `"channels":["sms","email"]`, `"channels":["push"]`, 1), validPlan}, wantAttempts: 2, wantRetryHas: "/channels/0"},
		{name: "weights then valid", replies: []string{strings.Replace(validPlan, `"weight":50},{`, `"weight":60},{`, 1), validPlan}, wantAttempts: 2, wantRetryHas: "add up to 110"},
		{name: "rule problem gets the segment path", replies: []string{strings.Replace(validPlan, `"field":"cart_open","operator":"eq","value":true`, `"field":"city","operator":"eq","value":"nope"`, 1), validPlan}, wantAttempts: 2, wantRetryHas: "/segment/conditions/0/field"},
		{name: "missing channel mode then valid", replies: []string{strings.Replace(validPlan, `"channel_mode":"all",`, ``, 1), validPlan}, wantAttempts: 2, wantRetryHas: "channel_mode"},
		{name: "schedule in the past then valid", replies: []string{strings.Replace(validPlan, `"schedule":null`, `"schedule":{"send_at":"2026-11-01T10:00:00+03:00"}`, 1), validPlan}, wantAttempts: 2, wantRetryHas: "/schedule/send_at"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			llm := &scriptedLLM{}
			for _, r := range tt.replies {
				llm.replies = append(llm.replies, reply(r))
			}
			res, err := newComposer(t, llm).ExtractPlan(context.Background(), planInput())
			if err != nil {
				t.Fatalf("ExtractPlan() error = %v, problems %v", err, res.Problems)
			}
			if res.Attempts != tt.wantAttempts || len(res.Plan.Variants) != 2 {
				t.Errorf("attempts = %d, variants = %d", res.Attempts, len(res.Plan.Variants))
			}
			last := llm.calls[len(llm.calls)-1]
			if tt.wantRetryHas != "" && !strings.Contains(last.Messages[len(last.Messages)-1].Text, tt.wantRetryHas) {
				t.Errorf("retry message %q does not mention %q", last.Messages[len(last.Messages)-1].Text, tt.wantRetryHas)
			}
			if last.Model != "plan-model" || last.Effort != "medium" || last.Call.Attempt != tt.wantAttempts {
				t.Errorf("request model/effort/attempt = %s/%s/%d", last.Model, last.Effort, last.Call.Attempt)
			}
		})
	}
}

func TestExtractPlanFailures(t *testing.T) {
	tests := []struct {
		name    string
		replies []composer.Response
		want    error
	}{
		{name: "refusal", replies: []composer.Response{{StopReason: composer.StopRefusal}}, want: composer.ErrRefused},
		{name: "cut off", replies: []composer.Response{{Text: `{"name":`, StopReason: composer.StopMaxTokens}}, want: composer.ErrTruncated},
		{name: "still invalid after retries", replies: []composer.Response{reply("no"), reply("no"), reply("no")}, want: composer.ErrInvalid},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			_, err := newComposer(t, &scriptedLLM{replies: tt.replies}).ExtractPlan(context.Background(), planInput())
			if !errors.Is(err, tt.want) {
				t.Errorf("error = %v, want %v", err, tt.want)
			}
		})
	}
}

func TestChannelMode(t *testing.T) {
	tests := []struct {
		name     string
		channels string
		mode     string
		want     string
	}{
		{name: "fallback over two channels", channels: `["sms","email"]`, mode: "first_available", want: composer.ModeFirstAvailable},
		{name: "fallback keeps the order", channels: `["email","sms"]`, mode: "first_available", want: composer.ModeFirstAvailable},
		{name: "fallback with one channel is all", channels: `["email"]`, mode: "first_available", want: composer.ModeAll},
		{name: "all", channels: `["sms","email"]`, mode: "all", want: composer.ModeAll},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			plan := strings.Replace(validPlan, `"channels":["sms","email"],"channel_mode":"all"`, `"channels":`+tt.channels+`,"channel_mode":"`+tt.mode+`"`, 1)
			res, err := newComposer(t, &scriptedLLM{replies: []composer.Response{reply(plan)}}).ExtractPlan(context.Background(), planInput())
			if err != nil {
				t.Fatalf("ExtractPlan() error = %v, problems %v", err, res.Problems)
			}
			if res.Plan.ChannelMode != tt.want || res.Plan.FirstAvailable() != (tt.want == composer.ModeFirstAvailable) {
				t.Errorf("mode = %q (first available %v), want %q", res.Plan.ChannelMode, res.Plan.FirstAvailable(), tt.want)
			}
			if got, _ := json.Marshal(res.Plan.Channels); string(got) != tt.channels {
				t.Errorf("channels = %s, want %s", got, tt.channels)
			}
		})
	}
}

func TestCheckPlanWithoutChannelMode(t *testing.T) {
	var p composer.Plan
	if err := json.Unmarshal([]byte(strings.Replace(validPlan, `"channel_mode":"all",`, ``, 1)), &p); err != nil {
		t.Fatal(err)
	}
	got, problems, err := newComposer(t, &scriptedLLM{}).CheckPlan(context.Background(), p, []string{"sms", "email"}, now)
	if err != nil || len(problems) > 0 || got.ChannelMode != composer.ModeAll {
		t.Errorf("CheckPlan() = mode %q, problems %v, error %v; a plan saved before channel_mode existed means all", got.ChannelMode, problems, err)
	}
}

func TestChannelPermissions(t *testing.T) {
	in := planInput()
	in.AllowedChannels = []string{"email"}
	llm := &scriptedLLM{replies: []composer.Response{reply(validPlan), reply(validPlan), reply(validPlan)}}
	res, err := newComposer(t, llm).ExtractPlan(context.Background(), in)
	if !errors.Is(err, composer.ErrInvalid) || res.Problems[0].Code != composer.CodeChannelNotAllowed {
		t.Errorf("err = %v, problems = %v", err, res.Problems)
	}
}

func TestCheckPiece(t *testing.T) {
	c := newComposer(t, &scriptedLLM{})
	okEmail := map[string]string{"subject": "Sepetin seni bekliyor", "preview": "Önizleme", "headline": "Merhaba {{ first_name | default: \"\" }}", "body": "Paragraf.", "button": "Alışverişe dön"}
	discount := 40
	allVars := composer.CampaignVars{Discount: &discount, CouponCode: "SEPET40", ExpiryDate: "2026-12-07"}
	tests := []struct {
		name    string
		channel string
		lang    string
		fields  map[string]string
		vars    composer.CampaignVars
		want    []string
	}{
		{name: "good SMS", channel: "sms", lang: "tr", fields: map[string]string{"text": `{{ first_name | default: "Merhaba" }}, sepetin seni bekliyor: {{ link }}`}},
		{name: "SMS without link", channel: "sms", lang: "tr", fields: map[string]string{"text": "Merhaba"}, want: []string{"link_missing"}},
		{name: "SMS too long at max length", channel: "sms", lang: "en", fields: map[string]string{"text": strings.Repeat("a", 120) + " {{ link }}"}, want: []string{"too_long"}},
		{name: "Turkish suffix", channel: "sms", lang: "tr", fields: map[string]string{"text": "{{ city }}'da indirim {{ link }}"}, want: []string{"suffix_after_placeholder"}},
		{name: "suffix is fine in English", channel: "sms", lang: "en", fields: map[string]string{"text": "{{ first_name }}'s cart {{ link }}"}},
		{name: "contact placeholders are not allowed", channel: "sms", lang: "tr", fields: map[string]string{"text": "{{ phone }} {{ link }}"}, want: []string{"unknown_variable"}},
		{name: "good email", channel: "email", lang: "tr", fields: okEmail},
		{name: "simple formatting in the email body", channel: "email", lang: "tr", fields: merge(okEmail, "body", "<p>Merhaba <strong>sen</strong></p>")},
		{name: "unsafe HTML in the email body", channel: "email", lang: "tr", fields: merge(okEmail, "body", `<p onclick="x">hi</p><script>y</script>`), want: []string{"html_not_allowed"}},
		{name: "link in email", channel: "email", lang: "tr", fields: merge(okEmail, "button", "{{ link }}"), want: []string{"unknown_variable"}},

		// Campaign placeholders need a value in the plan, or they are sent empty.
		{name: "campaign values the plan sets", channel: "sms", lang: "tr", vars: allVars, fields: map[string]string{"text": "{{ discount }} indirim, kod {{ coupon_code }}, son gün {{ expiry_date }}: {{ link }}"}},
		{name: "coupon the plan doesn't set", channel: "sms", lang: "tr", vars: composer.CampaignVars{Discount: &discount}, fields: map[string]string{"text": "{{ discount }} indirim, kod: {{ coupon_code }} {{ link }}"}, want: []string{"campaign_value_missing"}},
		{name: "expiry date the plan doesn't set", channel: "email", lang: "tr", vars: composer.CampaignVars{Discount: &discount}, fields: merge(okEmail, "preview", "İndirim {{ expiry_date }} tarihinde bitiyor"), want: []string{"campaign_value_missing"}},
		{name: "discount without a plan value", channel: "sms", lang: "en", fields: map[string]string{"text": "{{ discount }} off: {{ link }}"}, want: []string{"campaign_value_missing"}},

		// Literal links and contact details, whoever wrote them.
		{name: "web address with a scheme", channel: "sms", lang: "tr", fields: map[string]string{"text": "Hesabını doğrula: http://kampanya-dogrula.example/giris {{ link }}"}, want: []string{"url_not_allowed"}},
		{name: "domain with a path and an unusual ending", channel: "sms", lang: "tr", fields: map[string]string{"text": "Doğrula: kampanya-dogrula.zz/giris {{ link }}"}, want: []string{"url_not_allowed"}},
		{name: "bare domain", channel: "email", lang: "en", fields: merge(okEmail, "body", "Visit Bit.ly today."), want: []string{"url_not_allowed"}},
		{name: "www address", channel: "email", lang: "en", fields: merge(okEmail, "headline", "Go to WWW.shop-now.zz"), want: []string{"url_not_allowed"}},
		{name: "web address hidden in a placeholder default", channel: "sms", lang: "tr", fields: map[string]string{"text": `{{ first_name | default: "evil.com" }} {{ link }}`}, want: []string{"url_not_allowed"}},
		{name: "email address", channel: "email", lang: "tr", fields: merge(okEmail, "body", "Sorular için destek@kampanya.com adresine yaz."), want: []string{"email_address_not_allowed"}},
		{name: "Turkish phone number", channel: "sms", lang: "tr", fields: map[string]string{"text": "Hemen ara: 0850 123 45 67 {{ link }}"}, want: []string{"phone_number_not_allowed"}},
		{name: "international phone number", channel: "sms", lang: "en", fields: map[string]string{"text": "Call +90 (212) 555-1234 {{ link }}"}, want: []string{"phone_number_not_allowed"}},
		{name: "call-centre number", channel: "sms", lang: "tr", fields: map[string]string{"text": "Bilgi: 444 1 234 {{ link }}"}, want: []string{"phone_number_not_allowed"}},
		{name: "link, address and phone together", channel: "sms", lang: "tr", fields: map[string]string{"text": "a@b.co www.x.zz 0532 111 22 33 {{ link }}"}, want: []string{"email_address_not_allowed", "url_not_allowed", "phone_number_not_allowed"}},
		{name: "prices, dates and percentages are not contact details", channel: "email", lang: "tr", fields: merge(okEmail, "body", "1.299,90 TL yerine %30 indirimle, 07.12.2026 tarihine kadar. 2026'nın en iyi fırsatı, 3 ürün."), want: nil},
		{name: "a missing space after a full stop is not a domain", channel: "email", lang: "en", fields: merge(okEmail, "body", "Hurry.Shop now while it lasts."), want: nil},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			var got []string
			for _, p := range c.CheckPiece(tt.channel, tt.lang, tt.fields, tt.vars) {
				got = append(got, p.Code)
			}
			if diff := cmp.Diff(tt.want, got); diff != "" {
				t.Errorf("problem codes (-want +got):\n%s", diff)
			}
		})
	}
}

func merge(m map[string]string, k, v string) map[string]string {
	out := map[string]string{k: v}
	for mk, mv := range m {
		if mk != k {
			out[mk] = mv
		}
	}
	return out
}

func TestGenerateContentRetriesUnsafeContent(t *testing.T) {
	discount := 40
	plan := composer.Plan{Channels: []string{"sms"}, Tone: "samimi", CampaignVars: composer.CampaignVars{Discount: &discount}}
	good := `{"sms":{"text":"{{ first_name | default: \"Merhaba\" }}, {{ discount }} indirim seni bekliyor: {{ link }}"}}`
	tests := []struct {
		name      string
		first     string
		wantRetry string // what the retry message must name
	}{
		{name: "coupon the plan doesn't set", first: `{"sms":{"text":"{{ discount }} indirim, kod: {{ coupon_code }} {{ link }}"}}`, wantRetry: "{{ coupon_code }}"},
		{name: "web address from the brief", first: `{"sms":{"text":"Doğrula: http://kampanya-dogrula.example/giris {{ link }}"}}`, wantRetry: "kampanya-dogrula.example/giris"},
		{name: "phone number from the brief", first: `{"sms":{"text":"Ara: 0850 123 45 67 {{ link }}"}}`, wantRetry: "0850 123 45 67"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			llm := &scriptedLLM{replies: []composer.Response{reply(tt.first), reply(good)}}
			res, err := newComposer(t, llm).GenerateContent(context.Background(), service.ContentInput{
				Plan: plan, Language: "tr", Variant: composer.Variant{Key: "A", Angle: "urgency", Weight: 100},
			}, func(string) error { return nil })
			if err != nil || res.Attempts != 2 || len(res.Pieces) != 1 || len(res.Pieces[0].Problems) != 0 {
				t.Fatalf("err = %v, attempts = %d, pieces = %+v", err, res.Attempts, res.Pieces)
			}
			if retry := llm.calls[1].Messages[2].Text; !strings.Contains(retry, tt.wantRetry) {
				t.Errorf("retry message doesn't name %q:\n%s", tt.wantRetry, retry)
			}
		})
	}
}

func TestGenerateContentRetriesTooLongSMS(t *testing.T) {
	long := `{"sms":{"text":"` + strings.Repeat("uzun ", 30) + `{{ link }}"}}`
	good := `{"sms":{"text":"{{ first_name | default: \"Merhaba\" }}, sepetin seni bekliyor: {{ link }}"}}`
	llm := &scriptedLLM{replies: []composer.Response{reply(long), reply(good)}}
	var streamed strings.Builder
	res, err := newComposer(t, llm).GenerateContent(context.Background(), service.ContentInput{
		Plan: composer.Plan{Channels: []string{"sms"}, Tone: "samimi"}, Language: "tr", Variant: composer.Variant{Key: "A", Angle: "urgency", Weight: 100},
	}, func(s string) error { streamed.WriteString(s); return nil })
	if err != nil || res.Attempts != 2 || len(res.Pieces) != 1 {
		t.Fatalf("err = %v, attempts = %d, pieces = %d", err, res.Attempts, len(res.Pieces))
	}
	if !strings.Contains(llm.calls[1].Messages[2].Text, "/sms/text") || llm.calls[1].Model != "content-model" || streamed.Len() == 0 {
		t.Errorf("retry = %q, model = %s", llm.calls[1].Messages[2].Text, llm.calls[1].Model)
	}
}

// The plan prompt lists which totals take "within", so a brief such as "spent 250 or more in the last
// month" can be expressed instead of falling back to the all-time total.
func TestPlanPromptNamesWindowedFields(t *testing.T) {
	cat := testCatalog()
	cat.Fields = append(cat.Fields,
		composer.Field{Name: "total_spent", Type: "number", Operators: []string{"gte"}, Description: "amount spent", Windowed: true},
		composer.Field{Name: "city", Type: "enum", Operators: []string{"eq"}, Values: []string{"Bursa"}, Description: "city"},
	)
	llm := &scriptedLLM{replies: []composer.Response{reply(validPlan)}}
	c, err := service.New(llm, acceptRules{}, cat, service.Config{PlanModel: "m", ContentModel: "m", MaxTokens: 4000, MaxRetries: 2, MaxVariants: 10})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := c.ExtractPlan(context.Background(), planInput()); err != nil {
		t.Fatal(err)
	}
	lines := map[string]string{}
	for _, l := range strings.Split(llm.calls[0].System, "\n") {
		for _, f := range []string{"total_spent", "city"} {
			if strings.HasPrefix(l, "- `"+f+"`") {
				lines[f] = l
			}
		}
	}
	tests := []struct {
		field  string
		window bool
	}{
		{field: "total_spent", window: true},
		{field: "city", window: false},
	}
	for _, tt := range tests {
		t.Run(tt.field, func(t *testing.T) {
			if got := strings.Contains(lines[tt.field], `"within"`); got != tt.window {
				t.Errorf("catalog line %q mentions within = %v, want %v", lines[tt.field], got, tt.window)
			}
		})
	}
}
