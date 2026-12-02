# Smart Campaign Composer

A marketer describes a campaign in plain language. Claude turns it into an audience segment, channels,
a schedule and A/B variants, and writes SMS and email content in every language. The marketer reviews,
edits and approves. Messages go through a queue to a mock provider, and delivery is tracked live.

> **Status:** the main flow works end to end (brief → plan → streamed content → approval → sending →
> live dashboard), with the reliability and tenancy features in DECISIONS.md. What could be better is
> listed under [Room for improvement](#room-for-improvement).

## Quick start

Requirements: Docker with Compose v2. No API key is needed; a mock LLM and a mock provider are included.
The stack publishes ports 8080 (web), 8081 (api), 5432 (Postgres), 8123 and 9000 (ClickHouse) on
127.0.0.1, so they must be free.

```sh
cp .env.example .env        # optional, see "Using the real Claude API" below
docker compose up           # or `make up` to build and start in the background and wait until healthy
```

Open <http://localhost:8080> and sign in. Demo accounts (all data is synthetic):

| Account | Password | Access |
|---|---|---|
| `admin@example.com` | `admin` | Admin in both brands, SMS and email |
| `marketer@example.com` | `marketer` | Marketer; Acme Moda SMS and email, Beta Market email only |
| `viewer@example.com` | `viewer` | Viewer in Acme Moda |

The seed creates two brands (`acme-moda`, `beta-market`) with 5,000 customers each, events and consent;
the simulator keeps adding activity and a few opt-outs. Seeded quiet hours are 22:00–09:00 (Istanbul),
so at night messages wait on the dashboard until morning; change them under Settings.

**Using the real Claude API.** In `.env`, set `ANTHROPIC_API_KEY=…` and restart the stack. Without a
key the api uses the mock LLM. `make smoke` and `make e2e` expect the mock LLM, so run them without
a key, or with `ANTHROPIC_BASE_URL=http://mockllm:8080` to keep the mock while a key is set.

### Tests and checks

These run on the host, so besides Docker they need Go 1.27, Bun 1.4, and `curl` and `python3` for the
smoke test. Install the frontend dependencies once; without them the frontend part of `make test`
fails with `vitest: command not found`:

```sh
(cd web && bun install --frozen-lockfile)
```

```sh
make test       # unit and integration tests (Docker required for integration tests)
make lint       # golangci-lint (installed into ./bin on first run), config docs check, frontend typecheck, raw text in templates and i18n catalogs
make smoke      # brief → sent messages against the running stack (scripts/smoke.sh)
make e2e        # the same in a browser (Playwright; downloads Chromium on first run)
make eval       # evaluation set against the real Claude API (needs ANTHROPIC_API_KEY)
```

`make smoke` turns off quiet hours for `acme-moda` while it runs, so it doesn't depend on the time of
day, and puts them back when it exits.

## Demo walkthrough

1. Create a campaign with a brief such as *"Son 30 günde sepetine ürün ekleyip alışveriş yapmayan
   İstanbul'daki kullanıcılara %30 indirim hatırlatması gönder. Samimi ama kısa olsun. İki versiyon dene:
   biri aciliyet, biri samimi."*
2. Review the plan: the segment rule, reach per channel and language, channels, schedule and variants.
3. Watch content stream in for every language and variant; edit a piece; check the character counters.
4. Approve and launch, now or at a scheduled time.
5. Watch the live dashboard: retries, 429 handling, quiet hours, the circuit breaker, variant comparison.
6. Pause and resume; retry or export failed recipients.

## Room for improvement

- **Audiences are not persisted.** Every campaign builds its segment from its own brief, and the rule
  is stored only as part of that campaign. There is no audience library to save, name, reuse or
  refresh a segment across campaigns.
- **Customer data is not visible on the dashboard.** The dashboard shows counts by status, channel,
  language and variant, and failed recipients by customer id. You can't browse customers, their events
  or consent, or see who received which message.
- **The email editor is very simple.** It offers bold, italic, underline and lists on one body.
  There are no templates, images, buttons, layout blocks or a preview of how the email looks in mail
  clients.
- **Reads and writes share one connection per store.** This keeps the setup simple. A production
  workload would split read and write clients, so each side can scale on its own:
  - **Postgres:** each service opens one pool (`DATABASE_URL`). The heavy reads are the live
    dashboard (counts recomputed from `messages` every second per open dashboard), message lists, CSV
    export and the campaign list. They could use a second pool on read replicas. Writes, version
    checks, River jobs and anything that must read its own write stay on the primary; row-level
    security works the same on a replica.
  - **ClickHouse:** segmentation already has separate reader and writer connections, but they are
    two users on one server, split for safety (read-only, query limits), not for load. In production,
    reach previews and rule queries would go to replicas, so they don't compete with event intake
    from Kafka. Snapshot builds would stay on the writer.
  - **Valkey:** one node holds the rate limiter, breakers, preview cache and live-update pub/sub. The
    cache and pub/sub could move to their own instance; the limiter and breakers need a single
    primary to stay exact.
  - **Replica lag:** a count read on a replica can be a few seconds behind. The preview already
    shows when it counted, and the audience is frozen at send time anyway.

## Architecture

![System architecture](docs/architecture.svg)

The source is [docs/architecture.excalidraw](docs/architecture.excalidraw); open it at
<https://excalidraw.com> to edit.

- **api:** sign-in, RBAC, campaigns, plan extraction and content generation, approval, live updates.
- **sender:** scheduling, freezing the segment, fan-out, delivery with rate limiting, retries, circuit
  breakers and quiet hours, delivery tracking.
- **segmentation:** customer data, event and consent intake, rule checking, reach preview, frozen
  segments.

**Horizontal scaling.** The stacked boxes are stateless: api, sender and segmentation can each run as
several replicas (Compose runs one of each). Coordination lives in the shared stores, not in process
memory:
- Sender workers take River jobs from Postgres with `SKIP LOCKED`; one feeder per channel holds an
  advisory lock (DECISIONS.md, 14 and 36).
- The 100 messages/second limit and circuit breaker state are shared through Valkey (16, 18).
- Live updates reach every api replica through Valkey pub/sub; sessions are in Postgres (19, 21).
- Event intake goes through Kafka, so segmentation replicas don't buffer events (37).

To run more api replicas, put a load balancer in front of them (for example several upstreams in
Caddy's `reverse_proxy`).

Details: [docs/architecture.md](docs/architecture.md). Reasons for every choice:
[DECISIONS.md](DECISIONS.md).

## Tech stack

| Area | Choice |
|---|---|
| Backend | Go 1.27, `net/http`, oapi-codegen (strict server), pgx, clickhouse-go, River, goose |
| LLM | Claude Sonnet 5.5 (`anthropic-sdk-go/v2`), behind our own provider interface |
| Data | PostgreSQL 18, ClickHouse 26.8, Kafka 4.4, Valkey 9.2 |
| Frontend | Vue 3, TypeScript, Vite, Nuxt UI 4, TanStack Vue Query, Pinia, ECharts, Bun |
| Delivery | Distroless images, Caddy, GitHub Actions, golangci-lint, lefthook, commitlint |

## Documentation

| Document | Contents |
|---|---|
| [FEATURES.md](FEATURES.md) | Feature set, acceptance criteria, out of scope |
| [DECISIONS.md](DECISIONS.md) | Technical decisions, alternatives, consequences |
| [docs/architecture.md](docs/architecture.md) | Services, data ownership, flows, state machines, code layout |
| [docs/segment-rules.md](docs/segment-rules.md) | Rule format, catalog, checking, SQL compilation |
| [docs/llm.md](docs/llm.md) | Prompts, plan and content formats, checking loop, mock LLM, evaluation |
| [docs/configuration.md](docs/configuration.md) | Every environment variable and its stage defaults |
| [docs/observability.md](docs/observability.md) | Metrics, health, version, logs |
| [DESIGN.md](DESIGN.md) | Visual system: layout, tokens, type, UI patterns |
| [CLAUDE.md](CLAUDE.md) | Rules for AI coding agents working on this repository |

## Known limitations

See *Out of scope* in [FEATURES.md](FEATURES.md#out-of-scope-known-limitations-and-future-work).

## AI usage

This project was built with Claude Code. Session exports are in [`ai-sessions/`](ai-sessions/).
