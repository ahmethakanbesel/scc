# CLAUDE.md

Smart Campaign Composer: brief → LLM campaign plan → content → approval → sending → live tracking.
Read `docs/architecture.md` before changing structure and `DECISIONS.md` before revisiting a decision.
If a change contradicts a decision, update `DECISIONS.md` in the same change.

## Commands

```sh
make up / make down     # docker compose stack
make gen                # oapi-codegen (Go) + @hey-api (TS) from contracts/; never edit generated code
make lint               # golangci-lint + bun lint
make test               # go test ./... (unit + integration via testcontainers) + bun run test
make smoke              # brief → sent messages against the running stack (API)
make e2e                # the same in a browser with Playwright
make migrate            # run each service's migrate command
make eval               # LLM evaluation set
make config-docs        # regenerate docs/configuration.md and .env.example from config structs
```

Run `make gen` after editing `contracts/`. Run `make lint test` before considering work done.

## Layout

Module: `github.com/ahmethakanbesel/smart-campaign-composer`. Short prefix `scc` (images, Compose
project, databases, `scc_` metrics, `scc_session` cookie).

- `cmd/<binary>/main.go`: only `run() error`; the only place that calls `os.Exit`.
- `contracts/`: OpenAPI, the source of truth for every HTTP interface.
- `prompts/<id>/v<n>/`: versioned prompts. Changing a prompt means a new version directory.
- `internal/gen/`: generated code. Do not edit.
- `internal/platform/`: technical building blocks only, no domain rules.
- `internal/domain/{personalize,emailhtml,unsubscribe,ingestkey}/`: formats shared by more than one
  binary (Liquid subset, email HTML, signed unsubscribe links, ingest keys).
- `internal/app/<binary>/`: a binary's own code and wiring (`seed`, `simulator`, `mockllm`,
  `mockprovider`).
- `internal/{api,sender,segmentation}/`: one package per domain concept, plus adapters
  (`pgstore`, `chstore`, `httpapi`, `*client`, `llm/*`).
- `web/`: Vue app, managed with Bun (`bun install`, `bun run …`). Never use npm or yarn.

## Rules for Go code

**Dependencies (enforced by depguard):**
- Domain packages never import `pgx`, `clickhouse-go`, `net/http`, `internal/gen/*` or
  `internal/platform/{pg,ch,valkey}`.
- `api`, `sender` and `segmentation` never import each other.
- Only `httpapi` imports generated servers; only `*client` packages import generated clients.
- `api/composer` must not import anything that carries customer data. Never put customer data in a
  prompt.

**Domain model:**
- Aggregates have unexported fields and enforce their rules in methods (`Approve`, `RecordAttempt`).
- Storage uses `FromState` / `State()`. Plain value types may have exported fields.
- Use cases coordinate (load, call the method, save with version check); they don't hold domain rules.

**Tenancy (DECISIONS.md, 32):**
- The tenant comes only from the URL (`/t/{tenant}`) via middleware, or from the signed internal token.
  Never accept `tenant_id` in a request body, and never add it to an OpenAPI schema.
- Database access goes through `db.InTenant(ctx, tenantID, fn)`; stores take its `pg.Tx`. Inserts omit
  `tenant_id` (the column default fills it). `tenant.Trusted` only where access was checked: the job
  runner, the api's tenant middleware, the internal token verifier, seed, and tests.
- Every new tenant-owned table: `tenant_id` first in the primary key, `ENABLE` + `FORCE ROW LEVEL
  SECURITY`, the `tenant_isolation` policy, composite foreign keys, no `UPDATE` grant on `tenant_id`.
  The schema test fails otherwise.
- ClickHouse queries always include `tenant_id = {tenant:UUID}`; keys and caches are tenant-prefixed.
- Every new endpoint or store gets a leak test (tenant B can't see or touch tenant A's data).

**Interfaces:** declare them in the package that uses them, keep them small, return concrete types.
Check implementations at compile time: `var _ snapshot.Store = (*Store)(nil)`.

**Naming:** no `util`, `common`, `helper`, `models`, `service` packages. No stutter
(`snapshot.NewService`, not `snapshot.NewSnapshotService`). Don't shadow standard or driver package
names (`httpapi`, not `http`; `chstore`, not `clickhouse`).

**Errors:**
- Exported sentinels use the `Err` prefix; custom types use the `Error` suffix.
- Wrap with `%w` when callers match the error; use `%v` at system boundaries.
- No "failed to" prefixes.
- Handle an error once: either return it or log it, never both. Logging happens in `httpapi` and the
  job runner.

**Other rules:**
- **IDs:** UUIDv7 generated in Go (`uuid.NewV7`). Exception: `customer_id` is a numeric `UInt64`
  (Roaring bitmaps).
- **SQL:** hand-written with pgx; ClickHouse values always as query parameters. Never build SQL from
  user or LLM text.
- **Concurrency:**
  - Every goroutine has an owner and a way to stop, and is waited for on shutdown.
  - Inject the clock (`now func() time.Time`); no mutable globals, no `init()`.
- **Configuration:** add fields to the service's config struct with stage defaults, then run
  `make config-docs`. Never read `os.Getenv` elsewhere.
- **Reliability:**
  - State-changing endpoints take `Idempotency-Key`.
  - Concurrently edited entities use a `version` column.
  - Retry only temporary errors.
  - Waits for 429, quiet hours or an open breaker don't use up attempts.

## Rules for the frontend

- No raw text in templates: every string is a key in `web/src/i18n/locales/{en,tr}.json`, added to both.
- Format numbers, dates and times with `vue-i18n` (`n`, `d`), never by hand; name the time zone.
- Show API errors and check results by translating their `code` with `params`; never display server text.
- Use logical CSS properties (`ms-`, `pe-`, `start`/`end`), not left/right.

## Tests

- **Style:** table-driven with named cases and no branching inside the loop.
- **Storage:** integration tests against real Postgres and ClickHouse (testcontainers).
- **Fakes:** only for failure cases, in `_test.go` files.
- **Goroutines:** packages that start them use `goleak.VerifyTestMain`.
- **Faults:** tests choose mock faults and LLM scenarios with request headers, never random rates.
- **Every bug fix comes with a test** that fails without it.

## Commits

Conventional Commits **without a scope**: `feat: …`, `fix: …`, `refactor: …`, `test: …`, `docs: …`,
`build: …`, `ci: …`, `chore: …`. Never add `Co-authored-by` lines or session links. Commit only when
asked.
