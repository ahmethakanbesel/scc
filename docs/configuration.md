# Configuration

Every service is configured through environment variables with defaults, declared as struct tags on
each service's `Config` (`default`, `test`, `prod`, `required`, `desc`). `make config-docs` writes
`.env.example` from those structs and fails when this file misses a variable, so the two can't drift
from the code.

## How values are resolved

1. Defaults in code.
2. Defaults for the stage selected by `APP_ENV` (`dev`, `test`, `prod`).
3. Environment variables override both. A variable set to an empty value stays empty, which switches
   features such as `LLM_FALLBACKS` off.
4. The result is checked. **prod refuses to start** if a value marked *required* is missing or a mock is
   configured.

Conventions: durations use Go format (`200ms`, `5m`), rates are between 0 and 1, booleans are
`true`/`false`. Each process reads only its own variables; Compose sets different values for the same
name (for example `DATABASE_URL` for api and for sender).

Business settings that admins change at runtime (enabled languages, fallback language, system time zone,
quiet hours) are not environment variables. They live in the api database and are edited in the UI.

In the tables below, **Default** is the `dev` value; the **Stage** column lists only what changes.

## Shared by every Go service

| Variable | Default | Stage | Description |
|---|---|---|---|
| `APP_ENV` | `dev` | | `dev`, `test` or `prod` |
| `HTTP_ADDR` | `:8080` | | API port |
| `ADMIN_ADDR` | `:9090` | | `/metrics`, `/healthz`, `/readyz`, `/version` |
| `HTTP_READ_TIMEOUT` | `15s` | | |
| `HTTP_WRITE_TIMEOUT` | `30s` | | Switched off per request on live-update routes |
| `HTTP_IDLE_TIMEOUT` | `60s` | | |
| `SHUTDOWN_TIMEOUT` | `20s` | | Graceful shutdown |
| `LOG_LEVEL` | `debug` | test `warn`, prod `info` | |
| `LOG_FORMAT` | `text` | prod `json` | |
| `INTERNAL_AUTH_TOKEN` | `dev-internal-token` | prod **required** | Token our services send to each other |
| `RANDOM_SEED` | empty (random) | test `42` | Makes mocks, seed data and simulator repeatable |
| `HTTP_CLIENT_TIMEOUT` | `5s` | | Calls between our services |
| `HTTP_RETRY_MAX_ATTEMPTS` | `3` | test `2` | retry-go, calls between our services |
| `HTTP_RETRY_BASE_DELAY` | `200ms` | test `10ms` | |
| `HTTP_RETRY_MAX_DELAY` | `2s` | test `50ms` | |
| `RETRY_AFTER_MAX` | `15m` | test `1s` | Maximum wait accepted from a `Retry-After` header |
| `BREAKER_CONSECUTIVE_FAILURES` | `5` | | Opens the breaker |
| `BREAKER_FAILURE_RATIO` | `0.5` | | Opens the breaker on failure rate… |
| `BREAKER_MIN_REQUESTS` | `20` | | …once at least this many requests were made |
| `BREAKER_OPEN_TIMEOUT` | `30s` | test `500ms` | How long it stays open before testing again |
| `BREAKER_HALF_OPEN_REQUESTS` | `3` | | Test requests before it closes |
| `BREAKER_SHARED` | `true` | | Share breaker state through Valkey; `false` keeps it per process |
| `BREAKER_STATE_TTL` | `24h` | | Shared state expires after this |
| `BREAKER_LOCK_TTL` | `2s` | | Lock held while updating shared state |

## Infrastructure clients

