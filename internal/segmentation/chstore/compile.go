package chstore

import (
	"fmt"
	"strconv"
	"strings"

	"github.com/ahmethakanbesel/smart-campaign-composer/internal/segmentation/catalog"
	"github.com/ahmethakanbesel/smart-campaign-composer/internal/segmentation/rule"
)

// compiled is a WHERE expression with its query parameters. Column names come only from the catalog;
// every value is a ClickHouse query parameter ({p0:String}), sent apart from the SQL text. The tenant
// is not here: it is a required parameter of the customer_features_v view.
type compiled struct {
	where  string
	params map[string]string
}

// columns maps catalog fields to view columns. A field missing here is a programming error caught by
// TestEveryFieldCompiles.
var columns = map[string]string{
	"city":             "city",
	"language":         "language",
	"loyalty_tier":     "loyalty_tier",
	"total_orders":     "total_orders",
	"total_spent":      "total_spent",
	"last_cart_add_at": "last_cart_add_at",
	"last_purchase_at": "last_purchase_at",
	"signup_at":        "signup_at",
	"cart_open":        "cart_open",
}

var intervals = map[string]string{"day": "toIntervalDay", "week": "toIntervalWeek", "month": "toIntervalMonth"}

var comparisons = map[catalog.Operator]string{
	catalog.Eq: "=", catalog.Neq: "!=", catalog.Gt: ">", catalog.Gte: ">=", catalog.Lt: "<", catalog.Lte: "<=",
}

// compile turns a checked rule into SQL. It refers to the {as_of:DateTime64(3, 'UTC')} parameter, which
// the caller sets; now() is never used, so results are reproducible.
func compile(r rule.Rule) compiled {
	c := &compiler{params: map[string]string{}}
	return compiled{where: c.group(r.Root()), params: c.params}
}

type compiler struct {
	params map[string]string
	n      int
}

func (c *compiler) param(typ, value string) string {
	name := "p" + strconv.Itoa(c.n)
	c.n++
	c.params[name] = value
	return "{" + name + ":" + typ + "}"
}

func (c *compiler) group(g rule.Group) string {
	parts := make([]string, 0, len(g.Items))
	for _, it := range g.Items {
		switch it := it.(type) {
		case rule.Group:
			parts = append(parts, c.group(it))
		case rule.Condition:
			parts = append(parts, c.condition(it))
		}
	}
	switch g.Op {
	case rule.Not:
		return "NOT (" + strings.Join(parts, " AND ") + ")"
	case rule.Or:
		return "(" + strings.Join(parts, " OR ") + ")"
	default:
		return "(" + strings.Join(parts, " AND ") + ")"
	}
}

func (c *compiler) condition(cond rule.Condition) string {
	col, ok := columns[cond.Field.Name]
	if !ok {
		panic(fmt.Sprintf("chstore: no column for catalog field %q", cond.Field.Name))
	}
	v := cond.Value
	switch cond.Operator {
	case catalog.In:
		return col + " IN " + c.param("Array(String)", arrayLiteral(v.Strings))
	case catalog.NotIn:
		return col + " NOT IN " + c.param("Array(String)", arrayLiteral(v.Strings))
	case catalog.Between:
		return col + " BETWEEN " + c.param("Float64", num(v.Range.Min)) + " AND " + c.param("Float64", num(v.Range.Max))
	case catalog.WithinLast:
		return col + " >= " + c.since(v.Window)
	case catalog.NotWithinLast:
		// "Not in the last 30 days" includes customers who never did it.
		return "(" + col + " IS NULL OR " + col + " < " + c.since(v.Window) + ")"
	case catalog.IsNull:
		return col + " IS NULL"
	case catalog.IsNotNull:
		return col + " IS NOT NULL"
	case catalog.Eq, catalog.Neq, catalog.Gt, catalog.Gte, catalog.Lt, catalog.Lte:
		return col + " " + comparisons[cond.Operator] + " " + c.scalar(cond.Field.Type, v)
	}
	panic(fmt.Sprintf("chstore: operator %q has no SQL pattern", cond.Operator))
}

func (c *compiler) scalar(t catalog.Type, v rule.Value) string {
	switch t {
	case catalog.Enum:
		return c.param("String", v.String)
	case catalog.Bool:
		return c.param("Bool", strconv.FormatBool(v.Bool))
	case catalog.Number:
		return c.param("Float64", num(v.Number))
	case catalog.Timestamp:
	}
	panic(fmt.Sprintf("chstore: type %q has no scalar comparison", t))
}

func (c *compiler) since(w rule.Window) string {
	return "{as_of:DateTime64(3, 'UTC')} - " + intervals[w.Unit] + "(" + c.param("UInt16", strconv.Itoa(w.Amount)) + ")"
}

func num(f float64) string { return strconv.FormatFloat(f, 'f', -1, 64) }

// arrayLiteral formats a ClickHouse Array(String) parameter value.
func arrayLiteral(values []string) string {
	quoted := make([]string, len(values))
	r := strings.NewReplacer(`\`, `\\`, `'`, `\'`)
	for i, v := range values {
		quoted[i] = "'" + r.Replace(v) + "'"
	}
	return "[" + strings.Join(quoted, ",") + "]"
}
