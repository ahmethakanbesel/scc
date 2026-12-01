package rule

import (
	"bytes"
	"encoding/json"
	"fmt"
	"math"
	"slices"
	"strconv"
	"strings"
	"unicode/utf8"

	"golang.org/x/text/unicode/norm"

	"github.com/ahmethakanbesel/smart-campaign-composer/internal/segmentation/catalog"
)

// Check parses raw, checks it against cat and returns the normalized rule. Enum values are matched
// ignoring case and Turkish accents and are rewritten to their catalog spelling; text values are
// trimmed and keep their spelling (the query compares them folded). All problems are returned, not only
// the first.
func Check(raw []byte, cat *catalog.Catalog) (Rule, CheckError) {
	var v any
	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.UseNumber()
	if err := dec.Decode(&v); err != nil {
		return Rule{}, CheckError{{Path: "", Code: CodeInvalidJSON, Params: map[string]any{"error": err.Error()}}}
	}
	c := &checker{cat: cat}
	g, ok := c.group(v, "", 1)
	if c.conditions > cat.Limits().MaxConditions {
		c.add("", CodeTooManyConditions, map[string]any{"count": c.conditions, "max": cat.Limits().MaxConditions})
	}
	if !ok || len(c.problems) > 0 {
		return Rule{}, c.problems
	}
	return Rule{root: g}, nil
}

type checker struct {
	cat        *catalog.Catalog
	problems   CheckError
	conditions int
}

func (c *checker) add(path, code string, params map[string]any) {
	c.problems = append(c.problems, Problem{Path: path, Code: code, Params: params})
}

func (c *checker) object(v any, path string, allowed ...string) (map[string]any, bool) {
	m, ok := v.(map[string]any)
	if !ok {
		c.add(path, CodeNotObject, nil)
		return nil, false
	}
	keys := make([]string, 0, len(m))
	for k := range m {
		keys = append(keys, k)
	}
	slices.Sort(keys)
	for _, k := range keys {
		if !slices.Contains(allowed, k) {
			c.add(path+"/"+escape(k), CodeUnknownKey, map[string]any{"key": k})
		}
	}
	return m, true
}

func (c *checker) group(v any, path string, depth int) (Group, bool) {
	m, ok := c.object(v, path, "op", "conditions")
	if !ok {
		return Group{}, false
	}
	if depth > c.cat.Limits().MaxDepth {
		c.add(path, CodeTooDeep, map[string]any{"max": c.cat.Limits().MaxDepth})
		return Group{}, false
	}
	g := Group{}
	opRaw, has := m["op"]
	if !has {
		c.add(path, CodeMissingKey, map[string]any{"key": "op"})
	} else {
		op, _ := opRaw.(string)
		g.Op = GroupOp(op)
		if g.Op != And && g.Op != Or && g.Op != Not {
			c.add(path+"/op", CodeInvalidGroupOp, map[string]any{"op": fmt.Sprint(opRaw)})
		}
	}
	itemsRaw, has := m["conditions"]
	if !has {
		c.add(path, CodeMissingKey, map[string]any{"key": "conditions"})
		return g, false
	}
	items, isList := itemsRaw.([]any)
	switch {
	case !isList:
		c.add(path+"/conditions", CodeValueType, map[string]any{"expected": "a list"})
		return g, false
	case len(items) == 0:
		c.add(path+"/conditions", CodeEmptyGroup, nil)
	case g.Op == Not && len(items) != 1:
		c.add(path+"/conditions", CodeNotNeedsOne, map[string]any{"count": len(items)})
	}
	ok = true
	for i, it := range items {
		p := path + "/conditions/" + strconv.Itoa(i)
		var n Node
		var itemOK bool
		if im, isObj := it.(map[string]any); isObj && hasAny(im, "op", "conditions") {
			n, itemOK = c.group(it, p, depth+1)
		} else {
			n, itemOK = c.condition(it, p)
		}
		ok = ok && itemOK
		g.Items = append(g.Items, n)
	}
	return g, ok
}

func hasAny(m map[string]any, keys ...string) bool {
	for _, k := range keys {
		if _, ok := m[k]; ok {
			return true
		}
	}
	return false
}