| Variable | Default | Used by | Description |
|---|---|---|---|
| `DATABASE_URL` | `postgres://scc_app:scc@postgres:5432/<service>?sslmode=disable` | api, sender | Connects as `scc_app` (not the owner, no `BYPASSRLS`); prod **required** |
| `MIGRATE_DATABASE_URL` | `postgres://scc_owner:scc@postgres:5432/<service>?sslmode=disable` | api, sender | Used only by the `migrate` command; owns the tables; prod **required** |
| `DATABASE_MAX_CONNS` | `20` | api, sender | |
| `DATABASE_MIN_CONNS` | `2` | api, sender | |
| `VALKEY_URL` | `redis://valkey:6379/0` | api, sender, segmentation | |
| `CLICKHOUSE_ADDR` | `clickhouse:9000` | segmentation | |
| `CLICKHOUSE_DATABASE` | `scc` | segmentation | |
| `CLICKHOUSE_USER` / `CLICKHOUSE_PASSWORD` | `scc_writer` / `scc` | segmentation | Event intake and freezing segments |
| `CLICKHOUSE_READONLY_USER` / `CLICKHOUSE_READONLY_PASSWORD` | `scc_reader` / `scc` | segmentation | Rule queries |
| `CLICKHOUSE_MAX_EXECUTION_TIME` | `5s` | segmentation | Per-query limit |
| `CLICKHOUSE_MAX_ROWS_TO_READ` | `100000000` | segmentation | Per-query limit |
| `CLICKHOUSE_MAX_MEMORY_USAGE` | `1GB` | segmentation | Per-query limit |
| `CLICKHOUSE_ASYNC_INSERT` | `true` | segmentation | In direct mode, intake uses async inserts and waits for them to be stored |
| `INGEST_MODE` | `kafka` (test `direct`) | segmentation | `kafka`: intake appends to `scc.events`, `scc.events.historical` and `scc.consent` and ClickHouse consumes them; `direct`: intake writes to ClickHouse (DECISIONS.md, 37) |
| `KAFKA_BROKERS` | `kafka:9092` | segmentation | Comma-separated |
| `KAFKA_PARTITIONS` | `6` | segmentation | Partitions per topic when `migrate` creates them |
| `KAFKA_PRODUCE_TIMEOUT` | `5s` | segmentation | How long intake waits for the brokers before answering `retry` |

## api

| Variable | Default | Stage | Description |
|---|---|---|---|
| `PUBLIC_BASE_URL` | `http://localhost:8080` | | |
| `SESSION_SECRET` | generated at start | test fixed, prod **required** | |
| `SESSION_TTL` | `12h` | | |
| `COOKIE_SECURE` | `false` | prod `true` | |
| `SEGMENTATION_URL` | `http://segmentation:8080` | | |
| `SENDER_URL` | `http://sender:8080` | | |
| `LLM_PROVIDER` | `anthropic` | | Room for other providers |
| `ANTHROPIC_API_KEY` | empty | prod **required** | Read from `.env` |
| `ANTHROPIC_BASE_URL` | empty | a mock URL is refused in prod | Overrides the endpoint. When empty, a key means the real Claude API and no key means `MOCK_LLM_URL` |
| `MOCK_LLM_URL` | `http://mockllm:8080` | prod empty | Used only when `ANTHROPIC_API_KEY` and `ANTHROPIC_BASE_URL` are empty |
| `LLM_MODEL_PLAN` | `claude-sonnet-5-5` | | Model for plan extraction (DECISIONS.md, 35) |
| `LLM_MODEL_CONTENT` | `claude-sonnet-5-5` | | Model for content generation |
| `LLM_EFFORT_PLAN` | `medium` | | `low`, `medium`, `high` |
| `LLM_EFFORT_CONTENT` | `low` | | `low`, `medium`, `high` |
| `LLM_FALLBACKS` | `default` | | Server-side refusal fallback; empty turns it off |
| `LLM_MAX_TOKENS` | `16000` | | |
| `LLM_TIMEOUT` | `120s` | test `5s` | |
| `LLM_SDK_MAX_RETRIES` | `2` | test `0` | SDK retries (network, 429, 5xx) |
| `LLM_VALIDATION_MAX_RETRIES` | `2` | | Retries when output fails our checks |
| `LLM_MAX_CONCURRENCY` | `4` | | Content calls in parallel |
| `LLM_CALLS_RETENTION` | `720h` | | How long `llm_calls` rows are kept |
| `IDEMPOTENCY_TTL` | `24h` | | |
| `UNSUBSCRIBE_SIGNING_KEY` | `dev-unsubscribe-key` | prod **required** | HMAC key for unsubscribe links |
| `UNSUBSCRIBE_RATE_PER_MINUTE` | `30` | | Per IP |
| `MAX_VARIANTS` | `10` | | Also goes into the LLM schema |
| `OUTBOX_WORKERS` | `4` | | Launch handover jobs in parallel (DECISIONS.md, 39) |
| `OUTBOX_MAX_ATTEMPTS` | `25` | test `3` | Handover attempts before the campaign is marked as not handed over |
| `OUTBOX_BACKOFF_BASE` | `1s` | test `10ms` | |
| `OUTBOX_BACKOFF_MAX` | `5m` | test `100ms` | |

