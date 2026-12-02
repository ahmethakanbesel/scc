# Segment rules

A segment is a JSON rule tree. Claude writes it from the brief, the marketer can edit it, the
segmentation service checks it against the catalog, and the ClickHouse adapter compiles it into a
parameterized query. LLM output never becomes SQL text.

## The catalog

The catalog in `internal/domain/segmentation/catalog.go` is the single source of truth. It feeds:

- the prompt (field list and descriptions),
- the JSON Schema the LLM output is checked against,
- rule checking,
- the SQL compiler,
- the rule editor in the UI (`GET /catalog`).

### Segment fields

| Field | Type | Operators | Notes |
|---|---|---|---|
| `city` | text | `eq`, `neq`, `in`, `not_in` | Any city, up to 60 characters; matched ignoring case and accents (DECISIONS.md, 40) |
| `language` | enum | `eq`, `in` | Enabled languages |
| `loyalty_tier` | enum | `eq`, `neq`, `in`, `not_in` | |
| `total_orders` | number | `eq`, `gt`, `gte`, `lt`, `lte`, `between` | Optional `within` window |
| `total_spent` | number | `gt`, `gte`, `lt`, `lte`, `between` | In TRY; optional `within` window |
| `last_cart_add_at` | timestamp | `within_last`, `not_within_last`, `is_null`, `is_not_null` | Relative windows only |
| `last_purchase_at` | timestamp | `within_last`, `not_within_last`, `is_null`, `is_not_null` | |
| `signup_at` | timestamp | `within_last`, `not_within_last` | |
| `cart_open` | bool | `eq` | Calculated: latest cart add is after latest purchase |

Feature values never go stale with time. "Last 30 days" is applied at query time against `as_of`.

### Message variables

Variables usable in content. Each has a source, a maximum length used for length checks, a sample value
and, where needed, a formatter that depends on the language.

| Variable | Source | Max length | Example (TR / EN) |
|---|---|---|---|
| `first_name` | customer | 20 | Ayşe |
| `last_name` | customer | 20 | Yılmaz |
| `city` | customer | 20 | İstanbul |
| `last_cart_product` | customer | 30 | Kablosuz Kulaklık |
| `last_cart_price` | customer | 16 | 1.299,90 TL / TRY 1,299.90 |
| `cart_item_count` | customer | 3 | 3 |
| `loyalty_tier` | customer | 10 | Gold |
| `discount` | campaign | 4 | %30 / 30% |
| `coupon_code` | campaign | 16 | SEPET30 |
| `expiry_date` | campaign | 12 | 7 Aralık / Dec 7 |
| `link` | system, per message | 21 | `https://s.demo/a1B2c3` |

