package segmentation

import (
	"fmt"
	"strconv"
	"strings"

	"github.com/ahmethakanbesel/smart-campaign-composer/internal/domain/segmentation"
)

// compiled is a WHERE expression with its query parameters. Column names come only from the catalog;
// every value is a ClickHouse query parameter ({p0:String}), sent apart from the SQL text. The tenant
// is not a parameter here: it is required by the customer_features_v and purchases_v views, and the
// caller sets {tenant:UUID}.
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

// windowed maps windowed catalog fields to their aggregate over purchases_v. A field missing here is a
// programming error caught by TestEveryFieldCompiles.
var windowed = map[string]string{
	"total_orders": "count()",
	"total_spent":  "sum(amount)",
}

var intervals = map[string]string{"day": "toIntervalDay", "week": "toIntervalWeek", "month": "toIntervalMonth"}

var comparisons = map[segmentation.Operator]string{
	segmentation.Eq: "=", segmentation.Neq: "!=", segmentation.Gt: ">", segmentation.Gte: ">=", segmentation.Lt: "<", segmentation.Lte: "<=",
}

// compile turns a checked rule into SQL. It refers to the {as_of:DateTime64(3, 'UTC')} parameter, which
// the caller sets; now() is never used, so results are reproducible.
func compile(r segmentation.Rule) compiled {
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

func (c *compiler) group(g segmentation.Group) string {
	parts := make([]string, 0, len(g.Items))
	for _, it := range g.Items {
		switch it := it.(type) {
		case segmentation.Group:
			parts = append(parts, c.group(it))
		case segmentation.Condition:
			parts = append(parts, c.condition(it))
		}
	}
	switch g.Op {
	case segmentation.Not:
		return "NOT (" + strings.Join(parts, " AND ") + ")"
	case segmentation.Or:
		return "(" + strings.Join(parts, " OR ") + ")"
	default:
		return "(" + strings.Join(parts, " AND ") + ")"
	}
}

func (c *compiler) condition(cond segmentation.Condition) string {
	col, ok := columns[cond.Field.Name]
	if !ok {
		panic(fmt.Sprintf("chstore: no column for catalog field %q", cond.Field.Name))
	}
	if cond.Within != nil {
		return c.windowed(cond)
	}
	v := cond.Value
	if cond.Field.Type == segmentation.Text {
		col = folded(col)
		v.String = segmentation.Fold(v.String)
		v.Strings = make([]string, len(cond.Value.Strings))
		for i, s := range cond.Value.Strings {
			v.Strings[i] = segmentation.Fold(s)
		}
	}
	switch cond.Operator {
	case segmentation.In:
		return col + " IN " + c.param("Array(String)", arrayLiteral(v.Strings))
	case segmentation.NotIn:
		return col + " NOT IN " + c.param("Array(String)", arrayLiteral(v.Strings))
	case segmentation.Between:
		return col + " BETWEEN " + c.param("Float64", num(v.Range.Min)) + " AND " + c.param("Float64", num(v.Range.Max))
	case segmentation.WithinLast:
		return col + " >= " + c.since(v.Window)
	case segmentation.NotWithinLast:
		// "Not in the last 30 days" includes customers who never did it.
		return "(" + col + " IS NULL OR " + col + " < " + c.since(v.Window) + ")"
	case segmentation.IsNull:
		return col + " IS NULL"
	case segmentation.IsNotNull:
		return col + " IS NOT NULL"
	case segmentation.Eq, segmentation.Neq, segmentation.Gt, segmentation.Gte, segmentation.Lt, segmentation.Lte:
		return col + " " + comparisons[cond.Operator] + " " + c.scalar(cond.Field.Type, v)
	}
	panic(fmt.Sprintf("chstore: operator %q has no SQL pattern", cond.Operator))
}

func (c *compiler) scalar(t segmentation.Type, v segmentation.Value) string {
	switch t {
	case segmentation.Enum, segmentation.Text:
		return c.param("String", v.String)
	case segmentation.Bool:
		return c.param("Bool", strconv.FormatBool(v.Bool))
	case segmentation.Number:
		return c.param("Float64", num(v.Number))
	case segmentation.Timestamp:
	}
	panic(fmt.Sprintf("chstore: type %q has no scalar comparison", t))
}

// windowed compiles a total limited to a recent window. Customers without a purchase in the window
// have a total of 0 but no row in the subquery, so when 0 satisfies the comparison ("spent less than
// 100") the condition is written the other way round: everyone except those whose total fails it.
func (c *compiler) windowed(cond segmentation.Condition) string {
	agg, ok := windowed[cond.Field.Name]
	if !ok {
		panic(fmt.Sprintf("chstore: no aggregate for windowed field %q", cond.Field.Name))
	}
	v := cond.Value
	var match string
	switch cond.Operator {
	case segmentation.Between:
		match = agg + " BETWEEN " + c.param("Float64", num(v.Range.Min)) + " AND " + c.param("Float64", num(v.Range.Max))
	case segmentation.Eq, segmentation.Gt, segmentation.Gte, segmentation.Lt, segmentation.Lte:
		match = agg + " " + comparisons[cond.Operator] + " " + c.param("Float64", num(v.Number))
	default:
		panic(fmt.Sprintf("chstore: operator %q has no windowed SQL pattern", cond.Operator))
	}
	sub := "SELECT customer_id FROM purchases_v(tenant = {tenant:UUID}) WHERE occurred_at >= " + c.since(*cond.Within) + " GROUP BY customer_id HAVING "
	if zeroMatches(cond.Operator, v) {
		return "customer_id NOT IN (" + sub + "NOT (" + match + "))"
	}
	return "customer_id IN (" + sub + match + ")"
}

// zeroMatches reports whether a total of 0 satisfies the comparison. Values are never negative.
func zeroMatches(op segmentation.Operator, v segmentation.Value) bool {
	switch op {
	case segmentation.Eq, segmentation.Gte:
		return v.Number == 0
	case segmentation.Lt:
		return v.Number > 0
	case segmentation.Lte:
		return true
	case segmentation.Between:
		return v.Range.Min == 0
	case segmentation.Gt, segmentation.Neq, segmentation.In, segmentation.NotIn, segmentation.WithinLast, segmentation.NotWithinLast, segmentation.IsNull, segmentation.IsNotNull:
		// gt: 0 is never above a value of zero or more; the others don't apply to totals.
	}
	return false
}

func (c *compiler) since(w segmentation.Window) string {
	return "{as_of:DateTime64(3, 'UTC')} - " + intervals[w.Unit] + "(" + c.param("UInt16", strconv.Itoa(w.Amount)) + ")"
}

// folded is col the way rule.Fold folds a value: trimmed, the Turkish dotted and dotless i as plain i,
// accents removed, lower case. "DÜZCE", "Duzce" and "düzce" all become "duzce". TestTextFolding checks
// that both sides agree.
func folded(col string) string {
	i := "replaceAll(replaceAll(replaceAll(trimBoth(" + col + "), 'İ', 'i'), 'I', 'i'), 'ı', 'i')"
	return `lowerUTF8(replaceRegexpAll(normalizeUTF8NFD(` + i + `), '\\p{Mn}', ''))`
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
