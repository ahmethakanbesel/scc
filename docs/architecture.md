# Architecture

Three Go services do the work: **api** handles the browser, campaigns and the LLM; **sender** sends
messages; **segmentation** owns customer data and answers segment queries. The reasons for each choice
are in [DECISIONS.md](../DECISIONS.md).

## Services and data

```mermaid
flowchart LR
    browser([Browser]) --> web[web<br/>Caddy + Vue]
    web -- /api --> api
    api -- HTTP --> segmentation
    api -- HTTP --> sender
    api -- Messages API --> llm[Claude API<br/>or mockllm]
    sender -- HTTP --> segmentation
    sender -- HTTP --> provider[mockprovider]
    provider -- callbacks --> sender
    simulator -- events --> segmentation
    segmentation -- produce --> kafka[(Kafka)]
    kafka -- Kafka engine --> ch

    api --- pgapi[(Postgres<br/>db: api + River)]
    sender --- pgsender[(Postgres<br/>db: sender + River)]
    segmentation --- ch[(ClickHouse)]
    api --- valkey[(Valkey)]
    sender --- valkey
    segmentation --- valkey
```

| Service | Responsibility | Owns | Exposed to |
|---|---|---|---|
| **api** | Sign-in, RBAC, campaigns, plan extraction and content generation, approval, settings, audit, live updates to the browser | Postgres `api`: users, roles, sessions, campaigns, content, settings, audit log, `llm_calls`, idempotency records | Browser (through Caddy) |
| **sender** | Dispatches, scheduling, freezing and fan-out, delivery workers, retries, circuit breakers, rate limiting, quiet hours, delivery callbacks, stats | Postgres `sender`: dispatches, messages, attempts, callbacks, stats, River jobs | api, mockprovider (callbacks) |
| **segmentation** | Catalog, rule checking, reach preview, frozen segments, event and consent intake (appended to Kafka, consumed by ClickHouse) | ClickHouse: customers, events, feature table, consent, snapshots; Kafka topics `scc.events`, `scc.events.historical`, `scc.consent` | api, sender, simulator |
| **mockprovider** | Imitates an SMS/email provider: faults, latency, 429, idempotency, callbacks | In memory | sender |
| **mockllm** | Imitates the Claude Messages API, streaming included | Embedded scenarios | api |
| **simulator** | Produces events and opt-outs for the demo | — | — |
| **seed** | One-shot: customers, events, consent, users and roles | — | — |
| **web** | Caddy serving the Vue build and forwarding `/api` | — | Browser |

Valkey holds only data we can lose: the per-channel rate limiter, circuit breaker state (sender
processes fall back to local breakers), live-update messages and the preview cache.

## Main flows

### 1. Brief → plan → preview

```mermaid
sequenceDiagram
    actor M as Marketer
    participant A as api
    participant L as LLM
    participant S as segmentation
    M->>A: POST /campaigns (brief)
    A->>S: GET /catalog (cached: fields, variables, plan schema)
    A->>L: system prompt (rules + catalog + schema) + brief
    L-->>A: JSON plan
    A->>A: parse, JSON Schema check
    A->>S: POST /rules/validate (segment)
    alt invalid
        A->>L: errors with JSON paths (up to N retries)
    end
    A->>S: POST /preview (rule)
    S-->>A: reach per channel and language, samples
    A-->>M: plan + assumptions + unsupported + reach
```

### 2. Content generation (streamed)

One LLM call per language × variant, producing every channel in the plan. Calls run in parallel up to
`LLM_MAX_CONCURRENCY`. The api forwards text as it arrives to the browser over server-sent events,
then checks the complete piece: schema, character limits with every variable at its maximum length,
allowed placeholders. Failed pieces are retried with their errors, then left for manual editing.

### 3. Approve → launch → freeze → fan-out → deliver

