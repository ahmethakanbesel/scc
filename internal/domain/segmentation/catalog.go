// The catalog is the single source of truth for what a segment rule can say and what content can
// personalize: fields, operators, enum values and message variables (docs/segment-rules.md). It feeds
// rule checking, the SQL compiler, the LLM schema and the rule editor.

package segmentation

import (
	"slices"
)

// Type is the type of a segment field.
type Type string

// Field types.
const (
	Enum      Type = "enum"
	Text      Type = "text"
	Number    Type = "number"
	Timestamp Type = "timestamp"
	Bool      Type = "bool"
)

// Operator compares a field with a value.
type Operator string

// Operators.
const (
	Eq            Operator = "eq"
	Neq           Operator = "neq"
	In            Operator = "in"
	NotIn         Operator = "not_in"
	Gt            Operator = "gt"
	Gte           Operator = "gte"
	Lt            Operator = "lt"
	Lte           Operator = "lte"
	Between       Operator = "between"
	WithinLast    Operator = "within_last"
	NotWithinLast Operator = "not_within_last"
	IsNull        Operator = "is_null"
	IsNotNull     Operator = "is_not_null"
)

// TakesNoValue reports whether the operator is used without a value.
func (o Operator) TakesNoValue() bool { return o == IsNull || o == IsNotNull }

// MaxTextLen is the longest value of a text field, in characters.
const MaxTextLen = 60

// Units of a relative time window.
var Units = []string{"day", "week", "month"}

// Field is a customer attribute a rule can filter on.
type Field struct {
	Name        string     `json:"name"`
	Type        Type       `json:"type"`
	Operators   []Operator `json:"operators"`
	Values      []string   `json:"values,omitempty"`
	Description string     `json:"description"`
	// Windowed fields are totals that a condition can limit to a recent window with "within" ("spent
	// 250 or more in the last month"). Without it they count everything.
	Windowed bool `json:"windowed,omitempty"`
}

// Allows reports whether op can be used with the field.
func (f Field) Allows(op Operator) bool { return slices.Contains(f.Operators, op) }

// Source says where a message variable's value comes from.
type Source string

// Variable sources.
const (
	FromCustomer Source = "customer"
	FromCampaign Source = "campaign"
	FromSystem   Source = "system"
)

// Variable is a placeholder usable in content. MaxLen is the longest value it can render to; length
// checks count it at that length.
type Variable struct {
	Name        string            `json:"name"`
	Source      Source            `json:"source"`
	MaxLen      int               `json:"max_len"`
	Examples    map[string]string `json:"examples"`
	Description string            `json:"description"`
}

// Limits bound the size of a rule. They also go into the LLM schema.
type Limits struct {
	MaxDepth      int `json:"max_depth"`
	MaxConditions int `json:"max_conditions"`
	MaxInValues   int `json:"max_in_values"`
	MaxAmount     int `json:"max_amount"`
}

// Catalog lists the fields and variables of one deployment.
type Catalog struct {
	fields    []Field
	variables []Variable
	limits    Limits
}

// Fields returns the segment fields in display order.
func (c *Catalog) Fields() []Field { return slices.Clone(c.fields) }

// Field returns the field called name.
func (c *Catalog) Field(name string) (Field, bool) {
	i := slices.IndexFunc(c.fields, func(f Field) bool { return f.Name == name })
	if i < 0 {
		return Field{}, false
	}
	return c.fields[i], true
}

// Variables returns the message variables in display order.
func (c *Catalog) Variables() []Variable { return slices.Clone(c.variables) }

// Variable returns the variable called name.
func (c *Catalog) Variable(name string) (Variable, bool) {
	i := slices.IndexFunc(c.variables, func(v Variable) bool { return v.Name == name })
	if i < 0 {
		return Variable{}, false
	}
	return c.variables[i], true
}

// Limits returns the rule size limits.
func (c *Catalog) Limits() Limits { return c.limits }

