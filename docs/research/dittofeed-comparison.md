# Dittofeed compared with Smart Campaign Composer

Research note comparing our specs (`FEATURES.md`, `DECISIONS.md`, `docs/*.md`) with
[Dittofeed](https://github.com/dittofeed/dittofeed), an open-source customer engagement platform
(MIT, TypeScript). Dittofeed facts come from the repository at commit `9127793` (2026-10-12) and from
docs.dittofeed.com. The docs site is built from `packages/docs/` in the same repository, and the pages
cited were checked to resolve. Bracketed keys such as **[S4]** point to the [Sources](#sources) list.
Where something could not be verified, the text says so.

## Summary

Dittofeed is a general-purpose engagement platform. It has user journeys and broadcasts, segments
that are computed continuously in ClickHouse, and Temporal as its durable execution engine. We are
building a single-purpose composer. In our design an LLM turns a brief into a campaign that is checked
and approved, and each campaign is a one-off send. The most important differences are:

1. **Segments are computed in different ways.** Dittofeed keeps every segment and user property up to
   date incrementally. It stores partial aggregate states per segment node in ClickHouse, and a Temporal
   scheduler polls for new events (default every 2 min). That code is about 4.8k lines of
   implementation and 9.3k lines of tests. We evaluate rules on demand against a feature table and
   freeze the result once. Dittofeed's broadcasts do **not** freeze membership. They recompute the
   segment once at the start, then page through live assignments. Duplicate sends are prevented by
   checking the last 24 h of deliveries.
2. **Duplicate events are handled differently.** Dittofeed's event table is a plain MergeTree. Every
   aggregate it computes is safe to repeat: `uniq(message_id)` for counts, `argMax` for latest values.
   Our feature table is fed by a materialized view on a ReplacingMergeTree, so **duplicate events are
   counted twice** in `total_orders` and `total_spent`. This is a correctness gap in our spec.
3. **Sending safeguards are mostly stronger in our design.** We have a unique key per
   campaign × customer × channel, provider idempotency keys, a shared per-channel rate limiter,
   circuit breakers and quiet hours. Dittofeed has a per-broadcast throttle (the workflow sleeps between
   batches), Temporal activity retries and a pause-on-error option. It has no quiet hours. Its
   frequency-cap node exists in the type definitions but is not implemented. Its per-recipient-timezone
   scheduling is also unimplemented in the open-source code.
4. **Dittofeed is ahead on consent and the feedback loop.** Its subscription groups are explicitly
   opt-in or opt-out, and the unsubscribe and preference links are signed. Delivery, open and click
   webhooks come back as ordinary events, so engagement can drive segments and journeys.
5. **Tenancy and AI differ.** Dittofeed models workspaces everywhere with a `workspace_id` column,
   enforced in application code. Multi-tenant sign-in is in the closed-source edition. There is no
   LLM feature in the code; it is a roadmap item. Our LLM composer has no counterpart there.

---

## 1. Overall architecture

| Topic | Dittofeed | Ours | What we can learn / risk |
|---|---|---|---|
| Processes | `api` (Fastify 4), `dashboard` (Next.js 13), `worker` (Temporal worker), `admin-cli`. `lite` bundles api, dashboard and worker into one process [S1][S2][S3] | `api`, `sender`, `segmentation` (Go) plus mocks, simulator, seed and Caddy/Vue | Their `lite` image shows that a single-process mode makes self-hosting easier. We don't need one: Compose already starts everything with one command |
| Durable execution | Temporal. Every broadcast is a workflow. Every user × journey is a workflow (`user-journey-{userId}-{journeyId}`). Pause, resume and cancel are workflow signals. Delays are durable timers [S5][S9] | River jobs in Postgres; dispatch state machine; snooze for waits | Temporal gives replay, timers and signals for free, but it is a heavy dependency (its own server, its own Postgres schema). River fits our scope. Pausing by snoozing jobs is equivalent to their signal plus `condition()` |
| Datastores | Postgres: resources, config, Temporal persistence. ClickHouse: events, computed state, assignments. Optional Kafka (Redpanda) write mode. Optional blob storage [S1][S4][S6] | Postgres (`api`, `sender` + River); ClickHouse (customers, events, features, consent, snapshots); Valkey (rate limiter, pub/sub, cache) | Same split between Postgres and ClickHouse. Their docs say assignments are copied back to Postgres for row-wise reads [S4]. The roadmap marks "Deprecate Postgres user property & segment assignments" as done [S1], and the code now only deletes `SegmentAssignment` rows [S16]. **The docs are out of date there.** Our docs-from-code rule (F16) is meant to prevent exactly this |
| Ingestion buffer | `WRITE_MODE=ch-async` (default): ClickHouse `async_insert` + `wait_for_async_insert`; `kafka`: ClickHouse Kafka engine with a materialized view [S6][S7] | Direct batched insert (`INGEST_MAX_BATCH` 10000) | **Risk:** many small inserts (simulator at 20 events/s) create too many ClickHouse parts. See R4 |
| Deployment | Docker Compose, Helm chart, Render, CloudFormation [S8] | Docker Compose, distroless images | Nothing to adopt within the case study |

## 2. Data model and event ingestion

| Topic | Dittofeed | Ours | What we can learn / risk |
|---|---|---|---|
| API shape | Compatible with Segment: `identify`, `track`, `page`, `screen`, `group`, `alias`, `batch`; authenticated by a write key per workspace [S10] | Batched events (`cart_add`, `purchase`, …) and consent changes; numeric `customer_id` | Ours is narrower on purpose. Its numeric ids fit Roaring bitmaps (D5) |
| Event storage | `user_events_v2`: a plain **MergeTree** ordered by `(workspace_id, processing_time, user_or_anonymous_id, event_time, message_id)`. The raw JSON is kept in `message_raw`; typed columns are derived with `DEFAULT JSONExtract…`. A bloom-filter index on `message_id` [S11] | `events` ReplacingMergeTree by `event_id`; `customers` ReplacingMergeTree; fixed columns | Keeping the raw JSON lets them add fields later without migrations. We don't need that for a fixed catalog |
| Event idempotency | `messageId` is documented as the "idempotency key for safe retries" [S12]. Duplicates stay in the table; each aggregate removes them itself: `uniqState(message_id)` for counts, `argMaxState(value, event_time)` for latest values [S13] | `event_id` is deduplicated by ReplacingMergeTree **at merge time**. `customer_features` is an AggregatingMergeTree **fed by a materialized view** | **Gap:** a materialized view fires on every inserted block, before any merge. A repeated `event_id` is therefore added again to `total_orders` and `total_spent`. F12's "duplicates are ignored" does not hold for features. Latest timestamps (`max`) are safe to repeat; counts and sums are not. See R1 |
| User attributes | User properties are computed values: Trait (latest `identify` trait), Performed (latest `track` property), AnyOf, Id, AnonymousId, File [S14] | A fixed catalog of fields and variables (`internal/segmentation/catalog`) | Their properties are configured by users. Ours are fixed in code because the LLM schema is generated from them. That is the right trade-off for LLM safety |
| Event-time vs processing-time | Incremental work uses `processing_time` watermarks ("periods" in Postgres), so late-arriving events are still processed [S13][S15] | `as_of` parameter; windows applied at query time on the feature table | Our query-time windows avoid the watermark problem entirely |

## 3. Segmentation

| Topic | Dittofeed | Ours | What we can learn / risk |
|---|---|---|---|
| Definition format | `{ entryNode, nodes[] }`: a flat list of nodes with ids that refer to each other. Node types: Trait, And, Or, Performed, LastPerformed, Broadcast, SubscriptionGroup, SubscriptionGroupUnsubscribed, Email, Manual, RandomBucket, KeyedPerformed, Everyone, Includes. Operators: Within, Equals, HasBeen, NotEquals, Exists, NotExists, GreaterThanOrEqual, LessThan, AbsoluteTimestamp [S12][S17] | A nested `and`/`or`/`not` tree; at most depth 3 and 20 conditions; fields and operators from the catalog | They have **no `Not` node**: negation lives in operators (`NotEquals`, `NotExists`) and in `times`/`timesOperator`. Their Performed node (event + count + window + property filters) is far more expressive than our fixed features. We can't express "purchased at least 3 times in 30 days" without adding a feature. That is acceptable, and it is listed in D4 |
| Computation | Incremental and continuous. Each node has its own `state_id`. Partial states (`argMax`, `uniq`, `groupArray`) go to `computed_property_state_v3` (AggregatingMergeTree), are resolved into `resolved_segment_state`, then into `computed_property_assignments_v2` [S11][S13] | On demand: one compiled `SELECT` over `customer_features_v`; frozen once at send time | **Confirms D4.** Their approach is needed for journeys that react to segment entry. That is not our use case, and the cost is large (about 14k lines of implementation and tests [S13]) |
| Real-time vs periodic | A Temporal queue workflow with per-workspace items; scheduler every 10 s; default compute interval 120 s; queue concurrency 30 [S15][S18] | Live query per preview (cached 60 s), with a target p95 under 1 s | Ours is fresher for previews. They get pre-computed membership for any number of saved segments |
| Keeping ClickHouse fast | `workspace_id` first in every ORDER BY; `LowCardinality` ids; partitions by workspace and year; minmax and bloom-filter skip indexes; `processing_time` lower bounds so work is incremental; per-client `max_execution_time` and `max_memory_usage`; a concurrency limit on read queries (`readQueryConcurrency` 10) [S11][S13][S19] | Feature table (one row per customer); read-only user; per-query time, row and memory limits; preview concurrency limit; cache by rule hash | Similar limits. We also have a read-only user; they don't appear to have one (none found in the client setup [S19]) |
| SQL safety | `ClickHouseQueryBuilder` turns user values into query parameters. Generated ids (UUIDs) are put directly into the SQL text [S13][S19] | Every value is a parameter; column names come only from catalog constants; LLM output never reaches the SQL text | Ours is stricter, which suits the LLM threat model |
| Membership storage | `computed_property_assignments_v2` (ReplacingMergeTree, one boolean per user × segment). `processed_computed_properties_v2` records which side effects (journey signals, integrations) have run, so retries repeat only pending work [S11] | A Roaring bitmap snapshot per campaign × channel (`groupBitmapState`), read page by page | Their "processed" ledger and our message unique key solve the same exactly-once problem in different places |
| Manual / CSV segments | Manual node (CSV upload) [S17] | Not in scope | Future idea only |

## 4. Messaging

| Topic | Dittofeed | Ours | What we can learn / risk |
|---|---|---|---|
| Templates | Liquid (`liquidjs`, `strictVariables: true`). Email is MJML or a low-code editor (`emailo`). Custom tags: `unsubscribe_link`, `unsubscribe_url`, `subscription_management_link`, `view_in_browser_url`; a `markdown` filter [S20][S21] | A Liquid subset (`{{ var }}`, `default`); no loops or conditions; fixed email layout; length checked at maximum variable length | Their strict-variables setting matches our "catalog variables only" rule. Built-in tags for the unsubscribe URL are a clean pattern; see R2 |
| Channels and providers | Email (SendGrid, SES, Postmark, Resend, Mailchimp, SMTP, Gmail), SMS (Twilio, SignalWire), mobile push (FCM), webhook [S22][S23] | SMS and email, mock provider | Nothing to adopt now |
| Broadcasts vs journeys | Broadcast v2: segment + template + subscription group + config (`rateLimit`, `batchSize` default 100, `errorHandling`, `defaultTimezone`, `useIndividualTimezone`); states Draft, Scheduled, Running, Paused, Completed, Cancelled, Failed. Journeys: node graph (delay, wait-for, segment split, random cohort, message, exit) [S5][S24][S25] | One-off campaigns only (dispatch states scheduled, freezing, sending, paused, completed, cancelled, failed) | The broadcast lifecycles are almost identical, which is a good sign |
| Membership at send time | Recompute the broadcast segment once, then page through **live** assignments by `user_id` cursor. Skip users who received this broadcast **in the last 24 h** [S5] | Freeze once with a fixed `as_of`; page through the bitmap; unique `(campaign, customer, channel)` | **Confirms D12.** Their 24 h window means a send that runs past 24 h could message someone twice. Our unique key has no such window |
| Scheduling | A durable Temporal timer until `scheduledAt` in `defaultTimezone`. `useIndividualTimezone` (send at a local time per recipient) is modelled, but `computeTimezones` throws "Not implemented" [S5] | River job at `send_at`; quiet hours in the recipient's time zone | Sending at a local time per recipient is a common request; see R7. Their journey "Localized delay" picks the user's time zone in this order: `timezone` property → `latLon` → default → UTC [S26] |
| Quiet hours | Not found in source or docs (searched for "quiet") | Per channel, recipient time zone, messages held | Ours is more complete |
| Rate limiting | Per broadcast: the workflow sleeps `messagesSent / rateLimit` seconds minus the batch duration. There is no shared per-channel or per-provider limiter. `RateLimitNode` (frequency cap) is defined, but the journey runner logs "un-implemented" and exits [S5][S9][S27] | Shared GCRA per channel in Valkey across all workers | Ours protects the provider when several campaigns run at once; theirs does not. An optional rate **per campaign** (to spread load on landing pages) would be a small addition; we don't recommend it now |
| Retries and errors | Temporal activity retries (journeys: `retryCount` default 3; broadcasts: `broadcastSendMessagesMaxAttempts`). Results are classified as `MessageFailure` (not retryable), `BadWorkspaceConfiguration` (not retryable) or `MessageSkipped`. Broadcasts can `PauseOnError` or `SkipOnError` [S5][S9][S28][S29] | Three error classes (temporary, permanent for one recipient, systemic); backoff with random spread; `Retry-After`; circuit breaker; deadline per message | Their "bad configuration → pause" matches our systemic class. They have no breaker and no `Retry-After` handling (neither found) |
| Idempotency | Deterministic ids: broadcast `messageId = uuidv5(userId-broadcastId, workspaceId)`; journey `uuid4()` inside a workflow (replay gives the same value). Webhook channel sends a `df-message-id` header. No idempotency key sent to email/SMS providers was found [S5][S9][S28] | `message_id` + generation as the provider idempotency key; unique key in the database | Deterministic UUIDv5 ids can be recomputed without a database lookup. Our generation counter is better for manual retries after a clear rejection |
| Delivery events | Provider webhooks (SendGrid, SES, Resend, Postmark, Mailchimp, Twilio) are turned into **internal track events** (`DFEmailDelivered`, `DFEmailOpened`, `DFSmsFailed`, …) with deterministic ids (`uuidv5(event:sg_message_id)`) and stored in the event stream. Webhook signatures are verified [S28][S30][S31] | Callbacks stored in the sender's `provider_events` (unique provider event id); stats in Postgres | **Learning:** because delivery events go back into the event stream, segments can use engagement ("opened last campaign") and bounces can lead to suppression; see R6 |

## 5. Consent and subscription management

| Topic | Dittofeed | Ours | What we can learn / risk |
|---|---|---|---|
| Model | Subscription groups per channel, typed **OptIn** or **OptOut**, each backed by an internal segment. A user without a computed state is **not** subscribed to an OptIn group [S32][S33] | Consent per customer × channel in ClickHouse (ReplacingMergeTree, latest wins); eventually consistent | **Gap:** our spec does not say what happens when a customer has no consent row. For marketing messages, Turkish law (6563, enforced through İYS) expects prior consent, so "no row" should mean "no consent"; see R2 |
| Changes | Programmatic changes are `DFSubscriptionChange` track events and take effect **asynchronously**. The hosted preference page changes state **synchronously** [S32] | Consent events go through segmentation and take effect once stored in ClickHouse; checked again after `CONSENT_RECHECK_AFTER` | Their split is useful: an unsubscribe a person clicks should take effect at once, while bulk imports can wait |
| Unsubscribe links | Signed links (backend-generated hash) to a public page; Liquid tags render them; the page needs no sign-in [S21][S32] | "Unsubscribe link in the footer" and SMS opt-out text are mentioned (llm.md), but there is **no endpoint, signing scheme or flow** | **Gap:** see R2 |
| Enforcement at send | Subscription state is checked per batch at send time; skipped users get `DFMessageSkipped` with reason `SubscriptionState` or `MissingIdentifier` [S5][S31] | Checked when members are read; checked again for messages that waited; `skipped` state | We have no defined reason for a missing or invalid contact; see R3 |

## 6. Multi-tenancy (workspaces)

| Topic | Dittofeed | Ours | What we can learn / risk |
|---|---|---|---|
| Model | A `Workspace` table with `type` (Root, Parent, Child), `parentWorkspaceId`, `externalId`, `status` (Active, Paused, Tombstoned) [S16] | Single tenant (not stated in the specs) | Insider is a multi-tenant SaaS product, so reviewers will ask. See R5 |
| Postgres isolation | `workspaceId` on every resource table, with foreign keys (`ON DELETE CASCADE`) and unique keys that include it (for example `(workspaceId, name)` on Segment). Every query filters by workspace in code. No row-level security found [S16] | — | A tenant id as the leading column of each unique key is the minimum. Postgres row-level security would be stronger than what they do |
| ClickHouse isolation | Shared tables; `workspace_id` first in ORDER BY and in PARTITION BY on large tables; no row policies found [S11] | — | A tenant id as the leading sort key keeps each tenant's scans small. Roaring bitmaps per tenant would be unchanged |
| Auth | Modes: anonymous, single-tenant (shared password), multi-tenant (OIDC; **closed-source edition only**). Roles: Admin, WorkspaceManager, Author, Viewer [S16][S34][S35] | Email and password sessions; permission-based RBAC; channel permissions per user | Our RBAC is finer than their four roles (channel permissions, `contact.unmask`) |

## 7. A/B testing and localization

| Topic | Dittofeed | Ours | What we can learn / risk |
|---|---|---|---|
| Variant assignment | Journey `RandomCohortNode` (percent per child; a random number drawn deterministically inside the workflow, not a hash of the user). `RandomBucket` segment node (hash of the user id) [S9][S36] | Hash of campaign id + customer id; the same variant on every channel; up to 10 variants with weights | A hash of the user id alone (RandomBucket) puts the same users in the same bucket in every test. Including the campaign id, as we do, avoids that |
| Results | No built-in comparison of variants was found; their docs suggest using random buckets to "test the impact" [S36] | Dashboard compares variants on sent, delivered, failed, opened and clicked, with group sizes | A holdout or control group (a variant that is not sent) would let us measure lift. Not ranked; future work |
| Localization | A default `language` user property exists [S14]. No per-language template variants or fallback were found in the source or docs | Content per language, fallback language, formatting per language | Ours is ahead. Nothing to adopt |

## 8. AI and LLM features

| Topic | Dittofeed | Ours | What we can learn / risk |
|---|---|---|---|
| Status | "LLM integration: generation of journeys, segments, and templates" is on the 2024 and 2025 roadmaps as **not started** (`[ ]`) [S1][S37]. No LLM SDK dependency in any `package.json` and no LLM code found | Brief → plan, content generation, checks, retries, evaluation set, `llm_calls` log | Nothing to compare. If they build it, their segment format (flat nodes with ids and a TypeBox schema) is a ready-made JSON Schema target, much like our catalog-generated schema |

## 9. Observability, testing and code organization

| Topic | Dittofeed | Ours | What we can learn / risk |
|---|---|---|---|
| Telemetry | OpenTelemetry SDK (OTLP gRPC traces and metrics); `withSpan` around sends and computations; an optional Compose profile `otel` with collector, Prometheus and Grafana; optional HyperDX log export; Temporal UI profile [S2][S38] | Prometheus `/metrics`, health, version; request id carried between services; no tracing | Tracing across api → sender → segmentation is the main missing piece; see R8. A queue UI is cheap: River ships `riverui`, the counterpart of Temporal UI (we have not checked how it fits our setup) |
| Tests | Jest. Integration tests run against real ClickHouse and Postgres (global setup creates the ClickHouse tables and runs Drizzle migrations), with a Temporal test environment. A very large suite for incremental computation. The "Testing SDK" for journeys is documented as **Coming Soon** [S39][S40] | Table-driven unit tests, golden tests for the SQL compiler, testcontainers integration tests, LLM evaluation set, end-to-end smoke test in CI | Comparable rigour. Their journey tests run with simulated time; our deterministic `as_of` serves the same purpose |
| Code layout | Yarn workspaces monorepo: `backend-lib` (all domain and infrastructure logic, very large single files, for example `messaging.ts` about 2.8k lines), `isomorphic-lib` (TypeBox schemas shared by frontend and backend), one package per app; CI workflow per package [S2][S41] | One Go module; packages by domain concept; adapters at the edges; depguard rules; OpenAPI-generated contracts | Their shared TypeBox schemas do the job of our OpenAPI generation. Our dependency rules keep boundaries clearer than their single `backend-lib` |
| Config | Environment config resolved in `backend-lib/src/config.ts` [S18] | Environment variables + stage defaults; prod refuses mocks; docs generated from structs | Similar |

---

## Recommendations

Ordered by priority. Effort: S is at most half a day, M is 1–2 days, L is more than 2 days.

### Worth doing within the 7-day case study

1. **Make customer features safe against duplicate events.** *(M)*
   - **What to change.** In `docs/architecture.md` (data model) and F12, stop relying on
     ReplacingMergeTree to deduplicate the aggregates. Use states that are safe to repeat:
     - `argMax`/`max` for latest timestamps;
     - `uniqExactState(event_id)` with a type filter for `total_orders`;
     - a sum over deduplicated events for `total_spent`, either from a small per-event table queried
       with `FINAL`, or a dedup step in intake keyed by `event_id`.

     Also read `consent` with `argMax`/`FINAL`. Add an integration test: send the same batch twice and
     the features must not change.
   - **Why.** A materialized view sees every inserted block before ReplacingMergeTree merges anything,
     so a repeated `event_id` today inflates `total_orders` and `total_spent`, and segment counts drift.
     Dittofeed solves this with `uniqState(message_id)` and `argMaxState` [S13].
2. **Specify consent defaults and an unsubscribe flow.** *(S–M)*
   - **What to change.** Add a section to F12 and F9:
     - a customer with no consent row for a channel has **no** marketing consent;
     - unsubscribe links in emails are HMAC-signed (`customer_id`, channel, campaign) and handled by
       a public endpoint;
     - the endpoint records the opt-out in segmentation **and** writes a suppression row the sender
       checks before every send, so the opt-out applies at once, without waiting for ClickHouse;
     - SMS opt-out keywords are treated the same way through the mock provider callback.
   - **Why.** The specs mention an unsubscribe link but define no endpoint, signature or effect, and
     legally the default state is the most important question. Dittofeed's opt-in/opt-out groups, its
     signed links, and its synchronous page versus asynchronous events are a proven model [S32][S33].
3. **Add skip reasons, including a missing contact.** *(S)*
   - **What to change.** Extend the message state `skipped` with a `reason` (`no_consent`,
     `missing_contact`, `invalid_contact`, `suppressed`). Count them in `scc_messages_final_total` and
     show them on the dashboard and in the failed-recipients CSV.
   - **Why.** Customers with consent but no phone or email are common. Without a reason they look like
     a bug. Dittofeed separates `SubscriptionState` from `MissingIdentifier` [S31].
4. **Use ClickHouse async inserts (or buffer in the simulator) for event intake.** *(S)*
   - **What to change.** Set `async_insert=1, wait_for_async_insert=1` on the intake connection, or
     make the simulator send batches (for example every 500 ms). Document it in `configuration.md`.
   - **Why.** At 20 events/s with one event per request, every request becomes a ClickHouse part, and
     too many parts slows merges and queries. Dittofeed's default write mode is exactly this setting
     [S6][S7].
5. **Record the tenancy decision.** *(S, documentation only)*
   - *Update: superseded by DECISIONS.md 32, which makes the design tenant-ready (tenant in the URL,
     Postgres row-level security, two seeded tenants) rather than single-tenant.*
   - **What to change.** Add a DECISIONS entry: single tenant for the case study. Describe how it
     would extend:
     - `tenant_id` as the first column of every Postgres unique key and of ClickHouse ORDER BY and
       PARTITION BY;
     - optionally Postgres row-level security;
     - rate-limiter buckets per tenant × channel;
     - provider credentials per tenant.
   - **Why.** Insider is multi-tenant, so reviewers will ask. Dittofeed shows the usual shape
     (`workspace_id` on every table, first in every sort key) and its weak point (isolation enforced
     only in application code) [S11][S16].

### Future work

6. **Feed delivery and engagement events back into segmentation.** *(M)*
   - **What to change.** The sender forwards `delivered`, `bounced`, `opened` and `clicked` to the
     segmentation intake as events (ids derived from the provider event id). Add catalog features such
     as `last_email_open_at` and `hard_bounced`.
   - **Why.** It allows rules like "opened in the last 30 days", automatic suppression of bounced
     addresses, and later frequency capping. Dittofeed's internal events show the pattern [S31].
7. **Send at a local time per recipient.** *(M)*
   - **What to change.** Add a schedule mode "at 10:00 in each recipient's time zone". At fan-out,
     group recipients by time zone and give each group its own release time, reusing the time-zone
     handling from quiet hours.
   - **Why.** Marketers often ask for this. Dittofeed models it (`useIndividualTimezone`) but has not
     implemented it in the open-source code [S5], so the problem is known to be harder than it looks.
8. **Add distributed tracing (OpenTelemetry) and a queue UI.** *(M)*
   - **What to change.** Use OTel spans across api → sender → segmentation and around provider and
     LLM calls, carrying the request id. Add an optional Compose profile with a collector, and
     `riverui` for River jobs.
   - **Why.** Metrics show that something is slow; traces show which hop is slow. Dittofeed wraps
     sends and computations in spans and ships an `otel` profile [S38].

Not recommended: copying Dittofeed's incremental computation of computed properties. It is the right
design for continuously updated journey segments, but D4 (on-demand evaluation plus a frozen
snapshot) fits campaigns built from a brief, and their implementation is about 14k lines including
tests [S13].

---

## Sources

Repository files are at commit `91277939a9afcee797ab2562025f6b02d823b00c`. The URL prefix is
`https://github.com/dittofeed/dittofeed/blob/91277939a9afcee797ab2562025f6b02d823b00c/`.

| Key | Source |
|---|---|
| S1 | `README.md` (feature list, roadmap Q4 2024–Q3 2025, open-source vs closed-source edition note) |
| S2 | `docker-compose.yaml` (services: dashboard, api, worker, lite, admin-cli, temporal, postgres, kafka/redpanda, clickhouse, otel-collector, prometheus, grafana profiles) |
| S3 | `packages/*/package.json` (Fastify 4.23.2, Next 13.5.6, Temporal 1.14.1, @clickhouse/client 1.11.1, drizzle-orm, liquidjs, TypeBox) |
| S4 | `packages/docs/contributing/architecture.mdx`, https://docs.dittofeed.com/contributing/architecture |
| S5 | `packages/backend-lib/src/broadcasts/broadcastWorkflowV2.ts` (signals l.18–20, segment recompute l.166, rate-limit sleep l.240, scheduling and time zones); `broadcasts/activities.ts` (`computeTimezones` throws l.65, `uuidV5` message id l.158, 24 h delivery dedup l.182, subscription filtering, `PauseOnError` l.420); `broadcasts/lifecycle.ts` (workflow id, `WorkflowExecutionAlreadyStartedError`) |
| S6 | `packages/docs/deployment/self-hosted/write-modes.mdx`, `write-modes/kafka.mdx`, https://docs.dittofeed.com/deployment/self-hosted/write-modes |
| S7 | `packages/backend-lib/src/userEvents.ts` (l.77–78 `async_insert`, `wait_for_async_insert`; write-mode switch), `src/config.ts` l.545 (default `ch-async`) |
| S8 | `packages/docs/deployment/self-hosted.mdx`, `deployment/self-hosted/*.mdx`, `helm-charts/` |
| S9 | `packages/backend-lib/src/journeys/userWorkflow.ts` (workflow id l.146, `uuid4()` message id l.853, `sendMessageV2` retry l.955, RandomCohort l.1033, RateLimitNode not implemented l.1070) |
| S10 | `packages/docs/api-reference/endpoints/apps/{identify,track,batch,page,screen}.mdx`, `packages/docs/integrations/sources/api.mdx` |
| S11 | `packages/backend-lib/src/userEvents/clickhouse.ts` (`user_events_v2`, `computed_property_state_v3`, `computed_property_assignments_v2`, `processed_computed_properties_v2`, `resolved_segment_state`, index tables, Kafka engine table) |
| S12 | `packages/isomorphic-lib/src/types.ts` (`messageId` "idempotency key" l.3241; `SegmentOperatorType` l.232; `SegmentNodeType` l.331; `SegmentDefinition` l.594; `BroadcastV2Config` l.5994; `BroadcastErrorHandling` l.5960) |
| S13 | `packages/backend-lib/src/computedProperties/computePropertiesIncremental.ts` (4,817 lines; `computeState` l.3006 with `argMaxState`/`uniqState`/`groupArrayState` l.3129–3132; performed node uses `uniqValue: "message_id"` l.1958) and `computePropertiesIncremental.test.ts` (9,290 lines) |
| S14 | `packages/docs/resources/user-properties.mdx`, https://docs.dittofeed.com/resources/user-properties |
| S15 | `packages/backend-lib/src/computedProperties/periods.ts`, `computePropertiesQueueWorkflow.ts` |
| S16 | `packages/backend-lib/src/db/schema.ts` (`Workspace` l.97, `SegmentAssignment` l.449, `Segment` l.736, `DBRoleType` l.51, workspace enums l.86–95); `src/users.ts` (only deletes from `SegmentAssignment`) |
| S17 | `packages/docs/resources/segments.mdx`, `resources/segment-nodes/*.mdx`, https://docs.dittofeed.com/resources/segments |
| S18 | `packages/backend-lib/src/config.ts` (`computePropertiesInterval` 120 s l.680, queue concurrency 30, scheduler interval 10 s l.732, `readQueryConcurrency` 10) |
| S19 | `packages/backend-lib/src/clickhouse.ts` (`ClickHouseQueryBuilder` l.24; client settings `max_execution_time`, `max_memory_usage` l.150–165) |
| S20 | `packages/backend-lib/src/liquid.ts` (`strictVariables` l.49; tags l.160–234; `markdown` filter l.76) |
| S21 | `packages/docs/resources/templates.mdx`, `resources/templates/liquid-presets.mdx` |
| S22 | `packages/backend-lib/src/destinations/` (amazonses, fcm, mailchimp, postmark, resend, sendgrid, signalwire, smtp, twilio) |
| S23 | `packages/docs/integrations/channels/*.mdx`, https://docs.dittofeed.com/integrations/channels |
| S24 | `packages/docs/resources/broadcasts.mdx`, `resources/journeys.mdx`, `resources/journey-nodes/*.mdx` |
| S25 | `packages/isomorphic-lib/src/types.ts` (`BroadcastV2StatusEnum` l.6012, `RandomCohortNode` l.1231, `RateLimitNode` l.1040) |
| S26 | `packages/docs/resources/journey-nodes/delay.mdx`, https://docs.dittofeed.com/resources/journey-nodes/delay |
| S27 | Search of `packages/` for `quiet`, `rateLimit`, `throttl`, `circuit`, `breaker`: matches only in the broadcast workflow and the unimplemented `RateLimitNode` |
| S28 | `packages/backend-lib/src/messaging.ts` (`isNonRetryableError` l.2525; `df-message-id` header l.2297; metadata tags) |
| S29 | `packages/docs/guide/internal-events.mdx` "Retries" section |
| S30 | `packages/api/src/controllers/webhooksController.ts` (SendGrid signature headers; SES, Resend, Postmark, Mailchimp, Twilio routes); `packages/backend-lib/src/destinations/sendgrid.ts` (`uuidv5` event ids l.130) |
| S31 | `packages/docs/guide/internal-events.mdx`, https://docs.dittofeed.com/guide/internal-events |
| S32 | `packages/docs/resources/subscription-groups.mdx`, https://docs.dittofeed.com/resources/subscription-groups |
| S33 | `packages/backend-lib/src/subscriptionGroups.ts` (`inSubscriptionGroup` l.83: no state + OptIn → not subscribed) |
| S34 | `packages/docs/deployment/self-hosted/auth-modes.mdx`, `auth-modes/multi-tenant.mdx`, https://docs.dittofeed.com/deployment/self-hosted/auth-modes/multi-tenant |
| S35 | `packages/docs/dittofeed-ee.mdx` |
| S36 | `packages/docs/resources/segment-nodes/random-bucket.mdx`, https://docs.dittofeed.com/resources/segment-nodes/random-bucket |
| S37 | `packages/docs/guide/roadmap.mdx` (2024 roadmap, LLM integration Q3 not started) |
| S38 | `packages/backend-lib/src/openTelemetry.ts` (OTLP trace and metric exporters, `withSpan`), `otel-collector-config.yaml`, `prometheus.yaml` |
| S39 | `jest.config.js`, `packages/backend-lib/test/globalSetup.ts`, `test/temporal.ts` |
| S40 | `packages/docs/guide/testing.mdx` ("Coming Soon") |
| S41 | `.github/workflows/*-ci.yaml`, `AGENTS.md` |

**Not verified:**
- whether the closed-source edition adds row-level isolation, quiet hours or a frequency cap;
- whether Dittofeed Cloud runs features that differ from the open-source code;
- how `riverui` fits our Compose setup.
