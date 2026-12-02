package mockllm

import (
	"encoding/json"
	"fmt"
	"strconv"
	"strings"
)

// planRevisionReply applies the instructions the demo uses to the current plan: add or exclude a
// city, change the discount, add a variant, switch channels, change the tone. Anything else is
// reported as unsupported.
func planRevisionReply(msg, scenario string, retry bool) string {
	var plan map[string]any
	_ = json.Unmarshal([]byte(tag(msg, "current_plan")), &plan)
	if plan == nil {
		plan = map[string]any{}
	}
	instr := tag(msg, "instruction")
	in := fold(instr)
	tr := contains(in, "ekle", "cikar", "haric", "olsun", "yap", "indirim", "varyant", "gitsin", "gonder", "yoksa", "olmayan")
	var changes []string
	seg, _ := plan["segment"].(map[string]any)
	if seg == nil {
		seg = map[string]any{"op": "and", "conditions": []any{}}
	}
	conds, _ := seg["conditions"].([]any)

	for _, c := range cities {
		if !strings.Contains(in, fold(c)) {
			continue
		}
		if contains(in, "exclude", "without", "haric", "cikar", "disinda") {
			conds = append(conds, map[string]any{"op": "not", "conditions": []any{map[string]any{"field": "city", "operator": "eq", "value": c}}})
			changes = append(changes, pick(tr, c+" kitleden çıkarıldı", c+" removed from the audience"))
			continue
		}
		added := false
		for i, x := range conds {
			cond, _ := x.(map[string]any)
			if cond["field"] != "city" {
				continue
			}
			values := []any{}
			switch v := cond["value"].(type) {
			case string:
				values = append(values, v)
			case []any:
				values = v
			}
			values = append(values, c)
			conds[i] = map[string]any{"field": "city", "operator": "in", "value": values}
			added = true
		}
		if !added {
			conds = append(conds, map[string]any{"field": "city", "operator": "eq", "value": c})
		}
		changes = append(changes, pick(tr, c+" kitleye eklendi", c+" added to the audience"))
	}
	seg["conditions"] = conds
	plan["segment"] = seg

	if m := rePercent.FindStringSubmatch(instr); m != nil {
		n, _ := strconv.Atoi(m[1] + m[2])
		vars, _ := plan["campaign_vars"].(map[string]any)
		if vars == nil {
			vars = map[string]any{}
		}
		vars["discount"] = n
		plan["campaign_vars"] = vars
		changes = append(changes, pick(tr, fmt.Sprintf("İndirim %%%d oldu", n), fmt.Sprintf("Discount is now %d%%", n)))
	}
	if contains(in, "third", "another variant", "ucuncu", "yeni varyant", "variant c") {
		variants, _ := plan["variants"].([]any)
		if len(variants) < 3 {
			variants = append(variants, map[string]any{"key": string(rune('A' + len(variants))), "angle": pick(tr, "sadakat", "loyalty"), "weight": 0})
			weights := []int{40, 30, 30}
			if len(variants) == 2 {
				weights = []int{50, 50}
			}
			for i := range variants {
				v, _ := variants[i].(map[string]any)
				v["weight"] = weights[i]
			}
			plan["variants"] = variants
			changes = append(changes, pick(tr, "Yeni varyant eklendi; ağırlıklar güncellendi", "Variant added; weights updated"))
		}
	}
	if plan["channel_mode"] == nil {
		plan["channel_mode"] = "all"
	}
	switch {
	case contains(in, "only email", "sadece e-posta", "sadece eposta", "just email"):
		plan["channels"], plan["channel_mode"] = []any{"email"}, "all"
		changes = append(changes, pick(tr, "Yalnızca e-posta", "Email only"))
	case contains(in, "only sms", "sadece sms", "just sms"):
		plan["channels"], plan["channel_mode"] = []any{"sms"}, "all"
		changes = append(changes, pick(tr, "Yalnızca SMS", "SMS only"))
	case fallbackOrder(in) != nil:
		allowed := strings.Split(strings.ReplaceAll(tag(msg, "allowed_channels"), " ", ""), ",")
		channels, mode := allowedFallback(fallbackOrder(in), allowed)
		plan["channels"], plan["channel_mode"] = channels, mode
		changes = append(changes, fallbackAssumption(tr, channels))
	}
	if contains(in, "formal", "resmi") {
		plan["tone"] = pick(tr, "resmi", "formal")
		changes = append(changes, pick(tr, "Ton resmi oldu", "Tone is now formal"))
	}
	unsupported, _ := plan["unsupported"].([]any)
	if unsupported == nil {
		unsupported = []any{}
	}
	if len(changes) == 0 {
		unsupported = append(unsupported, instr)
		changes = append(changes, pick(tr, "Değişiklik yapılamadı", "No change could be made"))
	}
	plan["unsupported"] = unsupported
	if plan["assumptions"] == nil {
		plan["assumptions"] = []any{}
	}
	if scenario == SchemaError && !retry {
		plan["channels"] = []any{"push"}
	}
	out, _ := json.Marshal(map[string]any{"plan": plan, "changes": changes})
	if scenario == InvalidJSON && !retry {
		return "Here is the revised plan: " + string(out)
	}
	return string(out)
}

// contentRevisionReply rewrites the current content for the demo instructions: more urgent, shorter,
// mention free shipping. Unknown instructions keep the text.
func contentRevisionReply(msg, scenario string, retry bool) string {
	lang := tag(msg, "language")
	in := fold(tag(msg, "instruction"))
	var current map[string]map[string]string
	_ = json.Unmarshal([]byte(tag(msg, "current_content")), &current)
	discount := strings.Contains(tag(msg, "campaign_values"), "discount")
	urgent := contains(in, "acil", "urgent", "hurry", "aciliyet")
	short := contains(in, "short", "kisa")
	base := texts(lang, urgent, discount)
	out := map[string]any{}
	channels := strings.Split(strings.ReplaceAll(tag(msg, "channels"), " ", ""), ",")
	for _, ch := range channels {
		cur := current[ch]
		switch ch {
		case "sms":
			text := cur["text"]
			if text == "" || urgent || short {
				text = base.sms
			}
			if contains(in, "free shipping", "ucretsiz kargo") {
				text = pick(lang == "tr", `{{ first_name | default: "Merhaba" }}, ücretsiz kargo fırsatı! Sepetini tamamla: {{ link }}`, `{{ first_name | default: "Hi" }}, free shipping on your cart! Finish here: {{ link }}`)
			}
			if scenario == SchemaError && !retry {
				text = strings.Repeat(text+" ", 3)
			}
			out["sms"] = map[string]string{"text": text}
		case "email":
			e := map[string]string{"subject": base.subject, "preview": base.preview, "headline": base.headline, "body": base.body, "button": base.button}
			for _, k := range []string{"subject", "preview", "headline", "body", "button"} {
				if v := cur[k]; v != "" && !urgent && !short {
					e[k] = v
				}
			}
			if short {
				e["body"] = strings.SplitN(e["body"], "\n\n", 2)[0]
			}
			if contains(in, "free shipping", "ucretsiz kargo") && !strings.Contains(fold(e["body"]), "kargo") && !strings.Contains(fold(e["body"]), "shipping") {
				e["body"] += pick(lang == "tr", "\n\nÜstelik kargo ücretsiz.", "\n\nAnd shipping is free.")
			}
			out["email"] = e
		}
	}
	b, _ := json.Marshal(out)
	return string(b)
}