var (
	enumOps      = []Operator{Eq, Neq, In, NotIn}
	textOps      = []Operator{Eq, Neq, In, NotIn}
	numberOps    = []Operator{Eq, Gt, Gte, Lt, Lte, Between}
	moneyOps     = []Operator{Gt, Gte, Lt, Lte, Between}
	timestampOps = []Operator{WithinLast, NotWithinLast, IsNull, IsNotNull}
)

// LoyaltyTiers in the demo data set.
var LoyaltyTiers = []string{"bronze", "silver", "gold", "platinum"}

// New returns the catalog for the given limits and enabled content languages.
func New(limits Limits, languages []string) *Catalog {
	return &Catalog{
		limits: limits,
		fields: []Field{
			{Name: "city", Type: Text, Operators: textOps, Description: "City the customer lives in, any city; matched ignoring case and accents"},
			{Name: "language", Type: Enum, Operators: []Operator{Eq, In}, Values: slices.Clone(languages), Description: "Customer's preferred language"},
			{Name: "loyalty_tier", Type: Enum, Operators: enumOps, Values: LoyaltyTiers, Description: "Loyalty programme tier"},
			{Name: "total_orders", Type: Number, Operators: numberOps, Windowed: true, Description: "Number of purchases; ever, or with within only those in that recent window"},
			{Name: "total_spent", Type: Number, Operators: moneyOps, Windowed: true, Description: "Amount spent, in TRY; ever, or with within only in that recent window"},
			{Name: "last_cart_add_at", Type: Timestamp, Operators: timestampOps, Description: "When the customer last added a product to the cart"},
			{Name: "last_purchase_at", Type: Timestamp, Operators: timestampOps, Description: "When the customer last bought something"},
			{Name: "signup_at", Type: Timestamp, Operators: []Operator{WithinLast, NotWithinLast}, Description: "When the customer signed up"},
			{Name: "cart_open", Type: Bool, Operators: []Operator{Eq}, Description: "True when the latest cart add is after the latest purchase (items left in the cart)"},
		},
		variables: []Variable{
			{Name: "first_name", Source: FromCustomer, MaxLen: 20, Examples: ex("Ayşe", "Ayşe"), Description: "Customer's first name"},
			{Name: "last_name", Source: FromCustomer, MaxLen: 20, Examples: ex("Yılmaz", "Yılmaz"), Description: "Customer's last name"},
			{Name: "city", Source: FromCustomer, MaxLen: 20, Examples: ex("İstanbul", "Istanbul"), Description: "Customer's city"},
			{Name: "last_cart_product", Source: FromCustomer, MaxLen: 30, Examples: ex("Kablosuz Kulaklık", "Wireless Headphones"), Description: "Product last added to the cart"},
			{Name: "last_cart_price", Source: FromCustomer, MaxLen: 16, Examples: ex("1.299,90 TL", "TRY 1,299.90"), Description: "Price of that product, formatted for the language"},
			{Name: "cart_item_count", Source: FromCustomer, MaxLen: 3, Examples: ex("3", "3"), Description: "Quantity of the last cart add"},
			{Name: "loyalty_tier", Source: FromCustomer, MaxLen: 10, Examples: ex("Gold", "Gold"), Description: "Loyalty tier"},
			{Name: "discount", Source: FromCampaign, MaxLen: 4, Examples: ex("%30", "30%"), Description: "Campaign discount, formatted for the language"},
			{Name: "coupon_code", Source: FromCampaign, MaxLen: 16, Examples: ex("SEPET30", "SEPET30"), Description: "Campaign coupon code"},
			{Name: "expiry_date", Source: FromCampaign, MaxLen: 12, Examples: ex("7 Aralık", "Dec 7"), Description: "Offer end date, formatted for the language"},
			{Name: "link", Source: FromSystem, MaxLen: 21, Examples: ex("https://s.demo/a1B2c3", "https://s.demo/a1B2c3"), Description: "Tracked short link, one per message"},
		},
	}
}

func ex(tr, en string) map[string]string { return map[string]string{"tr": tr, "en": en} }
