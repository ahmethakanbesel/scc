-- Customer data (DECISIONS.md, 3 and 4). ClickHouse DDL isn't transactional, so every statement is
-- written to be safe to run again after a partial failure. tenant_id leads every sort key; every read goes through the
-- parameterized view customer_features_v(tenant = …), so a query without a tenant can't be written.

-- +goose Up
CREATE TABLE IF NOT EXISTS customers
(
    tenant_id    UUID,
    customer_id  UInt64,
    first_name   String,
    last_name    String,
    email        String,
    phone        String,
    city         LowCardinality(String),
    language     LowCardinality(String),
    timezone     LowCardinality(String),
    loyalty_tier LowCardinality(String),
    signup_at    DateTime64(3, 'UTC'),
    updated_at   DateTime64(3, 'UTC')
)
ENGINE = ReplacingMergeTree(updated_at)
ORDER BY (tenant_id, customer_id);

-- Repeated event_ids collapse on merge; features below are safe to repeat until then.
CREATE TABLE IF NOT EXISTS events
(
    tenant_id   UUID,
    event_id    UUID,
    customer_id UInt64,
    type        LowCardinality(String),
    occurred_at DateTime64(3, 'UTC'),
    received_at DateTime64(3, 'UTC') DEFAULT now64(3),
    product     String,
    price       Decimal(12, 2),
    quantity    UInt16,
    properties  Map(String, String)
)
ENGINE = ReplacingMergeTree
PARTITION BY toYYYYMM(occurred_at)
ORDER BY (tenant_id, customer_id, event_id);

-- One row per purchase event, read with FINAL so a repeated event_id counts once.
CREATE TABLE IF NOT EXISTS purchases
(
    tenant_id   UUID,
    customer_id UInt64,
    event_id    UUID,
    amount      Decimal(18, 2),
    occurred_at DateTime64(3, 'UTC')
)
ENGINE = ReplacingMergeTree
ORDER BY (tenant_id, customer_id, event_id);

CREATE MATERIALIZED VIEW IF NOT EXISTS purchases_mv TO purchases AS
SELECT tenant_id, customer_id, event_id, toDecimal128(price, 2) * quantity AS amount, occurred_at
FROM events
WHERE type = 'purchase';

-- Only aggregates that give the same answer when an event arrives twice.
CREATE TABLE IF NOT EXISTS customer_features
(
    tenant_id         UUID,
    customer_id       UInt64,
    last_cart_add_at  AggregateFunction(max, DateTime64(3, 'UTC')),
    last_purchase_at  AggregateFunction(max, DateTime64(3, 'UTC')),
    last_cart_product AggregateFunction(argMax, String, DateTime64(3, 'UTC')),
    last_cart_price   AggregateFunction(argMax, Decimal(12, 2), DateTime64(3, 'UTC')),
    last_cart_items   AggregateFunction(argMax, UInt16, DateTime64(3, 'UTC'))
)
ENGINE = AggregatingMergeTree
ORDER BY (tenant_id, customer_id);

CREATE MATERIALIZED VIEW IF NOT EXISTS customer_features_mv TO customer_features AS
SELECT
    tenant_id,
    customer_id,
    maxStateIf(occurred_at, type = 'cart_add')                 AS last_cart_add_at,
    maxStateIf(occurred_at, type = 'purchase')                 AS last_purchase_at,
    argMaxStateIf(product, occurred_at, type = 'cart_add')     AS last_cart_product,
    argMaxStateIf(price, occurred_at, type = 'cart_add')       AS last_cart_price,
    argMaxStateIf(quantity, occurred_at, type = 'cart_add')    AS last_cart_items
FROM events
WHERE type IN ('cart_add', 'purchase')
GROUP BY tenant_id, customer_id;

-- Latest consent per customer and channel. No row means no consent.
CREATE TABLE IF NOT EXISTS consent
(
    tenant_id   UUID,
    customer_id UInt64,
    channel     LowCardinality(String),
    granted     Bool,
    source      LowCardinality(String),
    changed_at  DateTime64(3, 'UTC')
)
ENGINE = ReplacingMergeTree(changed_at)
ORDER BY (tenant_id, customer_id, channel);

