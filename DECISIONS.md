# Decisions

Important technical decisions, the alternatives we considered, and why we chose what we did.
Each entry has the same shape: **Decision**, **Why**, **Alternatives**, **Consequences**.

Index:

1. [Go for the backend](#1-go-for-the-backend)
2. [Three services plus mocks](#2-three-services-plus-mocks)
3. [ClickHouse owns all customer data, Postgres owns campaigns and messages](#3-clickhouse-owns-all-customer-data-postgres-owns-campaigns-and-messages)
4. [Segments are evaluated on demand](#4-segments-are-evaluated-on-demand)
5. [Frozen segments are Roaring bitmaps; UUIDv7 everywhere else](#5-frozen-segments-are-roaring-bitmaps-uuidv7-everywhere-else)
6. [A rule format, never LLM-written SQL](#6-a-rule-format-never-llm-written-sql)
7. [LLM output: schema in the prompt, checked in Go](#7-llm-output-schema-in-the-prompt-checked-in-go)
8. [Prompts are versioned files; every call is logged](#8-prompts-are-versioned-files-every-call-is-logged)
9. [Our own LLM provider interface](#9-our-own-llm-provider-interface)
10. [The brief becomes a whole campaign plan](#10-the-brief-becomes-a-whole-campaign-plan)
11. [Personalization with a small part of Liquid](#11-personalization-with-a-small-part-of-liquid)
12. [Freezing and fan-out: the sender pulls pages; idempotency instead of a distributed transaction](#12-freezing-and-fan-out-the-sender-pulls-pages-idempotency-instead-of-a-distributed-transaction)
13. [No queue inside segmentation](#13-no-queue-inside-segmentation)
14. [River behind our own job interface](#14-river-behind-our-own-job-interface)
15. [Retries: error classes, backoff, Retry-After, two layers](#15-retries-error-classes-backoff-retry-after-two-layers)
16. [Circuit breakers](#16-circuit-breakers)
17. [Idempotency keys and optimistic locking](#17-idempotency-keys-and-optimistic-locking)
18. [Rate limiting in Valkey](#18-rate-limiting-in-valkey)
19. [Live updates with server-sent events](#19-live-updates-with-server-sent-events)
20. [Quiet hours in the recipient's time zone](#20-quiet-hours-in-the-recipients-time-zone)
21. [Session cookies and permission-based RBAC](#21-session-cookies-and-permission-based-rbac)
22. [OpenAPI first, no HTTP framework](#22-openapi-first-no-http-framework)
23. [Package layout: by domain concept, adapters at the edges](#23-package-layout-by-domain-concept-adapters-at-the-edges)
24. [pgx without an ORM; goose migrations next to their store](#24-pgx-without-an-orm-goose-migrations-next-to-their-store)
25. [Frontend: Vue, Nuxt UI, Bun](#25-frontend-vue-nuxt-ui-bun)
26. [Images: distroless, Caddy, versioned by commit](#26-images-distroless-caddy-versioned-by-commit)
27. [Configuration from environment variables with stage defaults](#27-configuration-from-environment-variables-with-stage-defaults)
28. [No customer data is sent to the LLM](#28-no-customer-data-is-sent-to-the-llm)
29. [Metrics exposed, not collected](#29-metrics-exposed-not-collected)
30. [How SMS length is counted](#30-how-sms-length-is-counted)
31. [Commit conventions](#31-commit-conventions)
32. [Tenant-ready: shared tables, tenant in the URL, Postgres row-level security](#32-tenant-ready-shared-tables-tenant-in-the-url-postgres-row-level-security)
33. [Internationalized frontend; the API speaks in codes](#33-internationalized-frontend-the-api-speaks-in-codes)
34. [Incoming endpoints: authenticated, bounded, idempotent](#34-incoming-endpoints-authenticated-bounded-idempotent)
35. [Claude Sonnet 5.5 for both calls, set per call](#35-claude-sonnet-55-for-both-calls-set-per-call)
36. [Deliveries are admitted round robin across tenants](#36-deliveries-are-admitted-round-robin-across-tenants)
37. [Event intake goes through Kafka](#37-event-intake-goes-through-kafka)
38. [Changes in plain language are proposals the marketer accepts](#38-changes-in-plain-language-are-proposals-the-marketer-accepts)
39. [Launch hands over to the sender through an outbox](#39-launch-hands-over-to-the-sender-through-an-outbox)
40. [City is free text, matched ignoring case and accents](#40-city-is-free-text-matched-ignoring-case-and-accents)
41. [Channel fallback: one message per customer on the first channel that can reach them](#41-channel-fallback-one-message-per-customer-on-the-first-channel-that-can-reach-them)
42. [Layer-first layout with shared area names](#42-layer-first-layout-with-shared-area-names)

- [Working with AI: process and human decisions](#working-with-ai-process-and-human-decisions)

---

## 1. Go for the backend

**Decision.** The backend is written in Go 1.27.

**Why.** The hard parts of this system are concurrent: workers, a shared rate limiter, retries,
streaming LLM output and live updates. Go handles these with little ceremony, builds single static
binaries that fit in distroless images, and has official SDKs for Claude and ClickHouse.

**Alternatives.** PHP with Laravel (queues and Horizon out of the box, but long-running workers,
streaming and a shared rate limiter take more effort).

**Consequences.** One Go module for all services. Service boundaries are enforced by a lint rule
rather than by separate modules (see 23).

## 2. Three services plus mocks

**Decision.** `api` (the only service the browser talks to), `sender` (dispatch, fan-out, delivery,
tracking) and `segmentation` (customer data, event intake, segment queries). Supporting processes:
`mockprovider`, `mockllm`, `simulator`, a one-shot `seed`, and `web` (Caddy serving the Vue app).

**Why.**
- **sender** behaves differently from the API: long-running workers, rate limits and retries, and it
  scales with send volume. A failure there must not take the API down.
- **segmentation** has its own data store and its own workload: analytical scans over many events
  (see 3). It is a separate write path for events that grows with traffic, not with campaigns.
- Everything else stays inside `api` as modules. More services would add network hops and contracts
  without isolating anything.

**Alternatives.** A modular monolith with one worker process (simpler, but customer analytics and
campaign transactions would share one database). Finer splits (for example a separate ingestion
service) were rejected as complexity without benefit at this size.

**Consequences.** Services talk over HTTP using OpenAPI contracts. No message broker between services:
durability comes from idempotent calls and retries owned by the caller (12, 13).

## 3. ClickHouse owns all customer data, Postgres owns campaigns and messages

**Decision.** Everything about customers lives in ClickHouse, owned by `segmentation`: profiles, events,
the per-customer feature table and consent. `api` and `sender` each have their own Postgres database
on one Postgres server.

**Why.** Segmentation is analytical: scans and aggregations over events. ClickHouse is built for that,
and it keeps segment queries away from the database that campaigns and message sending depend on.
Campaigns and messages need transactions and row updates, which is Postgres's strength.

**Alternatives.**
- **Postgres only.** Simpler and enough for the seed size (a few thousand customers). We designed for the
  scale the product runs at (millions of customers and many events per customer).
- **Consent in Postgres.** Exact at send time, but it splits customer data across two stores and two
  write paths.

**Consequences.**
- **Consent is eventually consistent.** A consent change takes effect once stored in ClickHouse, not in
  the same transaction. We check consent when members are read and again for messages that waited longer
  than `CONSENT_RECHECK_AFTER` (quiet hours can hold messages for hours).
- **No consent row means no consent.** Marketing messages need prior consent (Turkish law 6563,
  enforced through İYS), so a customer without a consent row for a channel is never messaged on it.
- **Opt-outs apply at once.** Unsubscribing must not wait for ClickHouse. Email unsubscribe links are
  HMAC-signed (tenant, customer, channel, campaign) and handled by a public api endpoint; SMS opt-out
  keywords arrive through the provider callback. Both write a row to the sender's `suppressions` table,
  checked before every provider call, and send a consent event to segmentation so future segments
  exclude the customer. Emails carry `List-Unsubscribe` and `List-Unsubscribe-Post` (one-click,
  RFC 8058) headers.
- Contact details are copied into the sender's message rows, so message history keeps the address a
  message actually went to.
- One more stateful service to run, seed and test.
- **Event intake goes through Kafka** (37): intake checks events and appends them to a topic, and
  ClickHouse consumes the topic in batches. Without Kafka (`INGEST_MODE=direct`), intake writes with
  ClickHouse async inserts (`async_insert=1`, `wait_for_async_insert=1`).

## 4. Segments are evaluated on demand

**Decision.** A segment is never stored as a list of members until a send starts. Only the rule is
stored. The reach preview runs a live query; the member list is frozen once when sending starts.

**Why.** Every campaign starts from a new brief, so every rule is new. A periodic refresh can't
precompute a segment nobody has written yet, so the first preview would be a live query anyway.
Refreshes also make counts stale.

**Protections against heavy queries:**
- Queries read the **per-customer feature table** (one row per customer), not raw events, so their cost
  grows with customers, not events.
- The feature table only holds values that don't go stale with time (`last_cart_add_at`, not
  `orders_30d`). Windows such as "last 30 days" are applied at query time. No refresh job is needed.
- A read-only ClickHouse user with per-query limits (`max_execution_time`, `max_rows_to_read`,
  `max_memory_usage`), a limit on concurrent previews, and a short cache by rule hash.

**Alternatives.** Periodic refresh (rejected: doesn't serve new rules, adds staleness). A hybrid with
saved segments refreshed periodically (future work, useful for recurring campaigns).

**Duplicate events.** A materialized view sees every insert before ReplacingMergeTree removes
duplicates, so the feature table only holds aggregates that a repeated event can't change (`maxState`,
`argMaxState`). Counts and sums (`total_orders`, `total_spent`) are read from a per-purchase table
with `FINAL`, where a repeated `event_id` collapses to one row. This also makes Kafka's at-least-once
delivery harmless (37). Found while comparing with Dittofeed, which counts with `uniqState`
(docs/research/dittofeed-comparison.md).

**Windowed totals.** "Spent 250 or more in the last month" can't come from a stored value without going
stale, so `total_orders` and `total_spent` take an optional `within` window that is applied at query
time: the condition becomes a `customer_id IN (…)` subquery that sums the tenant's purchases since
`as_of` minus the window, through the parameterized view `purchases_v(tenant = …)`. These conditions
read per-purchase rows, so their cost grows with purchases, as the all-time totals already did; the
reader's per-query limits still bound them. *Alternatives:* fixed fields such as `spent_30d` (rejected:
only some windows, and they go stale without a refresh job); per-customer daily rollups (later, if
preview p95 for windowed rules goes above about 1 second).

**Consequences.** Rule fields are limited to what the feature table and the purchases view hold; the
same list is the allowed field list for the LLM. If preview p95 goes above about 1 second, saved segments and precomputation are
the next step.

## 5. Frozen segments are Roaring bitmaps; UUIDv7 everywhere else

**Decision.** A frozen segment is stored in ClickHouse as a Roaring bitmap of customer ids
(`groupBitmapState`), read in pages with `bitmapSubsetLimit`. Customer ids are therefore numeric
(`UInt64`) and come from the data source (in real life the client's customer id; here the seed and the
simulator). Every id we create ourselves is a **UUIDv7**, generated in Go.

**Why.** Bitmaps are compact, and paging and set operations on them are cheap. They only hold integers.
UUIDv7 ids sort roughly by creation time, which keeps index inserts local, and generating them in Go
gives us an id before inserting (needed for idempotency keys and job payloads).

**Alternatives.** A sorted `(snapshot_id, customer_id)` table with UUID customer ids (simpler, larger).
Hashing UUIDs to 64-bit numbers (collision risk).

**Consequences.** The event intake API requires a numeric `customer_id`. A UUIDv7 reveals when it was
created; acceptable for our ids.

## 6. A rule format, never LLM-written SQL

**Decision.** Claude produces a JSON rule tree (`and`/`or`/`not` groups, conditions on catalog fields).
The rule is checked against the catalog and compiled to **parameterized** ClickHouse SQL by the storage
adapter. See [docs/segment-rules.md](docs/segment-rules.md).

**Why.** The case forbids running LLM output as SQL. A small rule format is easy to check, easy for the
LLM to get right, readable in the UI, and editable by hand.

**Alternatives.** Letting the LLM write SQL and checking it with a parser (hard to make safe, impossible
to edit for marketers).

**Consequences.** Column names come only from the catalog, operators map to fixed SQL patterns, and
values are always query parameters. Common marketing ideas (an abandoned cart) become calculated fields
(`cart_open`) instead of field-to-field comparisons. The compiler lives in the ClickHouse adapter, since
SQL is a storage detail.

## 7. LLM output: schema in the prompt, checked in Go

**Decision.** We don't use Claude's structured outputs. The prompt contains our JSON Schema; the reply
is checked in Go: extract, parse, JSON Schema (`santhosh-tekuri/jsonschema`), decode, domain checks.
Failures are sent back to Claude with their JSON paths, up to `LLM_VALIDATION_MAX_RETRIES` times.

**Why.** It works with any LLM provider, keeps the full JSON Schema available (recursion, numeric and
length limits), and keeps the mock simple. Checking stays in our code either way, because no schema can
check meaning (a schedule in the past, permissions, a segment that matches nobody).

**Alternatives.** Structured outputs (`output_config.format`): constrained decoding guarantees the
shape, but ties us to one provider and doesn't support recursive schemas or numeric/length limits.

**Consequences.** More invalid replies are possible than with constrained decoding. We measure the
valid-output rate per prompt (`scc_llm_requests_total{outcome}`, the evaluation set) and can revisit.

## 8. Prompts are versioned files; every call is logged

**Decision.** Prompts live in `prompts/<id>/v<n>/` and are built into the binary. The plan schema is
generated from the catalog at startup. Every LLM call is written to `llm_calls`: prompt id, version and
template hash, schema hash, model, effort, input variables, raw and parsed output, check result, retry
count, tokens, latency, campaign id.

**Why.** A prompt, its schema and its checks change together, like code. The log makes results
reproducible and explains why a campaign targeted whom it did. CI fails if a template's hash changes
without a version bump.

**Alternatives.** Prompts in the database (useful when non-engineers edit them at runtime; needs an
editor, history and audit we don't need).

**Consequences.** The marketer's brief is never put in the system prompt; it goes in the user message
inside tags and is treated as data. The system prompt stays the same between calls so it can be cached.

## 9. Our own LLM provider interface

**Decision.** The composer depends on a small `LLM` interface (generate, stream). The Anthropic adapter
uses the official Go SDK. The mock LLM imitates the Messages API, so it is reached through the same
adapter. Which endpoint it calls follows from `.env`: `ANTHROPIC_BASE_URL` when set, otherwise the real
API when `ANTHROPIC_API_KEY` is set and the mock LLM (`MOCK_LLM_URL`) when it isn't. Setting only the key
is enough to switch, as the case asks. A recording wrapper writes `llm_calls` and metrics for any provider.

**Why.** Anthropic's OpenAI-compatible endpoint is meant for trying Claude out and doesn't expose all
features. Our own interface keeps provider-specific features (caching, effort, refusals) inside the
adapter and makes switching providers a new adapter.

**Consequences.** The SDK handles network-level retries; our composer loop only retries invalid output
(see 15).

## 10. The brief becomes a whole campaign plan

**Decision.** Claude extracts one plan from the brief: segment, channels, schedule, variants, tone and
campaign variables. The marketer sees and edits every field.

**Why.** It matches the product idea (the marketer says what they want, Claude proposes, a human
decides) and gives one consistent flow.

**Consequences.** Claude is given the current time and time zone. A brief without A/B wording gets one
variant. `assumptions` and `unsupported` are always shown.

## 11. Personalization with a small part of Liquid

**Decision.** `{{ variable }}` and `{{ variable | default: "…" }}`, variables from the catalog only,
no loops or conditions. Implemented once in `internal/personalize` and used by `api` (length checks) and
`sender` (rendering).

**Why.** Liquid is the de facto standard in marketing tools. Loops and conditions would make message
length unpredictable and add risk.

**Consequences.** Every variable has a maximum length; longer values are cut at a word boundary. Length
limits are checked with every variable at its maximum.

**Turkish case suffixes.** A suffix written after a placeholder (`{{ city }}'da`, `{{ first_name }}'e`)
is right for some customers and wrong for others (İstanbul'da but İzmir'de), because Turkish suffixes
follow vowel harmony, buffer letters and consonant hardening. Content may therefore **never attach a
suffix to a placeholder**: the prompt tells Claude to phrase around placeholders
("{{ first_name }}, sepetin seni bekliyor"), and the validator rejects Turkish content in which a
placeholder is directly followed by an apostrophe or a letter. This never produces wrong Turkish, at
the cost of slightly less natural sentences.

*Alternatives:* suffix filters (`{{ city | locative }}`) with hand-written forms for the closed city
list and rules for names (natural Turkish, but edge cases with foreign names, and impossible for
product names and numbers); generating a message per recipient with the LLM (rejected: it would send
customer data to the LLM). Suffix filters are future work.

## 12. Freezing and fan-out: the sender pulls pages; idempotency instead of a distributed transaction

**Decision.** When a send starts, the sender asks segmentation to freeze the segment (idempotent by
campaign id, with a fixed `as_of`). It then reads members page by page, ordered by customer id, and in
one Postgres transaction per page inserts message rows (`ON CONFLICT DO NOTHING` on
`(campaign, customer, channel)`), marks the tenant as having work, and saves its cursor. Delivery jobs
are created later, round robin across tenants (36).

**Why.** Freezing and fan-out cross two services, so they can't be one transaction. Idempotency makes
every step safe to repeat: a crash means re-reading the same page, and the unique key turns repeats into
no-ops. Pulling lets the sender control the pace (pausing is free) and keeps segmentation unaware of
sending.

**Alternatives.** Segmentation pushing members to a queue (needs back-pressure and delivery state in the
wrong service). A distributed transaction (complex, fragile).

**Consequences.** Content is filled in at fan-out and stored, so retries send identical text. Paging runs
alongside sending; workers start with the first page.

## 13. No queue inside segmentation

**Decision.** Freezing a segment is one `INSERT … SELECT` that ClickHouse runs. Segmentation runs it in a
tracked goroutine and records a status row. The **sender's River job** owns the work: it polls the
status with backoff and requests the snapshot again if it is missing or stuck.

**Why.** A queue in segmentation (Redis-based) could lose jobs and would protect nothing. The caller that
already holds the work durably retries, and the work is idempotent (`as_of` is fixed, so a re-run gives
the same members).

**Consequences.** Valkey holds nothing we can't afford to lose: rate limiter state, circuit breaker
state (processes fall back to local breakers), live-update messages, preview cache.

## 14. River behind our own job interface

**Decision.** The sender uses River (a Postgres-backed job queue) through a narrow interface in
`internal/platform/jobs`: enqueue inside a transaction, typed handlers, snooze, retry options, periodic
jobs.

**Why.** River creates jobs in the same transaction as message rows, so we need no separate outbox. The
interface keeps River replaceable by our own `SELECT … FOR UPDATE SKIP LOCKED` queue if time allows.

**Consequences.** One shared contract test suite runs against every implementation. River is pre-1.0, so
its version is pinned exactly.

## 15. Retries: error classes, backoff, Retry-After, two layers

**Decision.**
- Errors are classified as **temporary** (408, 429, 5xx, timeouts, connection errors), **permanent for
  one recipient** (invalid number, rejected mailbox) or **systemic** (401/403, invalid sender account).
  Only temporary errors are retried.
- Delays are exponential with full random spread and a cap. `Retry-After` (seconds or HTTP date) is
  honoured up to `RETRY_AFTER_MAX`.
- **Two layers, never stacked:** short retries inside one call between our services use `avast/retry-go`;
  message sending is retried at the job level in River, so retries survive restarts and respect rate
  limits and quiet hours.
- Waiting for a 429, quiet hours or an open breaker does **not** use up attempts. A total deadline per
  message (`SEND_DEADLINE`) bounds it instead. It counts from `queued_at`: when the message was
  created, or when a marketer last retried it by hand.
- All limits are configurable through environment variables.

**Why.** Retrying permanent errors wastes capacity; retrying systemic ones fails thousands of messages
one by one. Random spread avoids every failed message retrying at the same moment.

**Consequences.** The Anthropic SDK retries network errors and 429/5xx itself; our composer only retries
invalid output.

## 16. Circuit breakers

**Decision.** `sony/gobreaker` per provider and channel, and one for the Claude API. A breaker opens on
consecutive failures or a high failure rate and lets a few test requests through before closing.

**Why.** When the provider is down, hammering it helps nobody. While a breaker is open, jobs are
postponed without using up attempts. When the LLM breaker is open, the composer fails fast and the
marketer can write content by hand.

**Shared state in Valkey.** Every sender process runs a local `gobreaker` breaker per channel and
shares its state through Valkey, so one process noticing an outage stops all of them:
- When a local breaker opens, it writes `scc:breaker:{channel}:open_until` (expiring after
  `BREAKER_OPEN_TIMEOUT`). Every process reads it (cached for 250 ms) before calling the provider and
  postpones the message while it is set.
- In half-open state a process must take `scc:breaker:{channel}:probe` (`SET NX`) before sending a test
  request, so only one process tests the provider at a time.
- If Valkey is unavailable, each process keeps working with its own breaker; losing the shared state
  only resets breakers to closed.
- Admins can force a breaker open (for example during a provider incident) or closed
  (`scc:breaker:{channel}:mode`). Forced states are audited and shown on the dashboard.
- Breakers are per provider and channel, not per tenant: every tenant uses the same provider account in
  the demo.
- PostHog keeps the health of its CDP functions the same way (HogWatcher: a token bucket and state per
  function in Redis/Valkey, with a lock and forced states).

*Why not `gobreaker`'s `DistributedCircuitBreaker`:* its `Execute` holds the shared lock for the whole
provider call, which would let only one message go out at a time across all workers; 100 messages per
second per channel isn't possible that way. Sharing only the open state keeps calls parallel.

**Consequences.** A 401/403 pauses the campaign and raises an alert; a breaker can't fix credentials.
Breaker state is shown on the dashboard. A provider call costs at most one Valkey read every 250 ms
per process.

## 17. Idempotency keys and optimistic locking

**Decision.**

| Where | Key |
|---|---|
| UI → api actions that change state | `Idempotency-Key` header; request hash and response kept for `IDEMPOTENCY_TTL`; same key with a different body → 422 |
| api → sender, create a dispatch | campaign id |
| sender → segmentation, freeze a segment | campaign id and `as_of` |
| sender → provider | message id and generation |
| provider → sender callbacks | provider event id |
| event intake | client `event_id` |

Entities that people edit concurrently (campaigns, dispatches, settings, users and roles) have a
`version` column and conditional updates; a conflict returns 409. Message rows use state-conditional
updates instead.

**Why.** Idempotency keys make retries and double clicks return the same response. Optimistic locking
catches simultaneous edits without holding locks.

**Consequences.** A clearly rejected message gets a new key generation on manual retry, because providers
replay the stored response for a known key. An unknown outcome (timeout) keeps the same key.

## 18. Rate limiting in Valkey

**Decision.** A GCRA limiter (`go-redis/redis_rate`) in Valkey, one bucket per channel, shared by all
sender workers. Valkey instead of Redis.

**Why.** The 100 messages/second limit must hold across processes. Valkey is a BSD-licensed drop-in
replacement; `go-redis` works with both.

## 19. Live updates with server-sent events

**Decision.** Server-sent events from `api` to the browser, fed by Valkey pub/sub from the sender.

**Why.** Updates only flow one way, server-sent events reconnect on their own, and they pass through
Caddy without special settings. WebSockets would add complexity for no gain.

## 20. Quiet hours in the recipient's time zone

**Decision.** Quiet hours are set per channel and applied in each recipient's time zone (system time zone
as fallback). Messages inside the window are postponed to its end, not dropped.

**Why.** A 21:00 SMS cutoff only makes sense in local time. Postponing keeps the campaign complete.

**Consequences.** Customers have a `timezone` field. Released messages still respect the rate limit, and
consent is checked again for messages that waited long.

## 21. Session cookies and permission-based RBAC

**Decision.** Session cookies (httpOnly, SameSite) with argon2id password hashes. Permissions are the
unit of control; roles are bundles of permissions; channel permissions are set per user. No second-person
approval.

**Why.** A browser app doesn't need JWTs. Permissions make roles changeable without code changes.

**Alternatives.** Requiring a second person to approve (dropped for time; easy to add on top of RBAC).

## 22. OpenAPI first, no HTTP framework

**Decision.** Contracts are written in OpenAPI (`contracts/`). `oapi-codegen` generates strict servers on
`net/http` and Go clients for calls between services. `@hey-api/openapi-ts` generates the TypeScript
client and TanStack Query hooks. Incoming requests are checked against the spec by
`oapi-codegen/nethttp-middleware`. No HTTP framework.

**Why.** The contracts are the interfaces between services and the frontend; generating both sides keeps
them in sync. Go's standard router is enough, and our few middlewares are small functions.

## 23. Package layout: by domain concept, adapters at the edges

> **Superseded by [42](#42-layer-first-layout-with-shared-area-names).** The layers, the dependency
> direction and the rich domain model below still hold; only the folder layout changed.

**Decision.** Each service is split into packages by domain concept (`campaign`, `rule`, `snapshot`,
`message`…), each holding the domain types, their behaviour and their use cases. Adapters (`pgstore`,
`chstore`, `httpapi`, clients) sit at the edges. depguard enforces the direction of dependencies.

**Why.** This follows the Google and Uber Go style guides: packages named for what they provide (no
`util`, `common`, `models`, `service`), no stutter, interfaces defined by the consumer, concrete types
returned, errors handled once. Layers stay separate because of dependency direction, not because of
folder names.

**Rich domain model.** Aggregates keep their fields unexported and enforce their rules in methods
(`Campaign.Approve`, `Message.RecordAttempt`, `Snapshot.MarkReady`). Storage loads and saves them through
an exported `State` struct. Plain value types keep exported fields.

**Consequences.** Domain packages can't import `pgx`, `clickhouse-go`, `net/http` or generated code.
`api`, `sender` and `segmentation` can't import each other.

## 24. pgx without an ORM; goose migrations next to their store

**Decision.** pgx v5 with hand-written SQL in the store packages (`pgx.CollectRows`,
`RowToStructByName`). goose migrations live next to the store that owns the schema, built into the
binary, and run by each binary's `migrate` command once before the service starts.

**Why.** Plain SQL is easy to review. goose keeps up and down in one file, supports Postgres and
ClickHouse, and has no "dirty" state to clear by hand (unlike golang-migrate).

## 25. Frontend: Vue, Nuxt UI, Bun

**Decision.** Vue 3 with TypeScript and Vite, Nuxt UI 4 (used without Nuxt), TanStack Vue Query, Pinia,
ECharts for charts. Bun installs packages, runs scripts and builds.

**Why.** Nuxt UI ships dashboard layout components and a TipTap-based editor, two things we need.
PrimeVue has richer data tables but neither of those. Bun is faster for installs and scripts.

## 26. Images: distroless, Caddy, versioned by commit

**Decision.** Multi-stage builds; every image ends on `gcr.io/distroless/static-debian13:nonroot`.
Caddy serves the frontend and forwards `/api`. Binaries and images are versioned by the git commit
(`-ldflags`, image tags), shown in `/version`, the `scc_build_info` metric and the startup log.

**Why.** Distroless images have no shell or package manager, so the attack surface is minimal. Caddy is
a single Go binary, passes server-sent events through without tuning, and reads environment variables
in its config; nginx can't run distroless and needs SSE tuning.

**Consequences.** Health checks run through a `healthcheck` command in each binary, since there's no
shell. The web container has no Compose health check.

## 27. Configuration from environment variables with stage defaults

**Decision.** `APP_ENV` (`dev`, `test`, `prod`) selects stage defaults; environment variables override
them; the result is checked. prod refuses to start with mocks configured or required secrets missing.
Business settings that admins change at runtime (languages, quiet hours) live in the database instead.
See [docs/configuration.md](docs/configuration.md).

## 28. No customer data is sent to the LLM

**Decision.** Prompts contain the brief, the catalog, the plan and placeholder names, never customer data.
Personalization is filled in by the sender after generation. depguard stops the composer from importing
anything that carries customer data.

**Why.** Customer data has no place in content generation, and sending it abroad is restricted by data
protection law (KVKK in Turkey).

**Consequences.** The marketer's free-text brief could still contain personal data. A check before LLM
calls is future work. `llm_calls` stores the brief in our database, with a retention period; the brief is
never written to logs.

## 29. Metrics exposed, not collected

**Decision.** Every service exposes Prometheus metrics on its admin port. Prometheus and Grafana are not
part of the Compose setup. See [docs/observability.md](docs/observability.md).

## 30. How SMS length is counted

**Decision.** SMS text must be at most 160 characters, counted as Unicode characters after filling in
every variable at its maximum length, including the opt-out text added automatically. SMS segment
encoding (GSM-7, UCS-2) is not modelled.

The opt-out line is a reply keyword ("Çıkış: RET yaz, 3434'e gönder" / "Reply STOP to opt out"), not a
link: a signed link doesn't fit the budget. The provider reports the reply as an `opted_out` callback,
which writes a suppression. Emails carry a signed unsubscribe link instead.

**Why.** The case defines the limit as 160 characters. Counting at maximum length guarantees no recipient
goes over.

## 31. Commit conventions

**Decision.** Conventional Commits without a scope (`feat: …`, `fix: …`). No co-author lines and no
session links. Enforced by commitlint and a lefthook `commit-msg` hook.

## 32. Tenant-ready: shared tables, tenant in the URL, Postgres row-level security

**Decision.** Every tenant (a client brand) shares the same tables, and every tenant-owned row carries a
`tenant_id`. The design is **tenant-ready**: isolation is complete and tested, and dev and test seed two
tenants, but per-tenant customer fields, per-tenant provider accounts and per-tenant rate limits are
future work. Deliveries are processed round robin across tenants (36).

- **Where the tenant comes from.** Only the URL (`/t/{tenant}/…`, a slug). Middleware resolves the slug,
  checks that the signed-in user is a member, and puts a `tenant.ID` in the request context; a
  non-member gets 404. No request or response body has a `tenant_id` field (a CI test walks the OpenAPI
  specs). Between services the tenant travels in the signed internal token, never in a body or a plain
  header.
- **Go.** `tenant.ID` has an unexported field, so it can't be built from an arbitrary UUID. It comes from
  `tenant.Trusted`, which `forbidigo` allows only where access was checked: the HTTP middleware (URL
  slug plus membership), the internal token verifier, the job runner, seed and tests.
  Stores only accept a `pg.Tx` from `db.InTenant(ctx, tenantID, fn)`, which runs
  `set_config('app.tenant_id', …, true)` at the start of the transaction. The raw pool is not exported,
  so a query without a tenant does not compile. River job arguments carry the tenant and the job runner
  wraps every handler in `InTenant`.
- **Postgres.** On every tenant-owned table:
  - `tenant_id uuid NOT NULL DEFAULT app.current_tenant()`, first column of the primary key; inserts
    omit the column;
  - `ENABLE` and `FORCE ROW LEVEL SECURITY` with a policy `USING` and `WITH CHECK`
    `tenant_id = app.current_tenant()`;
  - `app.current_tenant()` raises an error when the setting is missing, so a missing tenant fails
    closed;
  - child tables reference parents with `(tenant_id, …)` composite foreign keys;
  - the app connects as `scc_app` (not the owner, no `BYPASSRLS`), with no `UPDATE` permission on
    `tenant_id`; migrations run as `scc_owner`.
- **ClickHouse.** No row-level security: the rule compiler always adds `tenant_id = {tenant:UUID}` from
  the context (the rule format cannot name `tenant_id`), intake takes the tenant from the token, and
  `tenant_id` is the first sort key of every table.
- **Everything keyed is tenant-scoped:** customer ids (`(tenant_id, customer_id)`), snapshots, idempotency
  keys, rate-limiter buckets, the preview cache, Valkey channels, `llm_calls`, the audit log.
- **Users.** A user can belong to several tenants with a role per tenant (`memberships`); the UI has a
  tenant switcher. RBAC (21) is evaluated per membership.
- **Global tables.** `tenants`, `users`, `sessions`, `memberships` and `ingest_keys` are read before a
  tenant is chosen (sign-in, the tenant switcher, checking an ingest key), so they have no row-level
  security. They hold access metadata only, every query on them names the tenant or user explicitly,
  and the schema test lists them by name.

**Why.** A campaign platform like this one serves many brands, and retrofitting a tenant into every table, key and query
later costs far more than adding it now. Row-level security turns "every query must remember the filter"
into a database guarantee.

| Mistake | What stops it |
|---|---|
| Code doesn't set `tenant_id` | The column default fills it in from the transaction |
| Code sets another tenant's id | `WITH CHECK` rejects the write |
| Code tries to move a row to another tenant | No `UPDATE` permission on `tenant_id` |
| A child row points at another tenant's parent | The composite foreign key fails |
| A query forgets its filter | The `USING` policy only returns the current tenant's rows |
| The tenant was never set | `app.current_tenant()` raises: fail closed |

**Alternatives.** Schema or database per tenant (stronger isolation; migrations and connections multiply).
A deployment per tenant (strongest; highest cost). Isolation in application code only, as Dittofeed does
(see docs/research/dittofeed-comparison.md); one forgotten filter leaks data.

**Consequences.**
- A schema test fails when a table with `tenant_id` lacks row-level security, `FORCE`, the policy, or
  `tenant_id` first in its primary key. Leak tests check, for every endpoint and store, that tenant B
  cannot read, list, change or delete tenant A's data.
- No query needs to scan every tenant: a scheduled launch is a River job with its start time.
- Metrics have no `tenant_id` label (unbounded); per-tenant usage comes from the database.
- Future work: per-tenant custom customer fields (ClickHouse `Map`/`JSON` columns and a per-tenant catalog,
  which makes the LLM schema per tenant), per-tenant provider credentials (encrypted) with breakers and
  rate limits per tenant and provider, a tenant admin UI, tenant data export and deletion.

## 33. Internationalized frontend; the API speaks in codes

**Decision.** The Vue app uses `vue-i18n` with JSON message catalogs per locale (TR and EN ship complete),
`Intl` formatting through `vue-i18n`'s number and date formats, and Nuxt UI's locale switched together
with the app. The UI language is a user preference, separate from campaign content languages. The API
never returns translated sentences: errors are `application/problem+json` with a stable `code` and
`params`, and check results (character limits, rule violations) use the same shape. The frontend owns
all user-facing wording.

**Why.** The users are Turkish marketers, and the product is meant to sell beyond Turkey. Keeping words
out of the API means one translation surface, and codes are stable for tests and clients.

**Alternatives.** English-only UI (rejected: the primary users work in Turkish). Translating on the
server with `Accept-Language` (two places to translate, and cached responses vary by language).
`@intlify/eslint-plugin-vue-i18n` for the raw-text rule (it would bring in ESLint for one rule; Vue's
own template parser does the same check in a short script).

**Consequences.** `bun run lint` runs two checks: `web/scripts/check-raw-text.ts` rejects text nodes and
user-facing attributes (`label`, `placeholder`, `title`, `aria-label`, …) that contain letters, and
`web/scripts/check-i18n.ts` fails when a key exists in one catalog but not the other. Internal LLM retry messages stay in English; they are never shown to users.
Layouts use logical CSS properties so a right-to-left language remains possible.

## 34. Incoming endpoints: authenticated, bounded, idempotent

**Decision.** Three endpoints accept data from outside our services, and each gets the same set of
safety nets.

| Safety net | Event and consent intake (segmentation) | Provider callbacks (sender) | Unsubscribe links (api) |
|---|---|---|---|
| Authentication | Secret ingest key per tenant (`scc_ik_<id>_<secret>`), stored hashed in the api database and verified by segmentation through an internal endpoint with a 60 s cache. The tenant comes from the key, never from the body. A wrong key is 401, and failed attempts are rate limited | HMAC-SHA256 over `timestamp.body` (`SCC-Signature: t=…,v1=…`), compared in constant time, with a secret per provider | HMAC-signed token in the link (DECISIONS.md, 3) |
| Replay | Repeated `event_id`s are harmless (duplicate-safe features), so a retried request or a Kafka redelivery changes nothing. The producer is idempotent, so its own retries don't duplicate records | Signatures older than `CALLBACK_MAX_AGE` (5 min) are rejected; the provider event id is unique | Repeating an unsubscribe changes nothing |
| Size | `INGEST_MAX_BODY_BYTES` (1 MB) checked again after decompression, `INGEST_MAX_BATCH` events, `INGEST_MAX_PROPERTIES` per event, string length limits | `CALLBACK_MAX_BODY_BYTES` (64 KB) | Fixed-size token |
| Validation | OpenAPI middleware, then domain checks: known event types, numeric `customer_id`, timestamps. A timestamp more than `INGEST_FUTURE_CLAMP` (23 h) ahead is **clamped to now and counted**, not rejected; one older than `INGEST_MAX_EVENT_AGE` is dropped | OpenAPI middleware; statuses from a fixed set | Signature and fields |
| Results | 200 with **one result per `event_id`**: `ok`, `drop` (with a reason code) or `retry` (not stored, resend the same event). A `retry` adds `Retry-After`. Duplicates inside one batch are counted | 2xx once stored; processing happens afterwards | A confirmation page with no customer details |
| Rate limits | Request volume per key (GCRA in Valkey), 429 with `Retry-After` | Per provider | Per IP |
| Back-pressure | A 2xx only after Kafka acknowledged the events (`acks=all`). A slow or stopped ClickHouse only grows consumer lag; intake keeps answering. If Kafka can't take them, the events get `retry` | Store, answer quickly, process from a queue | — |
| Ordering | — | Status only moves forward (`sent` < `delivered`; `failed` is final). An unknown message id is answered 200 and counted, so the provider stops retrying it | — |
| Secrets and personal data | Credential-like keys are stripped from anything stored or logged; contact details are never logged | Same | No customer details on the page |

Senders also send an attempt counter (`SCC-Attempt`), so retries are visible in logs and metrics.

**Why.** These are the only places where data we didn't produce enters the system. Each must be
authenticated, bounded in size and rate, safe to repeat, and clear about what was stored.

**Alternatives and prior art.** We compared this with PostHog's capture service and incoming webhooks
(PostHog repository, commit `3eb0a35`):
- **Per-event results, clamping future timestamps, request id and attempt headers, credential stripping:**
  taken from PostHog.
- **Public project tokens:** PostHog uses them because browser SDKs need them; our senders are servers,
  so we use secret keys.
- **No 429 on capture:** PostHog reports quotas as per-event results to avoid retry storms from SDKs. We
  keep 429 for raw request volume, since our callers are servers that honour `Retry-After`.
- **Signature age:** PostHog's Stripe webhook template checks the HMAC, but we found no age check there.
  We reject old signatures.

**Consequences.** The mock provider signs its callbacks; the simulator uses a seeded ingest key per
tenant. Tests cover a bad signature, an old signature, a repeated callback, an oversized and a
decompression-bomb body, a partly invalid batch, a clamped timestamp, a retried request with the same
`Idempotency-Key`, and out-of-order statuses.

## 35. Claude Sonnet 5.5 for both calls, set per call

**Decision.** Plan extraction and content generation both use `claude-sonnet-5-5`, plan at effort
`medium`, content at effort `low`. Model and effort are separate settings per call
(`LLM_MODEL_PLAN`, `LLM_MODEL_CONTENT`, `LLM_EFFORT_PLAN`, `LLM_EFFORT_CONTENT`). Every request opts
into the server-side refusal fallback (`fallbacks: "default"`, beta `server-side-fallback-2026-07-01`).

**Why.** A small benchmark on 2026-11-30 ran the same two tasks once on each model: the Turkish example
brief plus "try two versions" turned into a plan (effort `medium`), and a Turkish urgency SMS that had to
fit 125 characters with placeholders at their maximum length (effort `low`). Outputs were checked
automatically: right segment conditions, channels, two variants adding to 100, discount, no schedule;
length, placeholders, no suffix after a placeholder.

| Model | Plan | Content | Checks passed |
|---|---|---|---|
| Opus 5.5 | 9.3 s, $0.024 | 3.6 s, $0.008 | 7/7, 5/5 |
| Sonnet 5.5 | 4.7 s, $0.008 | 3.0 s, $0.005 | 7/7, 5/5 |
| Haiku 5.5 | 6.4 s, $0.001 | 2.3 s, $0.0003 | 7/7, 5/5 |

All three passed. Sonnet was the fastest on the plan, which the marketer waits for, and cost a third
of Opus there. Haiku was far cheaper, but one run per task is too little evidence to trust it with
segment extraction. Content runs once per channel × language × variant, so it gets the lower effort.

**Alternatives.** Opus 5.5 (no better on these tasks, about twice as slow on the plan and two to three
times the cost). Haiku 5.5 (cheapest; worth trying for content once the evaluation set covers it).
One model setting for both calls (simpler, but would make a content-only switch to Haiku a code
change).

**Consequences.** The benchmark is one run per model and task, so it shows that Sonnet is good enough,
not that it is best. `make eval` decides future changes: a model or effort change is accepted only when
the valid-output rate and plan match don't drop. `llm_calls.model` records the model that answered, so
fallbacks show up. The fallback only covers some refusal categories; other refusals still reach the
composer, which reports them (docs/llm.md).

## 36. Deliveries are admitted round robin across tenants

**Decision.** Fan-out no longer creates delivery jobs. It writes message rows (not yet admitted) and
marks the tenant as having work for that channel. A **feeder** per channel creates the jobs: it keeps
only a short queue of ready delivery jobs (`FEEDER_QUEUE_TARGET`, about 2 seconds of sending) and fills
it round robin across tenants, `FEEDER_QUANTUM` messages from each tenant per turn, least recently
served tenant first. River's workers take jobs in the order they were created, so processing follows the
same rotation.

```
every FEEDER_INTERVAL, per channel (one sender process holds an advisory lock):
  free = FEEDER_QUEUE_TARGET − ready delivery jobs in River
  while free > 0 and some tenant has work:
    tenant = least recently served tenant with work
    in InTenant(tenant): take up to FEEDER_QUANTUM queued, unadmitted messages of sending dispatches
                         (by queued_at, FOR UPDATE SKIP LOCKED), insert their jobs, set admitted_at
    mark the tenant served now; drop it from the list when it has nothing left
```

- **Queues by job kind.** River runs separate queues with their own worker counts: `control` (launch,
  freeze and snapshot polling, fan-out pages), `delivery_sms`, `delivery_email`, `callbacks` (stored
  provider events, unsubscribes) and `maintenance` (stats, clean-up, stuck snapshots). A large delivery
  backlog can't delay a launch, a pause or an opt-out. Priorities are not used to separate them, because
  in one queue higher-priority jobs always go first and starve the rest.
- **The work list.** `delivery_backlog (channel, tenant_id, last_served_at)` is a global table, like
  `tenants`: it holds only tenant ids and is read by the feeder alone. Fan-out, manual retry and resume
  add a tenant; the feeder removes it when it finds nothing to admit. Messages themselves stay behind
  row-level security; the feeder reads them inside `InTenant`.
- **Retries and waits** stay in River: a retried or snoozed job keeps its place outside the rotation and
  counts toward the ready queue again when it becomes available.
- **Pause and cancel are cheap.** The feeder only admits messages of dispatches that are sending. On
  pause, workers hand the few admitted jobs back (`admitted_at` cleared, job completed); cancel marks the
  unadmitted messages cancelled in one update.
- The global limit of 100 messages per second per channel stays. No per-tenant rate limits for now.

**Why.** With jobs created at fan-out, one tenant's campaign of a million recipients puts a million jobs
in front of everyone else: about three hours at 100 per second. River has no per-tenant ordering (its
open-source version orders by priority, time and id), and limiting tenants inside the workers doesn't
help, because workers would keep picking up and snoozing the large tenant's jobs. Keeping the backlog
outside the queue and filling the queue in turns gives every tenant with work a fair share, uses the
full capacity when a tenant is alone, and keeps a new tenant's first message within about
`FEEDER_QUEUE_TARGET / rate` seconds. The River tables also stay small.

**Alternatives.**
- Per-tenant River queues: isolates concurrency but isn't round robin, and the number of queues grows
  with tenants.
- Per-tenant rate limits (a share of the channel limit per tenant): limits a tenant but wastes capacity
  when it's alone, and still needs admission control to avoid the snooze churn above.
- Weighted fair queuing by plan tier: the feeder's quantum per tenant is where weights would go later.
- River Pro's concurrency limits partitioned by tenant: paid.
- Our own queue with tenant-aware fetching: more code; River stays behind its interface (14).

**Consequences.**
- `messages` gets `admitted_at`; the sender database gets `delivery_backlog`. The schema test lists it
  as a global table.
- Within one tenant, messages go out in the order they were queued (`queued_at`, then message id); a
  manual retry queues a message again at the back.
- A fairness test creates a large send for tenant A and a small one for tenant B started later; B's
  messages must all be admitted within a few feeder rounds, interleaved with A's.
- Metrics: `scc_feeder_admitted_total{channel}` and `scc_feeder_tenants_waiting{channel}`; how long
  messages wait for their turn shows on the live dashboard ("waiting for its turn").
- Future work: per-tenant send shares, previews, LLM calls and API rate limits; tenant weights.

## 37. Event intake goes through Kafka

**Decision.** Intake (`POST /v1/events`, `/v1/consent`) checks each event as before, then appends the
accepted ones to Kafka and answers once the brokers acknowledged them (`acks=all`, idempotent
producer). ClickHouse consumes the topics itself with its Kafka table engine and materialized views
into `events` and `consent`; the feature views downstream are unchanged.

| Topic | Key | Written by | Why separate |
|---|---|---|---|
| `scc.events` | `tenant:customer` | live intake (ingest keys) | The main lane |
| `scc.events.historical` | `tenant:customer` | seed and backfills (internal token) | A bulk load can't delay live events |
| `scc.consent` | `tenant:customer` | intake, opt-out jobs | Consent is small and must not wait behind events |

- **Key** `tenant:customer`: one customer's events stay in order on one partition, and a tenant's load
  spreads over partitions.
- **Records** are JSON rows in the table's shape. The tenant is set by intake from the ingest key, never
  taken from the caller's body.
- **Bad records** don't stop consumption: the Kafka tables use `kafka_handle_error_mode = 'stream'`, and
  a second view stores unparseable records in `ingest_errors` with topic, partition and offset.
- **Topics** are created by the segmentation `migrate` command (`KAFKA_PARTITIONS`, 6 by default).
- **`INGEST_MODE=direct`** keeps the earlier path (async inserts straight into ClickHouse) for running
  without Kafka and for fast tests. Customer profile upserts always go direct: they are few and come
  from the seed or an import.

**Why.** At production scale intake must not depend on ClickHouse being fast at that moment, and more
than one system will want the events. A log in front gives:
- **Burst and outage absorption:** a traffic spike or a ClickHouse restart becomes consumer lag, not
  errors or retries at every sender.
- **Replay:** resetting a consumer group's offsets rebuilds tables after a bug or schema change.
- **Several consumers:** real-time triggers or a warehouse export can read the same topic later without
  touching intake.
- **Ordering and isolation:** per-customer order through the key, and separate lanes for live and bulk
  traffic.

PostHog's ingestion works the same way (capture writes to `events_plugin_ingestion`, with overflow and
historical topics, and ClickHouse reads its final topic with the Kafka engine).

**Alternatives.** Direct async inserts (simpler; kept as `INGEST_MODE=direct`, but couples intake to
ClickHouse). A Go consumer between Kafka and ClickHouse (more control over batching and dead letters,
more code; the engine's error stream covers our needs). NATS JetStream (lighter to run; no native
ClickHouse integration). Redpanda (Kafka API, one binary; a fine swap, Apache Kafka chosen as the
reference implementation).

**Consequences.**
- A 2xx now means "durably in Kafka"; events are queryable in ClickHouse within about a second
  (`kafka_flush_interval_ms`). Previews and snapshots don't need tighter freshness.
- Kafka delivers at least once; duplicates are absorbed by `event_id` (4).
- One more stateful service (single-node KRaft in Compose, no ZooKeeper).
- Metrics: `scc_kafka_produce_duration_seconds`, `scc_kafka_produced_total{topic, result}`; consumer
  lag is visible in ClickHouse's `system.kafka_consumers`.
- Future work: an overflow lane for a tenant that floods intake (as PostHog does), and a dead-letter
  replay tool.

## 38. Changes in plain language are proposals the marketer accepts

**Decision.** The marketer can type an instruction ("add Ankara", "make the SMS more urgent") on a
campaign. Two new prompts handle it: `plan_revision/v1` returns the full revised plan and a list of
changes; `content_revision/v1` rewrites the current content of the selected languages × variants,
streamed like generation. Neither saves anything: the UI shows old next to new, and accepting goes
through the normal plan or piece save, with its version check, checks, audit and withdrawn approval.
Plan changes now mark content out of date only where they affect it: tone or campaign values → every
piece; a variant's angle → that variant; a new variant → new empty pieces; segment, channels already
written, or schedule → nothing.

**Why.** Before this, the only ways to change a plan were editing the segment JSON or regenerating
everything, and content could only be regenerated with the same prompt. Saying what is wrong is how
marketers already brief each other, and it keeps the rule that Claude proposes and a human decides (10):
a proposal never reaches customers without an explicit accept. Returning the full plan rather than a
patch lets the revision reuse every plan check unchanged. Marking all content out of date on any plan
change made a segment tweak cost a full regeneration and a new review.

**Alternatives.** A JSON patch from the model (smaller output, but needs its own checks and can't
reuse the plan schema). Applying revisions directly (faster, but bypasses review; rejected). A chat
thread per campaign (richer, but history grows the prompt and the plan stays the source of truth
anyway).

**Consequences.**
- Each proposal is one or more `llm_calls` rows (`prompt_id` = `plan_revision` / `content_revision`)
  and an audit entry; accepting is audited like any edit.
- The instruction is data like the brief: requests the catalog can't express go to `unsupported`. The
  current plan and content carry no customer data, so (28) still holds.
- An accepted content revision keeps `source = llm`; a hand edit afterwards makes it `manual`.

## 39. Launch hands over to the sender through an outbox

**Decision.** Launch saves the campaign as `launched` and inserts a `campaign_handover` River job in
the same transaction of the api database. The job sends the frozen campaign to the sender's
`POST /dispatches`, which creates one dispatch per campaign id, and stores the returned dispatch id.
Temporary failures (network errors, timeouts, 5xx, 429) retry with backoff
(`OUTBOX_BACKOFF_BASE` … `OUTBOX_BACKOFF_MAX`) up to `OUTBOX_MAX_ATTEMPTS`. A rejection (another 4xx)
or the last failed attempt stores a `handover_error` code on the campaign. Until the dispatch id is
set, the live page says the campaign is being handed over to the sender.

**Why.** Launch used to call the sender inside the request and save afterwards. With the sender down,
launch failed. If the api stopped between the call and the save, a dispatch existed while the campaign
still looked approved; a second launch was safe because the sender deduplicates, but the state was
wrong until then. Writing the intent in the same transaction as the state change makes the marketer's
action one local commit, and the job delivers it at least once.

**Alternatives.** Keep the direct call (simpler, but launch depends on the sender being up at that
moment). A hand-written outbox table read by a polling goroutine (River already gives transactional
inserts, leasing, retries with backoff and metrics, and the sender uses it). The unsubscribe page
through the same outbox (left for later; it still calls the sender directly).

**Consequences.**
- The api runs a River client on its own database (queue `outbox`); `migrate` creates River's tables.
  `scc_jobs_queued{queue="outbox"}` shows handovers waiting.
- An unscheduled campaign's send time is the moment the sender accepts it, and settings (time zone,
  quiet hours) are read at handover. Both are normally within a second of the click.
- Pause and cancel appear once the dispatch exists. A campaign whose handover failed for good stays
  `launched` with the error shown and nothing sent; handing it over again is a manual operation for now.
- The job runs in the job runner, so it may use `tenant.Trusted` with the tenant from its arguments (32).

## 40. City is free text, matched ignoring case and accents

**Decision.** `city` is a `text` field: a rule may name any city. Rule checking trims the value and keeps
its spelling; the compiler compares folded forms, so `rule.Fold` turns the value into lower case without
accents (the Turkish dotted and dotless i as plain i) and the same expression folds the column in
ClickHouse. "DÜZCE", "Duzce" and "düzce" all match a customer stored as "Düzce". The plan prompts (v2)
ask Claude to write the city's own name without a case suffix ("Düzce'de" → "Düzce").

**Why.** The field was an enum of the ten cities in the demo data. A brief naming any other city
("Düzce'de …") couldn't be expressed, so the condition was dropped and reported as unsupported, and the
plan went to every city. A real tenant's customers live in hundreds of places, spelled however its own
system spells them.

**Alternatives.** All 81 Turkish provinces as the enum (still closed: districts, other countries and
the tenant's own spellings fail the same way). A world city catalog (tens of thousands of values in
every prompt and schema, and still not the tenant's spellings). The tenant's distinct cities as the enum
(values from customer data would go into the prompt, against 28).

**Consequences.**
- A misspelled or unknown city no longer fails checking; it reaches 0 customers, which the reach
  preview shows (and warns about) before approval. "Did you mean" suggestions remain for enums only.
- The fold runs per row at query time. If it shows up in preview latency, a materialized folded column
  on `customers` is the next step.
- Equal rules with different city spellings hash differently, so they don't share a preview cache
  entry; the counts are the same.

## 41. Channel fallback: one message per customer on the first channel that can reach them

**Decision.** A plan has a `channel_mode`. `all` (the default, and what a plan without the field means)
sends on every channel in `channels`, each on its own. `first_available` reads `channels` as an order of
preference: each customer gets one message, on the first channel where they have consent and a valid
contact. The other channels get a `skipped` row: channels before the chosen one with their own reason
(`no_consent`, `missing_contact`, `invalid_contact`), channels after it with `fallback_not_needed`. A
customer no channel can reach gets a skipped row on every channel and nothing is sent. The channel is
chosen once, at fan-out, from the same member data that decides skips today; the sender reads each
page once per channel (the page's customers come from the snapshot bitmap, so they are the same) and
picks per customer. Plan extraction (v3) uses `first_available` only when the brief describes a
fallback ("telefon numarası varsa SMS, yoksa e-posta"); a brief that names one channel gets that
channel, and a brief that names none gets every allowed channel with an assumption saying so. With
fewer than two channels the mode is stored as `all`.

**Why.** "SMS if they have a phone, otherwise email, otherwise nothing" is a common CRM request. With
independent channels, a customer with both contacts got both messages; the plan had no way to say
otherwise, and there is no segment field for "has a phone" that would let two campaigns split the
audience.

**Alternatives.** Choosing the channel at delivery time, falling back when the provider rejects an SMS
(the message would move between channels after it exists, which the `(campaign, customer, channel)`
key and retries assume never happens; a fallback on delivery failure would need its own design). A
`has_phone` / `has_email` segment field and two campaigns (two approvals and two dashboards for one
intent, and the AI would have to split the brief). A segmentation endpoint returning every channel's
contact per member (cleaner, but a contract change for what two reads of the same page already give).

**Consequences.**
- The choice uses fan-out time data: if consent is withdrawn before the message is sent, the consent
  recheck skips it and the customer gets nothing. A provider rejection does not fall back either.
- The chosen channel follows its own quiet hours; a waiting SMS doesn't switch to email.
- Reach and snapshots also count customers reachable on both channels (`both`), so the preview can show
  "SMS 125 · email instead 300 · unreachable 853" and the live page the expected audience per channel.
- In `first_available`, fan-out runs one page job for all channels instead of one per channel.

## 42. Layer-first layout with shared area names

**Decision.** `internal/` is split by layer first, then by area: `domain/<area>` (entities, value types,
rules), `service/<area>` (use cases and the interfaces they need), `repository/<area>` (storage),
`httpapi/v1/<area>` (handlers), `client/<target>` (outbound adapters) and `app/<binary>` (config,
wiring, workers). The areas are `segmentation`, `sender`, and the api binary's `auth`, `campaign`,
`composer`, `ingestkey` and `settings`. Every layer's package is named after its area, and an area
keeps small files per concept (`domain/segmentation/rule.go`, `snapshot.go`, `reach.go`). Migrations and
whole-database tests live per database in `repository/schema/<database>`. A domain package is imported
under its own name; the other layers under the layer's name (`service`, `repository`, `schema`,
`httpapi`), never the area's. The exceptions are `httpapi/v1/public`, which serves `api.yaml` for five
areas (oapi-codegen makes one server per contract), and `app/<binary>`.

**Why.** The layers were there before (23), but each service's folders mixed them, so where a use case
or a store lived had to be learned per service. With the layer as the first folder, every area has the
same shape, and the dependency rules are written once per layer instead of per package. Moving the
code also gave the sender the use-case layer it lacked: its handlers called the store directly.

**Alternatives.** Keep 23 (concept packages with adapters per service): fewer packages share a name,
but the layout differs between services. One package per concept under each layer
(`domain/segmentation/snapshot`): no renames, but many more packages and deeper paths. Aliases that name
the area (`segsvc`, `campaignrepo`): any file could import several areas, which is the coupling the
layers are meant to show.

**Consequences.**
- Inside an area, the bare package name means the domain: in `service/segmentation`,
  `segmentation.Snapshot` is the domain type and `SnapshotService` the service's own.
- A file imports at most one package per layer. `app/api` builds each area in its own file and
  `httpapi/v1/public` embeds one handler set per area (`CampaignHandlers`, `AuthHandlers`…); a
  cross-area test becomes one test per area (the api's leak test, with `repository/schema/api/apitest`
  for the shared setup).
- Where one package holds several concepts, names carry the concept (`SnapshotService`,
  `MessageSent`, `FanoutStore`); where it holds one, they don't stutter (`campaign.Service`).
- Storage and clients don't import the use cases; `app/<binary>` checks at compile time that they
  implement the interfaces. Types both sides need move to the domain (`campaign.Settings`,
  `sender.Stats`, `composer.LLM`) or, when technical, to platform (`httpx.IdempotencyRecord`).
- importas enforces the layer aliases, revive's `import-alias-naming` allows no other aliases (so a
  domain package can't be renamed), and depguard enforces the layer and area directions.

---

## Working with AI: process and human decisions

How the project was decomposed, steered, challenged, and verified across the sessions in
[`ai-sessions/`](ai-sessions/).

### 1. Problem Decomposition

- **Product → architecture → stack → docs → code:** When AI proposed a technology stack in the
  initial session, it was redirected to finish product scope first (*"skip tech decisions for now, we
  need to define feature set first"*;
  [2026-11-30-1443](ai-sessions/transcripts/2026-11-30-1443-feature-lists-from-case-txt.md)).
  `FEATURES.md`, `DECISIONS.md`, and `docs/*.md` were written and agreed before implementation began.
- **Numbered decision batches:** Ambiguous requirements were broken into numbered question lists
  (`#1`–`#19`), settled item by item, and only the remaining open areas (personalization fields,
  RBAC, quiet hours, event ingestion) were drilled into separately.
- **Service and layer boundaries:** The system was split into `api`, `sender`, and `segmentation`
  (plus `mockprovider`, `mockllm`, `simulator`, `seed`, `web`), and Go packages were later refactored
  into a uniform layer-first layout (`domain/`, `service/`, `repository/`, `httpapi/`, `client/`,
  `app/`) in [2026-12-01-1149](ai-sessions/2026-12-01-1149-domain-service-repository-handler-directory-structure.txt)
  and [decision 42](#42-layer-first-layout-with-shared-area-names).
- **Per-feature layered plans and parallel subagents:** Complex additions such as channel fallback
  started with a capability check followed by a layer-by-layer plan mapped to 7 atomic commits
  ([2026-12-02-0930](ai-sessions/2026-12-02-0930-design-critique-channel-fallback-and-ui-fixes.txt)),
  and UI critique findings were triaged into P0/P1/P2 slices. Independent research and mock work
  (Google/Uber Go style guides, 5 visual directions, Dittofeed comparison, Nuxt UI reference
  prototype) ran in parallel background subagents.
- **Progress checkpoints:** Mid-build progress checks (*"how much percent have you completed"*,
  *"continue with unsubscribe endpoint and ingest keys next then complete others one-by-one"*) kept
  large implementation runs ordered and bounded.

### 2. Prompting Strategy

- **Primary requirements as ground truth:** The invitation summary (`case.txt`) was immediately
  paired with the full specification artifact so AI could correct early assumptions (such as Python
  or second-person approval), and the same spec was re-audited at the end
  ([2026-12-02-1325](ai-sessions/2026-12-02-1325-requirements-check-real-api-key.txt)).
- **External references over memory:** AI was directed to inspect primary sources before designing:
  Google and Uber Go Style Guides, the Dittofeed repository/docs, PostHog's ingest webhook
  implementation, and a commercial customer-360 dashboard layout reference.
- **Persistent repository context:** Architectural rules, `depguard`/`importas`/`revive` boundaries,
  RLS/tenancy invariants, Go error conventions, i18n rules, and the regression-test requirement
  (*every bug fix needs a test that fails without the fix*) were codified in
  [`CLAUDE.md`](CLAUDE.md) and this file so every new session inherited the same constraints.
- **Explicit hard constraints:**
  - *Stack & tooling:* no HTTP framework (`net/http` + `oapi-codegen` strict server +
    `@hey-api/openapi-ts`), no `sqlc`/ORM (`pgx`), `bun` over npm, `golangci-lint`, distroless
    multi-stage images, commit-hash binary versioning, and stage-aware env configuration
    (`dev`/`test`/`prod`).
  - *Security & privacy:* no customer PII sent to the LLM, no `tenant_id` in OpenAPI bodies,
    Postgres RLS (`scc_app` vs `scc_owner`), parameterized ClickHouse SQL, and briefs isolated as
    data inside XML tags.
  - *Budget, hygiene & branding:* a `$0.50` spend cap for the live model benchmark, clean commit
    messages (no scopes, `Co-authored-by`, or session links via `commitlint`/`lefthook`), no brand or
    model names in the UI ([2026-12-01-1217](ai-sessions/2026-12-01-1217-impeccable-chart-polish.txt)),
    and scratch prototypes kept uncommitted.

### 3. Iterative Development

- **Architecture and data ownership:** Evolved from an initial 2-service/Postgres-only draft,
  through evaluating ClickHouse trade-offs, to 3 services (`api`, `sender`, `segmentation`) where
  ClickHouse owns customer/event data and Postgres owns campaigns, dispatches, and delivery state
  ([decisions 2–4](#2-three-services-plus-mocks)). Periodic segment refreshes were replaced by
  on-demand queries over non-decaying per-user features plus frozen Roaring bitmap snapshots, and the
  Dittofeed comparison caught duplicate-event inflation in the materialized view, leading to
  `maxState`/`argMaxState` and `ReplacingMergeTree` + `FINAL`.
- **Code layout:** When [2026-12-01-1149](ai-sessions/2026-12-01-1149-domain-service-repository-handler-directory-structure.txt)
  exposed that `sender` handlers bypassed a use-case layer and called `pgstore` directly while
  `Dispatch` leaked state fields, the codebase migrated from [decision 23](#23-package-layout-by-domain-concept-adapters-at-the-edges)
  to [decision 42](#42-layer-first-layout-with-shared-area-names).
- **Prompts and validation (`v1` → `v2` → `v3`):**
  - *`v1` + live browser tests:* Caught `{{ coupon_code }}`/`{{ expiry_date }}` appearing in copy
    when unset in the plan, and raw URLs/phone numbers passing checks; both were locked down in
    `CheckPiece` ([2026-12-01-1156](ai-sessions/2026-12-01-1156-llm-integration-test-scenarios.txt)).
  - *Düzce brief → `v2`:* A real Turkish brief (*"Düzcede son 1 ay içinde 250 lira ve üzeri..."*)
    silently dropped the city and spend-window filters; this drove time-windowed spend (`within`),
    free-text `city` with Turkish-aware folding ([decision 40](#40-city-is-free-text-matched-ignoring-case-and-accents)),
    and blocking approval when `unsupported` is non-empty
    ([2026-12-01-1223](ai-sessions/transcripts/2026-12-01-1223-duzce-sms-indirim-kuponu.md)).
  - *Channel fallback → `v3`:* *"Telefon numarasi varsa SMS gonder yoksa eposta gonder..."* added
    `channel_mode: all | first_available` across contracts, segmentation, fan-out, prompts, and UI
    ([2026-12-02-0930](ai-sessions/2026-12-02-0930-design-critique-channel-fallback-and-ui-fixes.txt)).
- **UI/UX:** Moved from 5 visual sketches → Nuxt UI 4 prototype → live app → chart & brand-name
  fixes ([2026-12-01-1217](ai-sessions/2026-12-01-1217-impeccable-chart-polish.txt)) → retry UX
  rework ([2026-12-01-1225](ai-sessions/2026-12-01-1225-failed-recipient-retry-in-campaign.txt)) →
  post-critique fixes (22/40 audit: P0 approval recap, parsed streaming into piece cards, as-received
  customer preview, and mobile drawer styling).

### 4. Critical Review

- **Rejected native structured outputs (`output_config.format`):** When AI proposed switching from
  forced tool use to Claude's `output_config.format`, it was pushed back (*"we should not rely on
  claude structured output, we should give our system prompt and json schema together and validate in
  go side"*) to avoid provider lock-in and keep recursive rule schemas and `minimum`/`maxLength`
  constraints ([decision 7](#7-llm-output-schema-in-the-prompt-checked-in-go)).
- **Challenged keeping segmentation inside `api`:** AI initially recommended splitting only `sender`
  to avoid extra services; this was challenged on the grounds that segmentation and event ingestion
  are analytical workloads best isolated with ClickHouse
  ([2026-11-30-1443](ai-sessions/transcripts/2026-11-30-1443-feature-lists-from-case-txt.md)).
- **Trimmed over-engineered multi-layer rate limiting:** AI's multi-layer noisy-tenant proposal
  (admission caps, per-tenant GCRA buckets, ClickHouse quotas, per-tenant API limits) was cut back to
  round-robin delivery admission across tenants
  ([decision 36](#36-deliveries-are-admitted-round-robin-across-tenants)).
- **Stopped and redirected UI and scope sprawl:** Halted generation of 5 design sketches mid-flight
  to inspect only 3 as single-page HTML/CSS mocks, challenged AI's `Claude` branding inside UI
  strings ([2026-12-01-1217](ai-sessions/2026-12-01-1217-impeccable-chart-polish.txt)), scoped the
  API outbox strictly to campaign launch (*"implement outbox only for launch"*;
  [decision 39](#39-launch-hands-over-to-the-sender-through-an-outbox)), and caught missing `/export`
  session artifacts and bloated `PRODUCT.md` copy
  ([2026-12-01-1626](ai-sessions/2026-12-01-1626-readme-setup-and-case-study-review.txt)).
- **Diagnosed broken retry UX and RLS permission failure:** Questioned why the failed-recipients UI
  showed disabled retry controls and returned generic 500s; instead of merely relaxing `GRANT UPDATE`
  on `created_at`, insisted on adding `queued_at` plus sorting retryable items first with a clear
  "Retry all failed" flow
  ([2026-12-01-1225](ai-sessions/2026-12-01-1225-failed-recipient-retry-in-campaign.txt)).

### 5. Code Verification

- **Unit, golden-file, and real-container integration tests (`make test`):** Go unit tests, golden
  SQL + SQL-injection compiler tests, `goleak` goroutine leak checks, and `testcontainers-go`
  integration tests against real Postgres, ClickHouse, Valkey, and Kafka (26 Go packages and 24/24
  Vitest frontend tests verified in
  [2026-12-01-1626](ai-sessions/2026-12-01-1626-readme-setup-and-case-study-review.txt), plus tests
  added for later features). Bug fixes required a failing test before applying the fix (e.g.,
  `Store.Retry` running as `scc_app`, `CheckPiece` rejecting unset campaign variables and URLs).
- **Tenancy and static-analysis gates (`make lint`):** Postgres schema inspection tests checking
  `information_schema` and `pg_policies` for RLS on every tenant table, cross-tenant leak tests per
  store/endpoint, `golangci-lint v2` (`depguard`, `forbidigo`, `importas`, `revive`, `exhaustive`,
  `gosec`, `errorlint`), `make config-docs`, and frontend typecheck + i18n key parity / raw-text
  checks.
- **Live Claude API benchmark and eval suite (`make eval`):** Measured Opus 5.5, Sonnet 5.5, and
  Haiku 5.5 on plan + content tasks (`$0.045` total spend), then ran `test/eval/cases.json` against
  both the mock LLM and real `claude-sonnet-5-5` (`171/171` checks passing across TR/EN briefs,
  3-step revision chains, prompt-injection attempts, `within` spend windows, free-text cities, and
  channel fallback;
  [2026-12-01-1156](ai-sessions/2026-12-01-1156-llm-integration-test-scenarios.txt)).
- **Clean-clone stack, browser automation, DB inspection, and CI:** Verified clean-clone setup
  (`cp .env.example .env && docker compose up`), `make smoke`, `make e2e` (Playwright), live
  browser walkthroughs in Dia/Chrome with GIF recordings (catching the `coupon_code` leak, chart
  resize bug, and approval UX issues), direct SQL verification that `first_available` never wrote two
  sent-path messages for one customer, and GitHub Actions CI (`test`, `lint`, `web`, Docker image
  builds, and compose + Playwright smoke;
  [2026-12-01-1856](ai-sessions/2026-12-01-1856-last-ci-run-failure.txt)).

### 6. Human Decisions

- **Model choice (Opus 5.5 rejected → Sonnet 5.5 chosen):** Despite AI recommending Opus 5.5 for
  quality, the `$0.045` benchmark showed all three models passed 7/7 and 5/5 checks while Sonnet 5.5
  was ~2× faster on plan extraction and ~60% cheaper ([decision 35](#35-claude-sonnet-55-for-both-calls-set-per-call)).
- **Turkish suffixes (Option A + B rejected → Option A only):** Rejected AI's ~150-line suffix
  filter engine (`{{ first_name | dative }}`) due to edge-case risks on foreign and common nouns;
  chose banning suffixes after placeholders and instructing rephrasing ([decision 11](#11-personalization-with-a-small-part-of-liquid)).
- **City targeting (81-province / world catalog rejected → free text):** Rejected maintaining a
  closed city catalog in favor of normalized free text (`rule.Fold`) so arbitrary cities work
  without bloating the prompt schema ([decision 40](#40-city-is-free-text-matched-ignoring-case-and-accents)).
- **Scope vs. 7-day deadline trade-offs:** Explicitly included all four case bonuses plus RBAC,
  quiet hours, natural-language revisions, and tenant-ready RLS isolation, while consciously cutting
  second-person approval, `piiguard`, a custom Go job queue, Prometheus/Grafana hosting, and
  unsubscribe outbox to protect core reliability.
- **Visual and stack choices:** Rejected AI's top conceptual pick ("Press Proof") in favor of a
  familiar customer-360 SaaS operations layout with neutral branding, and locked in Go `net/http` +
  `oapi-codegen`, `pgx`, `goose`, `Valkey`, `Caddy`, and `Bun` based on licensing, binary size, and
  maintainability trade-offs.

