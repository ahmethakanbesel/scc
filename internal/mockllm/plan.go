package mockllm

import (
	"encoding/json"
	"regexp"
	"strconv"
	"strings"
	"time"
)

// cities the mock recognizes in a brief. The catalog takes any city; the mock only knows these.
var cities = []string{"İstanbul", "Ankara", "İzmir", "Bursa", "Antalya", "Adana", "Konya", "Gaziantep", "Kayseri", "Eskişehir",
	"Düzce", "Bolu", "Trabzon", "Samsun", "Mersin", "Kocaeli", "Sakarya", "Muğla", "Diyarbakır", "Şanlıurfa"}

func tag(msg, name string) string {
	start := strings.Index(msg, "<"+name+">")
	end := strings.Index(msg, "</"+name+">")
	if start < 0 || end < start {
		return ""
	}
	return strings.TrimSpace(msg[start+len(name)+2 : end])
}

func fold(s string) string {
	return strings.ToLower(strings.NewReplacer("İ", "i", "I", "i", "ı", "i", "ş", "s", "Ş", "s", "ğ", "g", "Ğ", "g", "ü", "u", "Ü", "u", "ö", "o", "Ö", "o", "ç", "c", "Ç", "c").Replace(s))
}

var (
	reDays    = regexp.MustCompile(`(\d+)\s*(gun|day)`)
	reMonths  = regexp.MustCompile(`(\d+)\s*(?:ay|months?)\b`)
	reSpend   = regexp.MustCompile(`(\d+)\s*(?:tl|lira|try)\b`)
	rePercent = regexp.MustCompile(`%\s*(\d{1,2})|(\d{1,2})\s*%|yuzde\s*(\d{1,2})`)
	reHour    = regexp.MustCompile(`(?:saat|at)\s*(\d{1,2})`)
	reWeights = regexp.MustCompile(`(\d{2})\s*/\s*(\d{2})`)
	reCoupon  = regexp.MustCompile(`\b[A-Z]{3,10}[0-9]{1,4}\b`)
)

func contains(s string, words ...string) bool {
	for _, w := range words {
		if strings.Contains(s, w) {
			return true
		}
	}
	return false
}

// planReply builds a plausible plan from the brief with simple keyword rules. It understands the
// demo briefs, not language in general.
func planReply(msg, scenario string, retry bool) string {
	brief := tag(msg, "brief")
	b := fold(brief)
	tr := contains(b, "gonder", "kullanici", "musteri", "olsun", "son ")
	allowed := strings.Split(strings.ReplaceAll(tag(msg, "allowed_channels"), " ", ""), ",")
	now, _ := time.Parse(time.RFC3339, tag(msg, "now"))
	loc, err := time.LoadLocation(tag(msg, "timezone"))
	if err != nil {
		loc = time.UTC
	}

	var conds []map[string]any
	var assumptions []string
	for _, c := range cities {
		if strings.Contains(b, fold(c)) {
			conds = append(conds, map[string]any{"field": "city", "operator": "eq", "value": c})
			break
		}
	}
	days := 30
	if m := reDays.FindStringSubmatch(b); m != nil {
		days, _ = strconv.Atoi(m[1])
	}
	cart := contains(b, "sepet", "cart")
	notBought := contains(b, "yapmayan", "almayan", "didn't buy", "did not buy", "without buying", "not purchased", "haven't purchased", "have not purchased", "yapmamis")
	switch {
	case cart:
		conds = append(conds, map[string]any{"field": "last_cart_add_at", "operator": "within_last", "value": map[string]any{"amount": days, "unit": "day"}})
		if notBought {
			conds = append(conds, map[string]any{"field": "cart_open", "operator": "eq", "value": true})
			assumptions = append(assumptions, pick(tr, "Alışveriş yapmamak, son sepete eklemeden sonra satın alma olmaması olarak yorumlandı", "'Didn't buy' means no purchase after the latest cart add"))
		}
	case notBought:
		conds = append(conds, map[string]any{"field": "last_purchase_at", "operator": "not_within_last", "value": map[string]any{"amount": days, "unit": "day"}})
	}
	if m := reSpend.FindStringSubmatch(b); m != nil && contains(b, "alisveris", "harca", "spent", "spend") {
		n, _ := strconv.Atoi(m[1])
		c := map[string]any{"field": "total_spent", "operator": "gte", "value": n}
		if w := window(b); w != nil {
			c["within"] = w
		}
		conds = append(conds, c)
	}
	if contains(b, "gold", "altin") {
		conds = append(conds, map[string]any{"field": "loyalty_tier", "operator": "eq", "value": "gold"})
	}
	if len(conds) == 0 {
		conds = append(conds, map[string]any{"field": "last_cart_add_at", "operator": "within_last", "value": map[string]any{"amount": days, "unit": "day"}})
		assumptions = append(assumptions, pick(tr, "Kitle belirtilmediği için son 30 günde sepete ürün ekleyenler seçildi", "No audience was given, so customers who added to cart in the last 30 days were chosen"))
	}

	channels := []string{}
	mode := "all"
	wantSMS, wantEmail := contains(b, "sms"), contains(b, "e-posta", "eposta", "email", "e-mail", "mail")
	if order := fallbackOrder(b); order != nil {
		channels, mode = allowedFallback(order, allowed)
		assumptions = append(assumptions, fallbackAssumption(tr, channels))
	} else {
		for _, ch := range allowed {
			if (ch == "sms" && (wantSMS || !wantEmail)) || (ch == "email" && (wantEmail || !wantSMS)) {
				channels = append(channels, ch)
			}
		}
		if !wantSMS && !wantEmail {
			assumptions = append(assumptions, pick(tr, "Kanal belirtilmediği için izin verilen tüm kanallar seçildi", "No channel was named, so every allowed channel was chosen"))
		}
	}

	variants := []map[string]any{{"key": "A", "angle": pick(tr, "kampanya hatırlatması", "campaign reminder"), "weight": 100}}
	if contains(b, "iki versiyon", "2 versiyon", "two versions", "two variants", "a/b", "iki farkli") {
		wa, wb := 50, 50
		if m := reWeights.FindStringSubmatch(b); m != nil {
			wa, _ = strconv.Atoi(m[1])
			wb = 100 - wa
		}
		variants = []map[string]any{
			{"key": "A", "angle": pick(tr, "aciliyet", "urgency"), "weight": wa},
			{"key": "B", "angle": pick(tr, "samimi hatırlatma", "friendly reminder"), "weight": wb},
		}
	}

	vars := map[string]any{}
	if m := rePercent.FindStringSubmatch(b); m != nil {
		n, _ := strconv.Atoi(m[1] + m[2] + m[3])
		vars["discount"] = n
	}
	if code := reCoupon.FindString(brief); code != "" {
		vars["coupon_code"] = code
	}

	var schedule any
	if contains(b, "yarin", "tomorrow") {
		hour := 10
		if m := reHour.FindStringSubmatch(b); m != nil {
			hour, _ = strconv.Atoi(m[1])
		}
		d := now.In(loc).AddDate(0, 0, 1)
		schedule = map[string]any{"send_at": time.Date(d.Year(), d.Month(), d.Day(), hour, 0, 0, 0, loc).Format(time.RFC3339)}
	}

	tone := pick(tr, "samimi, kısa", "friendly, short")
	if contains(b, "resmi", "formal") {
		tone = pick(tr, "resmi", "formal")
	}
	unsupported := []string{}
	if contains(b, "doğum günü", "dogum gunu", "birthday") {
		unsupported = append(unsupported, pick(tr, "Doğum günü bilgisi katalogda yok", "Birthday is not in the catalog"))
	}

	if scenario == SchemaError && !retry {
		channels = []string{"push"}
	}
	plan := map[string]any{
		"name":          name(brief),
		"segment":       map[string]any{"op": "and", "conditions": conds},
		"channels":      channels,
		"channel_mode":  mode,
		"schedule":      schedule,
		"variants":      variants,
		"tone":          tone,
		"campaign_vars": vars,
		"assumptions":   append([]string{}, assumptions...),
		"unsupported":   unsupported,
	}
	out, _ := json.Marshal(plan)
	if scenario == InvalidJSON && !retry {
		return "Sure! Here is the campaign plan you asked for:\n" + string(out)
	}
	return string(out)
}