```mermaid
sequenceDiagram
    actor M as Marketer
    participant A as api
    participant D as sender
    participant S as segmentation
    participant P as mockprovider
    M->>A: approve (Idempotency-Key)
    M->>A: launch now / at time
    Note over A: one transaction: campaign launched + handover job (outbox)
    A-->>M: 200 launched (handing over)
    loop River job with backoff until accepted
        A->>D: POST /dispatches (key = campaign id, frozen content)
    end
    A->>A: store dispatch id
    Note over D: at scheduled time (River job)
    D->>S: POST /snapshots (campaign id, rule, as_of)
    S-->>D: 202 running
    loop River job with backoff
        D->>S: GET /snapshots/{id}
    end
    loop each page (with a channel fallback, the same page of every channel, DECISIONS.md 41)
        D->>S: GET /snapshots/{id}/members?channel&after&limit
        S-->>D: customers with consent, contact, language, timezone, variables
        D->>D: one transaction: message rows (ON CONFLICT DO NOTHING) + tenant has work + cursor
    end
    loop feeder, every FEEDER_INTERVAL
        D->>D: fill the ready queue round robin across tenants (jobs + admitted_at)
    end
    loop each message job
        D->>D: quiet hours? breaker open? consent stale? rate limit
        D->>P: send (Idempotency-Key = message id + generation)
        P-->>D: accepted / 429 / 5xx / 4xx
        P-->>D: callback: delivered / failed / opened / clicked
    end
    A->>D: GET /dispatches/{id} every second while the dashboard is open
    A-->>M: server-sent events (counts computed from the messages)
```

### 4. Pause, resume, cancel

The api forwards the request to the sender's dispatch. Pausing stops fan-out at its cursor and stops
workers from taking that dispatch's jobs (they are snoozed). Resuming continues from the cursor.
Cancelling marks remaining messages cancelled.

### 5. Manual retry of failed recipients

The api forwards selected message ids to the sender. "Retry all" on the Live page selects every `dead`
message (unknown outcome, out of attempts or time); `failed` ones (rejected by the provider) are only
retried when picked by hand. Each message runs consent, quiet hours and rate limits again. Clearly rejected messages get a new idempotency key generation; unknown outcomes keep the
same key.

## State machines

### Campaign (api)

```mermaid
stateDiagram-v2
    [*] --> draft
    draft --> ready: plan and content pass checks
    ready --> draft: tone, values or variants changed (content out of date)
    ready --> approved: approve
    approved --> ready: content edited
    approved --> launched: launch now / schedule
    draft --> cancelled
    ready --> cancelled
    approved --> cancelled
    launched --> [*]
    cancelled --> [*]
```

After launch, the sending lifecycle belongs to the sender's dispatch. The UI shows both.

### Dispatch (sender)

```mermaid
stateDiagram-v2
    [*] --> scheduled
    scheduled --> freezing: start time reached
    scheduled --> cancelled
    freezing --> sending: snapshot ready
    freezing --> failed: snapshot failed after deadline
    sending --> paused: pause / systemic error
    paused --> sending: resume
    sending --> completed: all messages final
    sending --> cancelled
    paused --> cancelled
```

### Message (sender)

```mermaid
stateDiagram-v2
    [*] --> queued
    queued --> sending
    sending --> sent: provider accepted
    sending --> retrying: temporary error
    retrying --> sending
    sending --> failed: permanent for this recipient
    retrying --> dead: attempts or deadline used up
    queued --> skipped: no consent, missing or invalid contact, suppressed, reached on an earlier channel
    queued --> cancelled
    sent --> delivered: callback
    sent --> undelivered: callback
    failed --> queued: manual retry
    dead --> queued: manual retry
```

Waiting for quiet hours, `Retry-After` or an open breaker keeps a message in `queued` or `retrying`
without using up attempts.

### Snapshot (segmentation)

`running → ready | failed`. A snapshot stuck in `running` longer than `SNAPSHOT_STALE_AFTER` is
requested again by the sender; the fixed `as_of` makes the re-run produce the same members.

## Reliability mechanisms

