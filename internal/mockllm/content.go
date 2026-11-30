package mockllm

import (
	"encoding/json"
	"regexp"
	"strings"
)

var reVariant = regexp.MustCompile(`<variant key="([A-Z])">([^<]*)</variant>`)

type copyText struct {
	sms, subject, preview, headline, body, button string
}

// contentReply writes messages that fit the limits for the demo languages.
func contentReply(msg, scenario string, retry bool) string {
	lang := tag(msg, "language")
	channels := strings.Split(strings.ReplaceAll(tag(msg, "channels"), " ", ""), ",")
	values := tag(msg, "campaign_values")
	hasDiscount := strings.Contains(values, "discount")
	angle := ""
	if m := reVariant.FindStringSubmatch(msg); m != nil {
		angle = fold(m[2])
	}
	urgent := strings.Contains(angle, "acil") || strings.Contains(angle, "urgen")

	c := texts(lang, urgent, hasDiscount)
	out := map[string]any{}
	for _, ch := range channels {
		switch ch {
		case "sms":
			text := c.sms
			if scenario == SchemaError && !retry {
				text = strings.Repeat(c.sms+" ", 3) // too long: the retry shortens it
			}
			out["sms"] = map[string]string{"text": text}
		case "email":
			out["email"] = map[string]string{"subject": c.subject, "preview": c.preview, "headline": c.headline, "body": c.body, "button": c.button}
		}
	}
	b, _ := json.Marshal(out)
	if scenario == InvalidJSON && !retry {
		return "```json\n" + string(b) + "\n``` I hope this helps!"
	}
	return string(b)
}

func texts(lang string, urgent, discount bool) copyText {
	offerTR, offerEN := "Sepetindeki ürünler seni bekliyor", "The items in your cart are waiting"
	if discount {
		offerTR, offerEN = "Sepetine özel {{ discount }} indirim seni bekliyor", "A {{ discount }} discount on your cart is waiting"
	}
	if lang == "tr" {
		c := copyText{
			sms:      `{{ first_name | default: "Merhaba" }}, ` + lower(offerTR) + `. Hemen tamamla: {{ link }}`,
			subject:  offerTR,
			preview:  "Seçtiğin ürünler hâlâ sepetinde.",
			headline: `{{ first_name | default: "Merhaba" }}, sepetin hazır`,
			body:     "Beğendiğin ürünleri sepetinde senin için saklıyoruz.\n\nAlışverişini birkaç tıkla tamamlayabilirsin.",
			button:   "Alışverişe dön",
		}
		if urgent {
			c.sms = `{{ first_name | default: "Merhaba" }}, son 48 saat! ` + offerTR + `: {{ link }}`
			c.subject = "Son 48 saat: " + lower(offerTR)
			c.headline = "Acele et, süre doluyor"
			c.body = "Fırsat 48 saat içinde sona eriyor.\n\nSepetindeki ürünler tükenmeden siparişini tamamla."
			c.button = "Hemen tamamla"
		}
		return c
	}
	c := copyText{
		sms:      `Hi {{ first_name | default: "there" }}, ` + lower(offerEN) + `. Finish your order: {{ link }}`,
		subject:  offerEN,
		preview:  "The items you picked are still in your cart.",
		headline: `{{ first_name | default: "Hello" }}, your cart is ready`,
		body:     "We saved the items you liked in your cart.\n\nYou can finish your order in a few clicks.",
		button:   "Back to my cart",
	}
	if urgent {
		c.sms = `{{ first_name | default: "Hi" }}, 48 hours left! ` + offerEN + `: {{ link }}`
		c.subject = "48 hours left: " + lower(offerEN)
		c.headline = "Hurry, time is running out"
		c.body = "The offer ends in 48 hours.\n\nComplete your order before the items sell out."
		c.button = "Complete my order"
	}
	return c
}

func lower(s string) string {
	if s == "" {
		return s
	}
	r := []rune(s)
	first := string(r[0])
	if first == "S" {
		first = "s"
	} else {
		first = strings.ToLower(first)
	}
	return first + string(r[1:])
}