-- The only thing rule queries read. The tenant is a required parameter.
CREATE VIEW IF NOT EXISTS customer_features_v AS
SELECT
    c.tenant_id                                   AS tenant_id,
    c.customer_id                                 AS customer_id,
    c.first_name                                  AS first_name,
    c.last_name                                   AS last_name,
    c.email                                       AS email,
    c.phone                                       AS phone,
    c.city                                        AS city,
    c.language                                    AS language,
    c.timezone                                    AS timezone,
    c.loyalty_tier                                AS loyalty_tier,
    c.signup_at                                   AS signup_at,
    f.last_cart_add_at                            AS last_cart_add_at,
    f.last_purchase_at                            AS last_purchase_at,
    f.last_cart_product                           AS last_cart_product,
    f.last_cart_price                             AS last_cart_price,
    f.last_cart_items                             AS cart_item_count,
    f.last_cart_add_at IS NOT NULL
        AND (f.last_purchase_at IS NULL OR f.last_cart_add_at > f.last_purchase_at) AS cart_open,
    ifNull(p.total_orders, 0)                     AS total_orders,
    ifNull(p.total_spent, 0)                      AS total_spent,
    ifNull(s.sms, false)                          AS sms_consent,
    ifNull(s.email, false)                        AS email_consent
FROM
(
    SELECT * FROM customers FINAL WHERE tenant_id = {tenant:UUID}
) AS c
LEFT JOIN
(
    SELECT
        customer_id,
        nullIf(maxMerge(last_cart_add_at), toDateTime64(0, 3, 'UTC')) AS last_cart_add_at,
        nullIf(maxMerge(last_purchase_at), toDateTime64(0, 3, 'UTC')) AS last_purchase_at,
        argMaxMerge(last_cart_product)                                 AS last_cart_product,
        argMaxMerge(last_cart_price)                                   AS last_cart_price,
        argMaxMerge(last_cart_items)                                   AS last_cart_items
    FROM customer_features
    WHERE tenant_id = {tenant:UUID}
    GROUP BY customer_id
) AS f ON f.customer_id = c.customer_id
LEFT JOIN
(
    SELECT customer_id, count() AS total_orders, sum(amount) AS total_spent
    FROM purchases FINAL
    WHERE tenant_id = {tenant:UUID}
    GROUP BY customer_id
) AS p ON p.customer_id = c.customer_id
LEFT JOIN
(
    SELECT
        customer_id,
        argMaxIf(granted, changed_at, channel = 'sms')   AS sms,
        argMaxIf(granted, changed_at, channel = 'email') AS email
    FROM consent
    WHERE tenant_id = {tenant:UUID}
    GROUP BY customer_id
) AS s ON s.customer_id = c.customer_id
SETTINGS join_use_nulls = 1;

-- Frozen segments: one Roaring bitmap per snapshot and channel (DECISIONS.md, 5).
CREATE TABLE IF NOT EXISTS snapshots
(
    tenant_id   UUID,
    snapshot_id UUID,
    channel     LowCardinality(String),
    members     AggregateFunction(groupBitmap, UInt64)
)
ENGINE = AggregatingMergeTree
ORDER BY (tenant_id, snapshot_id, channel);

CREATE TABLE IF NOT EXISTS snapshot_status
(
    tenant_id    UUID,
    snapshot_id  UUID,
    rule         String,
    as_of        DateTime64(3, 'UTC'),
    status       LowCardinality(String),
    error        String,
    members_sms  UInt64,
    members_email UInt64,
    updated_at   DateTime64(3, 'UTC')
)
ENGINE = ReplacingMergeTree(updated_at)
ORDER BY (tenant_id, snapshot_id);

-- +goose Down
DROP TABLE IF EXISTS snapshot_status;
DROP TABLE IF EXISTS snapshots;
DROP VIEW IF EXISTS customer_features_v;
DROP TABLE IF EXISTS consent;
DROP VIEW IF EXISTS customer_features_mv;
DROP TABLE IF EXISTS customer_features;
DROP VIEW IF EXISTS purchases_mv;
DROP TABLE IF EXISTS purchases;
DROP TABLE IF EXISTS events;
DROP TABLE IF EXISTS customers;