Email address and phone number are never available in content. In Turkish content no suffix may be
attached to a placeholder (see [llm.md](llm.md#turkish-case-suffixes)).

## Rule format

```json
{
  "op": "and",
  "conditions": [
    { "field": "city", "operator": "eq", "value": "İstanbul" },
    { "field": "last_cart_add_at", "operator": "within_last", "value": { "amount": 30, "unit": "day" } },
    { "field": "cart_open", "operator": "eq", "value": true }
  ]
}
```

- A **group** has `op` (`and`, `or`, `not`) and `conditions`. `not` holds exactly one item.
- A **condition** has `field`, `operator` and `value`. `is_null` and `is_not_null` take no value.
- `within_last` and `not_within_last` take `{amount, unit}` with `unit` in `day`, `week`, `month`.
  `not_within_last` includes customers who never did it ("no purchase in the last 30 days" includes
  customers who never bought).
- `between` takes `{min, max}`, both inclusive; `in` and `not_in` take a list.
- The totals `total_orders` and `total_spent` take an optional `within: {amount, unit}` that counts
  only purchases in that recent window. Without it they count every purchase. "Spent 250 or more in
  the last month":
  `{ "field": "total_spent", "operator": "gte", "value": 250, "within": { "amount": 1, "unit": "month" } }`.
  A customer with no purchase in the window has a total of 0, so "spent less than 100 in the last
  week" includes customers who bought nothing. `within` on any other field is `within_not_allowed`.
- Limits (configurable): depth ≤ `RULE_MAX_DEPTH` (3), conditions ≤ `RULE_MAX_CONDITIONS` (20),
  values in `in` ≤ `RULE_MAX_IN_VALUES` (100), `amount` between 1 and 365.

The rule is part of the campaign plan. The plan format is described in [llm.md](llm.md).

## Checking

| Layer | Where | Checks |
|---|---|---|
| 1. Structure | api (`platform/llmjson`) | Valid JSON, matches the JSON Schema (types, required fields, no extra properties, numeric and length limits) |
| 2. Meaning | segmentation `POST /rules/validate` (`rule.Validate`) | Field exists; operator allowed for its type; value type fits; enum values matched ignoring case and Turkish accents with suggestions; text values trimmed, 1 to 60 characters; depth and size limits |
| 3. Business rules | api (`campaign`) | Channels allowed for the user; schedule in the future and within 90 days; at most `MAX_VARIANTS` variants with weights adding to 100; languages enabled |
| 4. Result | segmentation preview | Warning when reach is 0 or the whole customer base |

Errors carry a JSON path, a code and a message, for example
`/segment/conditions/1/operator: "contains" is not allowed for timestamp field "last_cart_add_at"`.
The same errors are sent back to the LLM on retry and highlighted in the rule editor.

## Compiling to ClickHouse SQL

The compiler lives in the ClickHouse adapter (`internal/repository/segmentation/compile.go`): SQL is a
storage detail. It walks the checked rule (`rule.Walk`) and produces SQL text plus parameters.

- Column names come only from the catalog, as constants in code.
- Each operator × type maps to a fixed SQL pattern.
- Values are always ClickHouse query parameters (`{p0:String}`), sent separately from the SQL text.
- `now()` is never used; `{as_of:DateTime64}` is a parameter, so a snapshot can be reproduced and tests
  are deterministic.
- Rule queries read the **parameterized views** `customer_features_v(tenant = {tenant:UUID})` and, for
  totals with `within`, `purchases_v(tenant = {tenant:UUID})`. The tenant comes from the request
  context, never from the rule; the views filter every table they read by it, and a query without the
  parameter doesn't run. The rule format has no way to name `tenant_id`.

The example rule above becomes:

```sql
SELECT count(),
       countIf(sms_consent AND phone != ''),
       countIf(email_consent AND email != '')
FROM customer_features_v(tenant = {tenant:UUID})
WHERE (<folded city> = {p0:String}
  AND last_cart_add_at >= {as_of:DateTime64(3, 'UTC')} - toIntervalDay({p1:UInt16})
  AND cart_open = {p2:Bool})
```

A total with `within` becomes a subquery over the tenant's purchases. "Spent 250 or more in the last
month":

```sql
customer_id IN (SELECT customer_id FROM purchases_v(tenant = {tenant:UUID})
                WHERE occurred_at >= {as_of:DateTime64(3, 'UTC')} - toIntervalMonth({p1:UInt16})
                GROUP BY customer_id HAVING sum(amount) >= {p0:Float64})
```

When a total of 0 satisfies the comparison (`lt`, `lte`, `eq 0`, …), customers with no purchase in
the window have no row in the subquery, so the condition is written as `customer_id NOT IN (… HAVING
NOT (…))` instead.

A text field is compared folded on both sides: the parameter is `rule.Fold(value)` (`istanbul`), and
`<folded city>` applies the same steps to the column: trim, `İ`/`I`/`ı` to `i`, `normalizeUTF8NFD`,
remove combining marks, `lowerUTF8`. An integration test checks that both sides agree.

Freezing a segment uses the same `WHERE` clause. The bitmap holds every matching customer; consent
and contact are read again for each page, so the sender can record why a member was skipped
(`no_consent`, `missing_contact`):

```sql
INSERT INTO snapshots (tenant_id, snapshot_id, channel, members)
SELECT {tenant:UUID}, {snapshot:UUID}, 'all', groupBitmapState(customer_id)
FROM customer_features_v(tenant = {tenant:UUID})
WHERE <compiled rule>
```

A rebuild first deletes the snapshot's earlier rows, so two builds never mix. Pages are read with
`bitmapSubsetLimit(…, after + 1, limit)`, ordered by customer id.

### Query limits

Rule queries run as `CLICKHOUSE_READONLY_USER`, which can only read the feature views. Each query sets
`max_execution_time`, `max_rows_to_read` and `max_memory_usage` from configuration. A rule that slipped
past checking still can't change data or exhaust the server.

## Tests

- **Table-driven tests for checking:** valid rules, every error code, injection attempts in values
  (`'; DROP TABLE …` stays a parameter), unknown fields and operators.
- **Expected-output tests for the compiler:** rule in, SQL and parameters out, compared with files in
  `chstore/testdata/golden/`.
- **Integration tests:** every operator × type combination run against a real ClickHouse
  (testcontainers).
- **Evaluation set:** briefs paired with expected plans in `test/eval/`.
