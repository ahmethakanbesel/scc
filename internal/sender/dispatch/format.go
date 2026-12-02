package dispatch

import (
	"html"

	"github.com/ahmethakanbesel/smart-campaign-composer/internal/domain/emailhtml"

	"strconv"
	"strings"
)

// FormatVars formats raw customer values for the message's language: prices with the local separators
// and currency, tiers capitalized.
func FormatVars(language string, raw map[string]string) map[string]string {
	out := make(map[string]string, len(raw))
	for k, v := range raw {
		out[k] = v
	}
	if p, err := strconv.ParseFloat(raw["last_cart_price"], 64); err == nil {
		out["last_cart_price"] = Money(language, p)
	}
	if t := raw["loyalty_tier"]; t != "" {
		out["loyalty_tier"] = strings.ToUpper(t[:1]) + t[1:]
	}
	return out
}

// Money formats an amount in Turkish lira: "1.299,90 TL" in Turkish, "TRY 1,299.90" otherwise.
func Money(language string, amount float64) string {
	s := strconv.FormatFloat(amount, 'f', 2, 64)
	whole, frac, _ := strings.Cut(s, ".")
	var groups []string
	for len(whole) > 3 {
		groups = append([]string{whole[len(whole)-3:]}, groups...)
		whole = whole[:len(whole)-3]
	}
	groups = append([]string{whole}, groups...)
	if language == "tr" {
		return strings.Join(groups, ".") + "," + frac + " TL"
	}
	return "TRY " + strings.Join(groups, ",") + "." + frac
}

var unsubscribeText = map[string]string{"tr": "Bu e-postaları almak istemiyorsan aboneliğini iptal et", "en": "Don't want these emails? Unsubscribe"}

// emailHTML is the fixed email layout (FEATURES.md, F4): Claude writes fields, never HTML.
func emailHTML(language, headline, body, button, preview, link, unsubscribe string) string {
	var paragraphs strings.Builder
	if emailhtml.IsHTML(body) {
		// A hand-edited body: cleaned against the allowed tags, with customer values escaped.
		paragraphs.WriteString(`<div style="font-size:16px;line-height:24px;color:#283146">` + emailhtml.Clean(body) + `</div>`)
		body = ""
	}
	for _, p := range strings.Split(strings.ReplaceAll(body, "\r\n", "\n"), "\n\n") {
		if p = strings.TrimSpace(p); p != "" {
			paragraphs.WriteString(`<p style="margin:0 0 16px;font-size:16px;line-height:24px;color:#283146">` +
				strings.ReplaceAll(html.EscapeString(p), "\n", "<br>") + "</p>")
		}
	}
	unsub, ok := unsubscribeText[language]
	if !ok {
		unsub = unsubscribeText["en"]
	}
	e := html.EscapeString
	return `<!doctype html><html lang="` + e(language) + `"><head><meta charset="utf-8"><meta name="viewport" content="width=device-width">` +
		`</head><body style="margin:0;background:#f2f4f8;font-family:Arial,sans-serif">` +
		`<div style="display:none;max-height:0;overflow:hidden">` + e(preview) + `</div>` +
		`<table role="presentation" width="100%" cellpadding="0" cellspacing="0"><tr><td align="center" style="padding:24px">` +
		`<table role="presentation" width="560" cellpadding="0" cellspacing="0" style="background:#fff;border:1px solid #e2e6ee;border-radius:4px">` +
		`<tr><td style="padding:32px">` +
		`<h1 style="margin:0 0 16px;font-size:24px;line-height:32px;color:#121a2e">` + e(headline) + `</h1>` +
		paragraphs.String() +
		`<a href="` + e(link) + `" style="display:inline-block;background:#5745db;color:#fff;text-decoration:none;padding:12px 20px;border-radius:4px;font-weight:bold">` + e(button) + `</a>` +
		`</td></tr></table>` +
		`<p style="font-size:12px;color:#687287"><a href="` + e(unsubscribe) + `" style="color:#687287">` + e(unsub) + `</a></p>` +
		`</td></tr></table></body></html>`
}