| Concern | Mechanism |
|---|---|
| Duplicate messages | Unique key `(campaign, customer, channel)`; provider idempotency key; fan-out cursor |
| Double clicks and repeated requests | `Idempotency-Key` on state-changing endpoints; conditional state updates |
| Simultaneous edits | Optimistic locking with a `version` column (409 on conflict) |
| Temporary failures | Exponential backoff with random spread; `Retry-After`; durable River jobs |
| Provider outage | Circuit breaker per provider and channel, state shared in Valkey; jobs postponed without using attempts; admins can force it open or closed |
| Bad credentials | Systemic error class: dispatch paused, alert shown |
| Rate limit (100/s per channel) | GCRA limiter in Valkey shared by all workers |
| One tenant's large send | Feeder admits delivery jobs round robin across tenants into a short ready queue; launch, pause, polling and opt-outs have their own River queues (DECISIONS.md, 36) |
| Lost work between services | The durable caller (a River job in the api or sender) retries idempotent calls; launch is written with its handover job in one transaction (DECISIONS.md, 39) |
| Consent changes | No consent row means no consent; applied when members are read; checked again for messages that waited long; opt-outs written to `suppressions` and applied before the next provider call |
| LLM failures | SDK network retries; our retries for invalid output; LLM breaker; manual editing |
| Heavy segment queries | Feature table; read-only user; per-query limits; concurrency limit; cache |
| Shutdown | Graceful HTTP shutdown; tracked goroutines; River stops after in-flight jobs |
| Untrusted input (intake, callbacks, unsubscribe links) | Secret keys or HMAC signatures, size limits checked after decompression, per-event results, idempotency keys, rate limits, forward-only statuses (DECISIONS.md, 34) |
| Cross-tenant access | Tenant only from the URL or signed token; `InTenant` transactions; Postgres row-level security; compiler-added ClickHouse condition; schema and leak tests |

## Tenancy

The design is tenant-ready (DECISIONS.md, 32): tenants share tables, every tenant-owned row carries a
`tenant_id`, and dev and test seed two tenants.

```mermaid
flowchart LR
    url["/t/{tenant}/…"] --> mw[api middleware<br/>slug → tenant, membership check]
    mw --> ctx[tenant.ID in context]
    ctx --> tx["db.InTenant(ctx, id, fn)<br/>set_config('app.tenant_id')"]
    tx --> rls[(Postgres<br/>row-level security)]
    ctx --> tok[signed internal token<br/>carries the tenant]
    tok --> seg[segmentation<br/>compiler adds tenant_id]
    tok --> snd[sender<br/>InTenant per job]
    seg --> ch[(ClickHouse<br/>tenant_id first in sort key)]
```

- **Postgres:** `tenant_id` defaults to `app.current_tenant()` and leads every primary key; `ENABLE` +
  `FORCE ROW LEVEL SECURITY` with `USING` and `WITH CHECK`; composite foreign keys `(tenant_id, …)`;
  `scc_app` can't update `tenant_id`; a missing setting raises.
- **ClickHouse:** the compiler always adds `tenant_id = {tenant:UUID}`; intake takes the tenant from the
  token; customers are identified by `(tenant_id, customer_id)`.
- **Valkey and keys:** rate-limiter buckets, preview cache, live-update channels and idempotency keys
  are prefixed with the tenant.
- **Jobs:** River job arguments carry the tenant; the job runner wraps handlers in `InTenant`. Launches
  are River jobs with a start time, so nothing scans across tenants.

## Names

| Place | Value |
|---|---|
| Repository | `github.com/ahmethakanbesel/smart-campaign-composer` |
| Go module | `github.com/ahmethakanbesel/smart-campaign-composer` |
| Short prefix | `scc` |
| Binaries | `api`, `sender`, `segmentation`, `mockprovider`, `mockllm`, `simulator`, `seed` |
| Docker images | `scc-<binary>:<commit sha12>`, `scc-web:<commit sha12>` |
| Compose project | `scc` |
| Databases | Postgres `api` and `sender` (user `scc`); ClickHouse `scc` (users `scc_writer`, `scc_reader`) |
| Metrics | `scc_` prefix |
| Session cookie | `scc_session` |
| URLs | UI `/t/{tenant}/campaigns/…`, public API `/api/t/{tenant}/…` (`{tenant}` is the tenant slug) |
| Postgres roles | `scc_owner` (migrations, owns tables), `scc_app` (services; not owner, no `BYPASSRLS`) |
| Frontend package | `@scc/web` |

## Code layout

`internal/` is split by layer, then by area (DECISIONS.md, 42). The areas are `segmentation`, `sender`,
and the api binary's `auth`, `campaign`, `composer`, `ingestkey` and `settings`; every layer's package
is named after its area.

