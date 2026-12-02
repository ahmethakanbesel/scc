package segmentation

import "strconv"

// RuleSchema returns the JSON Schema (draft 2020-12) of a rule. It is generated from the catalog, so
// fields, operators and enum values always match what rule checking accepts. Nesting is written out
// level by level, which enforces the depth limit in the schema itself.
func (c *Catalog) RuleSchema() map[string]any {
	defs := map[string]any{"condition": map[string]any{"anyOf": c.conditionSchemas()}}
	depth := max(c.limits.MaxDepth, 1)
	for level := depth; level >= 1; level-- {
		item := []any{ref("condition")}
		if level < depth {
			item = append(item, ref(groupName(level+1)))
		}
		defs[groupName(level)] = map[string]any{
			"type":                 "object",
			"additionalProperties": false,
			"required":             []string{"op", "conditions"},
			"properties": map[string]any{
				"op":         map[string]any{"enum": []string{"and", "or", "not"}, "description": "not holds exactly one item"},
				"conditions": map[string]any{"type": "array", "minItems": 1, "maxItems": c.limits.MaxConditions, "items": map[string]any{"anyOf": item}},
			},
		}
	}
	return map[string]any{
		"$schema": "https://json-schema.org/draft/2020-12/schema",
		"$ref":    "#/$defs/" + groupName(1),
		"$defs":   defs,
	}
}

func groupName(level int) string { return "group_" + strconv.Itoa(level) }

func ref(name string) map[string]any { return map[string]any{"$ref": "#/$defs/" + name} }

func (c *Catalog) conditionSchemas() []any {
	var out []any
	for _, f := range c.fields {
		for _, v := range c.variants(f) {
			props := map[string]any{
				"field":    map[string]any{"const": f.Name, "description": f.Description},
				"operator": map[string]any{"enum": v.ops},
			}
			if f.Windowed {
				w := c.window()
				w["description"] = "Optional: count only purchases in this recent window; leave it out to count all of them"
				props["within"] = w
			}
			required := []string{"field", "operator"}
			if v.value != nil {
				props["value"] = v.value
				required = append(required, "value")
			}
			out = append(out, map[string]any{"type": "object", "additionalProperties": false, "required": required, "properties": props})
		}
	}
	return out
}

func (c *Catalog) window() map[string]any {
	return map[string]any{
		"type": "object", "additionalProperties": false, "required": []string{"amount", "unit"},
		"properties": map[string]any{
			"amount": map[string]any{"type": "integer", "minimum": 1, "maximum": c.limits.MaxAmount},
			"unit":   map[string]any{"enum": Units},
		},
	}
}

type variant struct {
	ops   []Operator
	value map[string]any
}

func (c *Catalog) variants(f Field) []variant {
	pick := func(ops ...Operator) []Operator {
		var out []Operator
		for _, o := range ops {
			if f.Allows(o) {
				out = append(out, o)
			}
		}
		return out
	}
	window := c.window()
	number := map[string]any{"type": "number", "minimum": 0}
	text := map[string]any{"type": "string", "minLength": 1, "maxLength": MaxTextLen}
	var vs []variant
	add := func(ops []Operator, value map[string]any) {
		if len(ops) > 0 {
			vs = append(vs, variant{ops: ops, value: value})
		}
	}
	switch f.Type {
	case Enum:
		add(pick(Eq, Neq), map[string]any{"enum": f.Values})
		add(pick(In, NotIn), map[string]any{"type": "array", "minItems": 1, "maxItems": c.limits.MaxInValues, "uniqueItems": true, "items": map[string]any{"enum": f.Values}})
	case Text:
		add(pick(Eq, Neq), text)
		add(pick(In, NotIn), map[string]any{"type": "array", "minItems": 1, "maxItems": c.limits.MaxInValues, "items": text})
	case Number:
		add(pick(Eq, Gt, Gte, Lt, Lte), number)
		add(pick(Between), map[string]any{"type": "object", "additionalProperties": false, "required": []string{"min", "max"},
			"properties": map[string]any{"min": number, "max": number}})
	case Timestamp:
		add(pick(WithinLast, NotWithinLast), window)
		add(pick(IsNull, IsNotNull), nil)
	case Bool:
		add(pick(Eq), map[string]any{"type": "boolean"})
	}
	return vs
}
