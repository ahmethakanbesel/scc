# Smart Campaign Composer

A marketer describes a campaign in plain language. Claude turns it into an audience segment, channels,
a schedule and A/B variants, and writes SMS and email content in every language. The marketer reviews,
edits and approves. Messages go through a queue to a mock provider, and delivery is tracked live.

> **Status:** design complete, implementation in progress. This README describes the target setup and
> will be updated as features land. Feature status is tracked in [FEATURES.md](FEATURES.md).

## Quick start

Requirements: Docker with Compose v2. No API key is needed; a mock LLM and a mock provider are included.

```sh
cp .env.example .env        # optional: set ANTHROPIC_API_KEY and clear ANTHROPIC_BASE_URL to use the real Claude
docker compose up
```

Open <http://localhost:8080> and sign in as `admin@example.com` / `admin`.

```sh
make test       # unit and integration tests (Docker required for integration tests)
make lint       # golangci-lint and frontend linters
make e2e        # end-to-end test against the running stack
make eval       # LLM evaluation set (mock by default, real Claude with ANTHROPIC_API_KEY)
```

## Demo walkthrough

1. Create a campaign with a brief such as *"Son 30 günde sepetine ürün ekleyip alışveriş yapmayan
   İstanbul'daki kullanıcılara %30 indirim hatırlatması gönder. Samimi ama kısa olsun. İki versiyon dene:
   biri aciliyet, biri samimi."*
2. Review the plan: the segment rule, reach per channel and language, channels, schedule and variants.
3. Watch content stream in for every language and variant; edit a piece; check the character counters.
4. Approve and launch, now or at a scheduled time.
5. Watch the live dashboard: retries, 429 handling, quiet hours, the circuit breaker, variant comparison.
6. Pause and resume; retry or export failed recipients.

## Architecture

```
browser ─► web (Caddy + Vue) ─► api ─┬─► segmentation ─► ClickHouse (customers, events, consent)
                                     ├─► sender ─► mockprovider ─► callbacks ─► sender
                                     └─► Claude API / mockllm
api ─► Postgres (api)      sender ─► Postgres (sender, River jobs)      Valkey: rate limit, live updates, cache
```

- **api:** sign-in, RBAC, campaigns, plan extraction and content generation, approval, live updates.
- **sender:** scheduling, freezing the segment, fan-out, delivery with rate limiting, retries, circuit
  breakers and quiet hours, delivery tracking.
- **segmentation:** customer data, event and consent intake, rule checking, reach preview, frozen
  segments.

Details: [docs/architecture.md](docs/architecture.md). Reasons for every choice:
[DECISIONS.md](DECISIONS.md).

## Tech stack

| Area | Choice |
|---|---|
| Backend | Go 1.27, `net/http`, oapi-codegen (strict server), pgx, clickhouse-go, River, goose |
| LLM | Claude Sonnet 5.5 (`anthropic-sdk-go/v2`), behind our own provider interface |
| Data | PostgreSQL 18, ClickHouse 26.8, Valkey 9.2 |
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