```
cmd/<binary>/main.go          # run() error; the only place that exits
contracts/*.yaml              # OpenAPI contracts between services and with the browser
prompts/<id>/v<n>/            # versioned prompts, built into the binary
internal/
  gen/<name>api/              # generated: strict servers, Go clients, models
  platform/                   # technical building blocks (config, logging, httpx, pg, valkey, jobs,
                              #   breaker, buildinfo, migrate, run, tenant, testinfra)
  domain/                     # entities, value types and their rules; small files per concept
    auth/ campaign/ composer/ ingestkey/ settings/ sender/ segmentation/
    personalize/ emailhtml/ unsubscribe/          # formats shared by more than one binary
  service/                    # use cases and the interfaces they need
    auth/ campaign/ composer/ ingestkey/ settings/ sender/ segmentation/
  repository/                 # storage
    auth/ campaign/ ingestkey/ settings/ idempotency/ retention/      # api, Postgres
    sender/                   # Postgres, the Valkey rate limiter
    segmentation/             # ClickHouse, Kafka, the Valkey preview cache
    schema/{api,sender,segmentation}/             # migrations and whole-database tests
  httpapi/v1/                 # handlers, one package per contract
    public/  sender/  segmentation/
  client/                     # outbound adapters
    segmentation/  sender/  provider/  llm/{anthropic,guard,recorder}/
  app/                        # config, wiring, workers and Run, one package per binary
    api/  sender/  segmentation/  seed/  simulator/  mockprovider/  mockllm/
test/eval/
build/                        # Dockerfiles, Caddyfile
web/                          # Vue app (Bun); UI strings in src/i18n/locales/{en,tr}.json
```

### Import names

A domain package is imported under its own name (`segmentation.Snapshot`, `campaign.Campaign`); the
other layers under the layer's name, never the area's:

```go
import (
	"github.com/ahmethakanbesel/smart-campaign-composer/internal/domain/segmentation"
	httpapi "github.com/ahmethakanbesel/smart-campaign-composer/internal/httpapi/v1/segmentation"
	repository "github.com/ahmethakanbesel/smart-campaign-composer/internal/repository/segmentation"
	service "github.com/ahmethakanbesel/smart-campaign-composer/internal/service/segmentation"
)
```

So a file imports at most one package per layer. `app/api` builds each area in its own file, and
`httpapi/v1/public` embeds one handler set per area (`AuthHandlers`, `CampaignHandlers`,
`SettingsHandlers`, `KeyHandlers`). Inside an area, the bare package name means the domain: in
`service/segmentation`, `segmentation.Snapshot` is the domain type and `SnapshotService` the service's
own.

### Dependency rules (enforced by depguard, importas and revive)

- `domain/` and `service/` import neither `pgx`, `clickhouse-go`, `net/http`, generated code, nor the
  database client packages in `platform`.
- The domain imports no other layer. `service/` imports only the domain. `repository/` and `client/`
  never import `service/`; `httpapi/` never imports `repository/`. `app/<binary>` checks at compile
  time that storage and clients implement the use cases' interfaces
  (`var _ service.SnapshotStore = (*repository.Store)(nil)`).
- The segmentation, sender and api areas never import each other. Within the api, `campaign` may use
  `composer` and `auth`. They share `platform`, the shared domain formats and `gen`.
- `domain/composer` and `service/composer` import nothing that carries customer data.
- The layer aliases are enforced by importas; revive's `import-alias-naming` allows no other aliases,
  so a domain package keeps its name.
- Stores accept only a `pg.Tx` from `db.InTenant`; the raw pool is not exported. `tenant.Trusted` is
  allowed only where access was checked: the tenant middleware, the internal token verifier, the job
  runner, seed and tests (`forbidigo`).

### One area across the layers: `segmentation`

```
internal/domain/segmentation/       # package segmentation
├── catalog.go  schema.go           # fields, variables, operators; the rule JSON Schema
├── rule.go  check.go  match.go  problem.go   # the rule tree and its checks (pure)
├── snapshot.go                     # Snapshot aggregate, statuses, Page, Member
├── reach.go                        # Reach, Sample
└── ingest.go                       # Event, ConsentChange, Customer, results, lanes
internal/service/segmentation/      # package segmentation
├── reach.go                        # ReachService; Counter and Cache interfaces
├── snapshot.go                     # SnapshotService (idempotent Create, Members); SnapshotStore
└── ingest.go                       # IngestService; Writer interface
internal/repository/segmentation/   # package segmentation
├── clickhouse.go  compile.go       # rule → SQL, queries, snapshots
├── kafka.go                        # intake to Kafka
└── valkey.go                       # the preview cache
internal/repository/schema/segmentation/    # ClickHouse migrations
internal/httpapi/v1/segmentation/   # the generated strict server; DTO ↔ domain; errors → HTTP
internal/app/segmentation/          # config, wiring, interface checks, Run
```