func (c *checker) condition(v any, path string) (Condition, bool) {
	c.conditions++
	m, ok := c.object(v, path, "field", "operator", "value", "within")
	if !ok {
		return Condition{}, false
	}
	name, _ := m["field"].(string)
	if _, has := m["field"]; !has {
		c.add(path, CodeMissingKey, map[string]any{"key": "field"})
		return Condition{}, false
	}
	f, known := c.cat.Field(name)
	if !known {
		c.add(path+"/field", CodeUnknownField, map[string]any{"field": fmt.Sprint(m["field"]), "known": fieldNames(c.cat)})
		return Condition{}, false
	}
	opName, has := m["operator"].(string)
	if !has {
		c.add(path, CodeMissingKey, map[string]any{"key": "operator"})
		return Condition{}, false
	}
	op := catalog.Operator(opName)
	if !f.Allows(op) {
		c.add(path+"/operator", CodeOperatorNotAllowed, map[string]any{
			"operator": opName, "type": f.Type, "field": f.Name, "allowed": joinOps(f.Operators),
		})
		return Condition{}, false
	}
	cond := Condition{Field: f, Operator: op}
	if w, has := m["within"]; has {
		if !f.Windowed {
			c.add(path+"/within", CodeWithinNotAllowed, map[string]any{"field": f.Name})
			return cond, false
		}
		val, ok := c.window(w, path+"/within")
		if !ok {
			return cond, false
		}
		cond.Within = &val.Window
	}
	raw, hasValue := m["value"]
	if op.TakesNoValue() {
		if hasValue {
			c.add(path+"/value", CodeValueNotAllowed, map[string]any{"operator": opName})
			return cond, false
		}
		return cond, true
	}
	if !hasValue || raw == nil {
		c.add(path, CodeValueRequired, map[string]any{"operator": opName})
		return cond, false
	}
	val, ok := c.value(f, op, raw, path+"/value")
	cond.Value = val
	return cond, ok
}

func (c *checker) value(f catalog.Field, op catalog.Operator, raw any, path string) (Value, bool) {
	switch {
	case op == catalog.In || op == catalog.NotIn:
		return c.list(f, raw, path)
	case op == catalog.Between:
		return c.numRange(raw, path)
	case f.Type == catalog.Timestamp:
		return c.window(raw, path)
	case f.Type == catalog.Enum, f.Type == catalog.Text:
		s, ok := c.item(f, raw, path)
		return Value{String: s}, ok
	case f.Type == catalog.Number:
		n, ok := c.number(raw, path)
		return Value{Number: n}, ok
	case f.Type == catalog.Bool:
		b, ok := raw.(bool)
		if !ok {
			c.add(path, CodeValueType, map[string]any{"expected": "true or false"})
		}
		return Value{Bool: b}, ok
	}
	return Value{}, false
}

func (c *checker) list(f catalog.Field, raw any, path string) (Value, bool) {
	list, ok := raw.([]any)
	if !ok {
		c.add(path, CodeValueType, map[string]any{"expected": "a list of values"})
		return Value{}, false
	}
	if len(list) == 0 {
		c.add(path, CodeEmptyValues, nil)
		return Value{}, false
	}
	if max := c.cat.Limits().MaxInValues; len(list) > max {
		c.add(path, CodeTooManyValues, map[string]any{"count": len(list), "max": max})
		return Value{}, false
	}
	out := make([]string, 0, len(list))
	ok = true
	for i, it := range list {
		s, itemOK := c.item(f, it, path+"/"+strconv.Itoa(i))
		ok = ok && itemOK
		if itemOK && !slices.ContainsFunc(out, func(o string) bool { return Fold(o) == Fold(s) }) {
			out = append(out, s)
		}
	}
	return Value{Strings: out}, ok
}

// item checks one value of an enum or text field.
func (c *checker) item(f catalog.Field, raw any, path string) (string, bool) {
	if f.Type == catalog.Text {
		return c.text(raw, path)
	}
	return c.enumValue(f, raw, path)
}