## sender

| Variable | Default | Stage | Description |
|---|---|---|---|
| `SEGMENTATION_URL` | `http://segmentation:8080` | | |
| `PROVIDER_URL` | `http://mockprovider:8080` | prod: a mock URL is refused | |
| `PROVIDER_API_KEY` | `dev-provider-key` | prod **required** | |
| `PROVIDER_TIMEOUT` | `10s` | test `500ms` | |
| `CALLBACK_SIGNING_KEY` | `dev-callback-key` | prod **required** | Verifies provider callback signatures |
| `CALLBACK_MAX_AGE` | `5m` | test `1m` | Older signatures are rejected |
| `CALLBACK_MAX_BODY_BYTES` | `65536` | | |
| `TRACKING_BASE_URL` | `https://s.demo` | | Short-link domain; fixed length, counts toward the 160 characters |
| `PUBLIC_BASE_URL` | `http://localhost:8080` | | Where email unsubscribe links point (the web app) |
| `UNSUBSCRIBE_SIGNING_KEY` | `dev-unsubscribe-key` | prod **required** | Signs email unsubscribe links; same value as the api's |
| `RATE_LIMIT_SMS_PER_SECOND` | `100` | | |
| `RATE_LIMIT_EMAIL_PER_SECOND` | `100` | | |
| `WORKERS_SMS` | `20` | | River workers, `delivery_sms` queue |
| `WORKERS_EMAIL` | `20` | | River workers, `delivery_email` queue |
| `WORKERS_CONTROL` | `5` | | Launch, freeze, snapshot polling, fan-out |
| `WORKERS_CALLBACKS` | `5` | | Stored provider events, unsubscribes |
| `WORKERS_MAINTENANCE` | `2` | | Stats, clean-up, stuck snapshots |
| `FEEDER_INTERVAL` | `200ms` | test `10ms` | How often the feeder fills the ready queue |
| `FEEDER_QUEUE_TARGET` | `200` | test `20` | Ready delivery jobs kept per channel (about 2 s at 100/s) |
| `FEEDER_QUANTUM` | `20` | test `5` | Messages admitted per tenant per turn |
| `SEND_MAX_ATTEMPTS` | `8` | test `3` | Attempts per message; 429, quiet-hours and breaker waits don't count |
| `SEND_BACKOFF_BASE` | `2s` | test `10ms` | |
| `SEND_BACKOFF_MAX` | `5m` | test `100ms` | |
| `SEND_DEADLINE` | `24h` | test `10s` | Total time limit per message |
| `CONSENT_RECHECK_AFTER` | `15m` | test `0s` | Recheck consent for messages that waited longer |
| `FANOUT_PAGE_SIZE` | `1000` | test `50` | |
| `SNAPSHOT_POLL_BASE` | `1s` | | |
| `SNAPSHOT_POLL_MAX` | `30s` | | |
| `SNAPSHOT_STALE_AFTER` | `10m` | test `2s` | A snapshot stuck in `running` is requested again |
| `JOB_MAX_ATTEMPTS` | `10` | | Default for other jobs |

## segmentation

