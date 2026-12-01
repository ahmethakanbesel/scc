// Package rule parses and checks segment rules against the catalog (docs/segment-rules.md). It is
// pure: no storage, no HTTP. A Rule value can only come from Check, so everything downstream (the SQL
// compiler, snapshots) works on checked rules.
package rule

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"

	"github.com/ahmethakanbesel/smart-campaign-composer/internal/segmentation/catalog"
)

// GroupOp combines the items of a group.
type GroupOp string

// Group operators.
const (
	And GroupOp = "and"
	Or  GroupOp = "or"
	Not GroupOp = "not"
)

// Node is a Group or a Condition.
type Node interface{ node() }

// Group combines conditions and nested groups. A Not group holds exactly one item.
type Group struct {
	Op    GroupOp
	Items []Node
}

// Condition compares one field with a value. Within, set only on windowed fields, limits a total to a
// recent window ("spent in the last month").
type Condition struct {
	Field    catalog.Field
	Operator catalog.Operator
	Value    Value
	Within   *Window
}

func (Group) node()     {}
func (Condition) node() {}

// Window is a relative time window such as "last 30 days".
type Window struct {
	Amount int    `json:"amount"`
	Unit   string `json:"unit"`
}

// Range is an inclusive numeric range.
type Range struct {
	Min float64 `json:"min"`
	Max float64 `json:"max"`
}

// Value holds the checked value of a condition; which field is set depends on the field type and
// operator.
type Value struct {
	String  string
	Strings []string
	Number  float64
	Range   Range
	Window  Window
	Bool    bool
}

// Rule is a checked, normalized rule.
type Rule struct {
	root Group
}

// Root returns the top-level group.
func (r Rule) Root() Group { return r.root }

// MarshalJSON writes the normalized rule in the wire format.
func (r Rule) MarshalJSON() ([]byte, error) { return json.Marshal(encodeGroup(r.root)) }

// Hash identifies the normalized rule; equal rules have equal hashes.
func (r Rule) Hash() string {
	b, _ := r.MarshalJSON() // encoding plain maps and slices can't fail
	return HashJSON(b)
}

// HashJSON hashes the JSON of a normalized rule, as stored.
func HashJSON(b []byte) string {
	sum := sha256.Sum256(b)
	return hex.EncodeToString(sum[:])
}

// Walk calls fn for every condition in r, depth first.
func (r Rule) Walk(fn func(Condition)) { walk(r.root, fn) }

func walk(n Node, fn func(Condition)) {
	switch n := n.(type) {
	case Group:
		for _, it := range n.Items {
			walk(it, fn)
		}
	case Condition:
		fn(n)
	}
}

func encodeGroup(g Group) map[string]any {
	items := make([]any, 0, len(g.Items))
	for _, it := range g.Items {
		switch it := it.(type) {
		case Group:
			items = append(items, encodeGroup(it))
		case Condition:
			items = append(items, encodeCondition(it))
		}
	}
	return map[string]any{"op": g.Op, "conditions": items}
}

func encodeCondition(c Condition) map[string]any {
	m := map[string]any{"field": c.Field.Name, "operator": c.Operator}
	if c.Within != nil {
		m["within"] = *c.Within
	}
	if c.Operator.TakesNoValue() {
		return m
	}
	switch {
	case c.Operator == catalog.In || c.Operator == catalog.NotIn:
		m["value"] = c.Value.Strings
	case c.Operator == catalog.Between:
		m["value"] = c.Value.Range
	case c.Field.Type == catalog.Timestamp:
		m["value"] = c.Value.Window
	case c.Field.Type == catalog.Enum || c.Field.Type == catalog.Text:
		m["value"] = c.Value.String
	case c.Field.Type == catalog.Number:
		m["value"] = c.Value.Number
	case c.Field.Type == catalog.Bool:
		m["value"] = c.Value.Bool
	}
	return m
}