// text accepts any text of 1 to catalog.MaxTextLen characters, with spaces trimmed and collapsed.
func (c *checker) text(raw any, path string) (string, bool) {
	s, ok := raw.(string)
	s = strings.Join(strings.Fields(norm.NFC.String(s)), " ")
	if !ok || s == "" || utf8.RuneCountInString(s) > catalog.MaxTextLen {
		c.add(path, CodeValueType, map[string]any{"expected": fmt.Sprintf("a text of 1 to %d characters", catalog.MaxTextLen)})
		return "", false
	}
	return s, true
}

func (c *checker) enumValue(f catalog.Field, raw any, path string) (string, bool) {
	s, ok := raw.(string)
	if !ok {
		c.add(path, CodeValueType, map[string]any{"expected": "a text value"})
		return "", false
	}
	if canonical, found := MatchEnum(f.Values, s); found {
		return canonical, true
	}
	params := map[string]any{"value": s, "field": f.Name, "allowed": strings.Join(f.Values, ", ")}
	if sug := Suggest(f.Values, s); sug != "" {
		params["suggestion"] = fmt.Sprintf(" (did you mean %s?)", sug)
		params["suggested"] = sug
	}
	c.add(path, CodeUnknownValue, params)
	return "", false
}

func (c *checker) number(raw any, path string) (float64, bool) {
	n, ok := raw.(json.Number)
	if !ok {
		c.add(path, CodeValueType, map[string]any{"expected": "a number"})
		return 0, false
	}
	f, err := n.Float64()
	if err != nil || math.IsInf(f, 0) || math.IsNaN(f) || f < 0 {
		c.add(path, CodeValueType, map[string]any{"expected": "a number of zero or more"})
		return 0, false
	}
	return f, true
}

func (c *checker) numRange(raw any, path string) (Value, bool) {
	m, ok := c.object(raw, path, "min", "max")
	if !ok {
		return Value{}, false
	}
	minRaw, hasMin := m["min"]
	maxRaw, hasMax := m["max"]
	if !hasMin || !hasMax {
		c.add(path, CodeValueType, map[string]any{"expected": `{"min": number, "max": number}`})
		return Value{}, false
	}
	lo, ok1 := c.number(minRaw, path+"/min")
	hi, ok2 := c.number(maxRaw, path+"/max")
	if !ok1 || !ok2 {
		return Value{}, false
	}
	if lo > hi {
		c.add(path, CodeRangeOrder, nil)
		return Value{}, false
	}
	return Value{Range: Range{Min: lo, Max: hi}}, true
}

func (c *checker) window(raw any, path string) (Value, bool) {
	m, ok := c.object(raw, path, "amount", "unit")
	if !ok {
		return Value{}, false
	}
	n, isNum := m["amount"].(json.Number)
	amount, err := n.Int64()
	if !isNum || err != nil {
		c.add(path+"/amount", CodeValueType, map[string]any{"expected": "a whole number"})
		return Value{}, false
	}
	maxAmount := c.cat.Limits().MaxAmount
	if amount < 1 || amount > int64(maxAmount) {
		c.add(path+"/amount", CodeAmountOutOfRange, map[string]any{"max": maxAmount})
		return Value{}, false
	}
	unit, _ := m["unit"].(string)
	unit = strings.TrimSuffix(strings.ToLower(unit), "s")
	if !slices.Contains(catalog.Units, unit) {
		c.add(path+"/unit", CodeUnknownUnit, map[string]any{"unit": fmt.Sprint(m["unit"])})
		return Value{}, false
	}
	return Value{Window: Window{Amount: int(amount), Unit: unit}}, true
}

func fieldNames(cat *catalog.Catalog) string {
	fs := cat.Fields()
	names := make([]string, len(fs))
	for i, f := range fs {
		names[i] = f.Name
	}
	return strings.Join(names, ", ")
}

func joinOps(ops []catalog.Operator) string {
	s := make([]string, len(ops))
	for i, o := range ops {
		s[i] = string(o)
	}
	return strings.Join(s, ", ")
}

// escape escapes a key for use in a JSON pointer.
func escape(k string) string {
	return strings.ReplaceAll(strings.ReplaceAll(k, "~", "~0"), "/", "~1")
}