| Variable | Default | Description |
|---|---|---|
| `PREVIEW_TIMEOUT` | `5s` | |
| `PREVIEW_CACHE_TTL` | `60s` | Cached by rule hash |
| `PREVIEW_SAMPLE_SIZE` | `10` | |
| `PREVIEW_MAX_CONCURRENCY` | `8` | |
| `SNAPSHOT_MAX_CONCURRENCY` | `2` | |
| `MEMBERS_PAGE_MAX` | `5000` | |
| `INGEST_MAX_BATCH` | `10000` | |
| `RULE_MAX_DEPTH` | `3` | Also goes into the LLM schema |
| `RULE_MAX_CONDITIONS` | `20` | Also goes into the LLM schema |
| `RULE_MAX_IN_VALUES` | `100` | Also goes into the LLM schema |
| `INGEST_MAX_BODY_BYTES` | `1048576` | Checked before and after decompression |
| `INGEST_MAX_PROPERTIES` | `50` | Per event |
| `INGEST_RATE_PER_SECOND` | `200` | Requests per ingest key |
| `INGEST_FUTURE_CLAMP` | `23h` | Timestamps further ahead are clamped to now |
| `INGEST_MAX_EVENT_AGE` | `8760h` | Older events are dropped |
| `INGEST_KEY_CACHE_TTL` | `60s` | How long a verified ingest key is cached |
| `API_URL` | `http://api:8080` | Where ingest keys are verified |

## mockprovider

| Variable | Default | test | Description |
|---|---|---|---|
| `MOCK_ERROR_RATE` | `0.05` | `0` | 5xx responses |
| `MOCK_RATE_LIMIT_RATE` | `0.03` | `0` | 429 responses |
| `MOCK_RETRY_AFTER` | `2s` | `10ms` | `Retry-After` on a 429 |
| `MOCK_TIMEOUT_RATE` | `0.01` | `0` | Replies slower than the client timeout |
| `MOCK_AUTH_FAILURE_RATE` | `0` | `0` | For the systemic-error demo |
| `MOCK_INVALID_RECIPIENT_RATE` | `0.01` | `0` | Permanent errors for one recipient |
| `MOCK_LATENCY_MIN` | `20ms` | `0` | |
| `MOCK_LATENCY_MAX` | `300ms` | `0` | |
| `MOCK_CALLBACK_URL` | `http://sender:8080/callbacks` | |
| `MOCK_CALLBACK_SIGNING_KEY` | `dev-callback-key` | | Must match the sender's `CALLBACK_SIGNING_KEY` | |
| `MOCK_DELIVERY_DELAY_MAX` | `10s` | `0` | |
| `MOCK_DELIVERED_RATE` | `0.95` | | |
| `MOCK_OPEN_RATE` | `0.30` | | |
| `MOCK_CLICK_RATE` | `0.05` | |
| `MOCK_SMS_STOP_RATE` | `0.005` | `0` | SMS recipients who reply with the opt-out keyword |
| `MOCK_VARIANT_SKEW` | `0.2` | `0` | Makes variants perform differently |

Tests that need a specific fault choose it with a request header instead of relying on random rates.

## mockllm, simulator, seed, web

| Variable | Default | Description |
|---|---|---|
| `MOCKLLM_TOKEN_DELAY` | `15ms` | Streaming speed (test `0`) |
| `MOCKLLM_DEFAULT_SCENARIO` | `valid` | `valid`, `invalid_json`, `schema_error`, `refusal`, `slow` |
| `SIM_ENABLED` | `true` | `false` in test and prod |
| `SIM_EVENTS_PER_SECOND` | `20` | |
| `SIM_BATCH_INTERVAL` | `500ms` | The simulator sends its events in one batch per interval |
| `SIM_OPTOUT_RATE` | `0.01` | |
| `SIM_TENANTS` | `acme-moda,beta-market` | Seeded tenants the simulator produces activity for |
| `SEED_CUSTOMERS` | `5000` | `make benchmark` raises it to 1M |
| `SEED_EVENTS_PER_CUSTOMER` | `20` | |
| `SEED_TENANTS` | `2` | Tenants seeded in dev and test (`acme-moda`, `beta-market`), each with its own customers, campaigns and users |
| `SEED_ADMIN_EMAIL` | `admin@example.com` | Seeded in dev and test only |
| `SEED_ADMIN_PASSWORD` | `admin` | Seeded in dev and test only |
| `SEED_API_DATABASE_URL` | `postgres://scc_owner:scc@postgres:5432/api?sslmode=disable` | Tenants and users are seeded as the table owner |
| `API_UPSTREAM` | `api:8080` | Caddy |
| `WEB_ADDR` | `:8080` | Caddy |

Infrastructure images (Postgres, ClickHouse, Valkey) use their own standard variables, set in
`docker-compose.yml`.