// window returns the period the brief names ("son 1 ay", "last 90 days"), or nil.
func window(b string) map[string]any {
	if m := reMonths.FindStringSubmatch(b); m != nil {
		n, _ := strconv.Atoi(m[1])
		return map[string]any{"amount": n, "unit": "month"}
	}
	if m := reDays.FindStringSubmatch(b); m != nil {
		n, _ := strconv.Atoi(m[1])
		return map[string]any{"amount": n, "unit": "day"}
	}
	return nil
}

func pick(tr bool, trText, enText string) string {
	if tr {
		return trText
	}
	return enText
}

func name(brief string) string {
	words := strings.Fields(brief)
	if len(words) > 6 {
		words = words[:6]
	}
	n := strings.TrimRight(strings.Join(words, " "), ".,;:")
	if r := []rune(n); len(r) > 60 {
		n = string(r[:60])
	}
	if n == "" {
		n = "Campaign"
	}
	return n
}

// fallbackOrder returns the channels in order of preference when the folded text describes a fallback
// ("telefon varsa sms gonder yoksa eposta", "email them, or sms if there's no email"), or nil.
func fallbackOrder(b string) []string {
	if !contains(b, "yoksa", "olmayan", "otherwise", "if there's no", "if there is no", "if they have no", "if they don't have") {
		return nil
	}
	sms := strings.Index(b, "sms")
	email := -1
	for _, w := range []string{"e-posta", "eposta", "e-mail", "email"} {
		if i := strings.Index(b, w); i >= 0 && (email < 0 || i < email) {
			email = i
		}
	}
	switch {
	case sms < 0 || email < 0:
		return nil
	case sms < email:
		return []string{"sms", "email"}
	}
	return []string{"email", "sms"}
}

// allowedFallback keeps the allowed channels of a fallback order; a fallback needs two of them.
func allowedFallback(order, allowed []string) ([]string, string) {
	var out []string
	for _, ch := range order {
		for _, a := range allowed {
			if a == ch {
				out = append(out, ch)
			}
		}
	}
	if len(out) < 2 {
		return out, "all"
	}
	return out, "first_available"
}

func fallbackAssumption(tr bool, channels []string) string {
	names := map[string][2]string{"sms": {"SMS", "SMS"}, "email": {"e-posta", "email"}}
	if len(channels) < 2 {
		return pick(tr, "Yedek kanala izin olmadığı için yalnızca "+names[channels[0]][0]+" kullanıldı",
			"The fallback channel isn't allowed, so only "+names[channels[0]][1]+" is used")
	}
	a, b := names[channels[0]], names[channels[1]]
	return pick(tr, a[0]+" ile ulaşılabilene "+a[0]+", ulaşılamayana "+b[0]+" gider; ikisiyle de ulaşılamayana bir şey gönderilmez",
		"Customers "+a[1]+" can reach get "+a[1]+", the rest get "+b[1]+"; those neither reaches get nothing")
}
