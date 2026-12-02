-- ClickHouse reads the intake topics itself (DECISIONS.md, 37). Each Kafka table feeds a view into the
-- real table; records that don't parse go to ingest_errors with their position instead of stopping the
-- consumer. Topic names match internal/segmentation/kafkastore.

-- +goose Up
CREATE TABLE IF NOT EXISTS ingest_errors
(
    at        DateTime64(3, 'UTC'),
    topic     LowCardinality(String),
    partition UInt64,
    offset    UInt64,
    error     String,
    raw       String
)
ENGINE = MergeTree
ORDER BY (topic, at)
TTL toDateTime(at) + INTERVAL 30 DAY;

CREATE TABLE IF NOT EXISTS events_queue
(
    tenant_id   UUID,
    event_id    UUID,
    customer_id UInt64,
    type        String,
    occurred_at DateTime64(3, 'UTC'),
    product     String,
    price       String,
    quantity    UInt16,
    properties  Map(String, String)
)
ENGINE = Kafka(scc_kafka, kafka_topic_list = 'scc.events', kafka_group_name = 'clickhouse.events',
               kafka_handle_error_mode = 'stream', kafka_flush_interval_ms = 500);

CREATE TABLE IF NOT EXISTS events_historical_queue AS events_queue
ENGINE = Kafka(scc_kafka, kafka_topic_list = 'scc.events.historical', kafka_group_name = 'clickhouse.events_historical',
               kafka_handle_error_mode = 'stream', kafka_flush_interval_ms = 2000);

CREATE TABLE IF NOT EXISTS consent_queue
(
    tenant_id   UUID,
    customer_id UInt64,
    channel     String,
    granted     Bool,
    source      String,
    changed_at  DateTime64(3, 'UTC')
)
ENGINE = Kafka(scc_kafka, kafka_topic_list = 'scc.consent', kafka_group_name = 'clickhouse.consent',
               kafka_handle_error_mode = 'stream', kafka_flush_interval_ms = 500);

CREATE MATERIALIZED VIEW IF NOT EXISTS events_queue_mv TO events AS
SELECT tenant_id, event_id, customer_id, type, occurred_at, product, toDecimal64OrZero(price, 2) AS price, quantity, properties
FROM events_queue WHERE length(_error) = 0;

CREATE MATERIALIZED VIEW IF NOT EXISTS events_historical_queue_mv TO events AS
SELECT tenant_id, event_id, customer_id, type, occurred_at, product, toDecimal64OrZero(price, 2) AS price, quantity, properties
FROM events_historical_queue WHERE length(_error) = 0;

CREATE MATERIALIZED VIEW IF NOT EXISTS consent_queue_mv TO consent AS
SELECT tenant_id, customer_id, channel, granted, source, changed_at
FROM consent_queue WHERE length(_error) = 0;

CREATE MATERIALIZED VIEW IF NOT EXISTS events_queue_errors_mv TO ingest_errors AS
SELECT now64(3) AS at, _topic AS topic, _partition AS partition, _offset AS offset, _error AS error, _raw_message AS raw
FROM events_queue WHERE length(_error) > 0;

CREATE MATERIALIZED VIEW IF NOT EXISTS events_historical_queue_errors_mv TO ingest_errors AS
SELECT now64(3) AS at, _topic AS topic, _partition AS partition, _offset AS offset, _error AS error, _raw_message AS raw
FROM events_historical_queue WHERE length(_error) > 0;

CREATE MATERIALIZED VIEW IF NOT EXISTS consent_queue_errors_mv TO ingest_errors AS
SELECT now64(3) AS at, _topic AS topic, _partition AS partition, _offset AS offset, _error AS error, _raw_message AS raw
FROM consent_queue WHERE length(_error) > 0;

-- +goose Down
DROP VIEW IF EXISTS consent_queue_errors_mv;
DROP VIEW IF EXISTS events_historical_queue_errors_mv;
DROP VIEW IF EXISTS events_queue_errors_mv;
DROP VIEW IF EXISTS consent_queue_mv;
DROP VIEW IF EXISTS events_historical_queue_mv;
DROP VIEW IF EXISTS events_queue_mv;
DROP TABLE IF EXISTS consent_queue;
DROP TABLE IF EXISTS events_historical_queue;
DROP TABLE IF EXISTS events_queue;
DROP TABLE IF EXISTS ingest_errors;