Aggregates keep their fields unexported and enforce rules in methods; storage goes through an exported
`State` struct (`FromState`, `State()`). Use cases call the aggregate's methods
(`Campaign.ContentWritten`), never its fields.

## Data model (main tables)

Every tenant-owned table starts with `tenant_id` (first column of its primary key, row-level security on).
Global tables hold access metadata that is read before a tenant is chosen: `tenants`, `users`,
`sessions`, `memberships` (the tenant switcher lists them) and `ingest_keys` (a key identifies its
tenant), plus the sender's `delivery_backlog`. Everything else belongs to a tenant. The schema test
lists the global tables explicitly; any other table without row-level security fails it.

**api (Postgres)**

| Table | Notes |
|---|---|
| `tenants` | Id, slug, name, status. Global |
| `users` | Email, password hash, UI locale. Global: one person, one login |
| `memberships`, `roles`, `role_permissions`, `membership_channels` | RBAC per tenant: a user's role and channel permissions in one tenant |
| `sessions` | Server-side sessions |
| `campaigns` | Brief, plan (JSONB), status, dispatch id once handed over, handover error, `version` |
| `campaign_content` | One row per channel × language × variant, with check results |
| `approvals` | Who approved which content hash and when |
| `settings`, `languages` | Fallback language, system time zone, quiet hours; `version` |
| `audit_log` | Actor, action, target, details |
| `llm_calls` | See [llm.md](llm.md) |
| `idempotency_keys` | Key, request hash, stored response, expiry |
| `ingest_keys` | Key id, hash of the secret, scopes, created and last-used times; verified by segmentation through an internal endpoint |
| `river_*` | River's own tables: the launch handover jobs (queue `outbox`) |

**sender (Postgres)**

| Table | Notes |
|---|---|
| `dispatches` | Frozen campaign copy, schedule, status, fan-out cursor, snapshot id, `version` |
| `messages` | Unique `(tenant_id, dispatch_id, customer_id, channel)`; rendered content, contact, variant, language, status, skip reason, attempts, generation, `admitted_at` |
| `delivery_backlog` | Global: `(channel, tenant_id, last_served_at)`, tenants with messages waiting for the feeder |
| `message_attempts` | One row per provider call: code, error class, duration |
| `provider_events` | Callbacks, unique provider event id; applied when they arrive (status only moves forward) |
| `suppressions` | `(tenant_id, customer_id, channel)`: opt-outs from unsubscribe links and SMS keywords, checked before every provider call |
| `river_*` | River's own tables |

**segmentation (ClickHouse)**

| Table | Engine | Notes |
|---|---|---|
| `customers` | ReplacingMergeTree | `(tenant_id, customer_id)`, name, contact, city, language, timezone, loyalty tier |
| `events` | ReplacingMergeTree (by `event_id`) | `cart_add`, `purchase`, …; batches inserted with an `insert_deduplication_token` |
| `purchases` | ReplacingMergeTree, `ORDER BY (tenant_id, customer_id, event_id)` | One row per purchase event; `total_orders` and `total_spent` are read from it with `FINAL`, so a repeated `event_id` counts once |
| `customer_features` | AggregatingMergeTree via materialized view | Only aggregates that are safe to repeat: `maxState` / `argMaxState` for latest values (`last_cart_add_at`, `last_purchase_at`, profile fields) |
| `customer_features_v` | View | Joins `customer_features` with purchase totals and the latest consent; what rule queries read |
| `purchases_v` | View | One tenant's purchases (`FINAL`); read by rule conditions that limit a total to a recent window |
| `consent` | ReplacingMergeTree (latest per customer × channel) | Read with `argMax` / `FINAL`; eventually consistent |
| `snapshots`, `snapshot_status` | MergeTree / ReplacingMergeTree | Roaring bitmap per snapshot; status rows |
