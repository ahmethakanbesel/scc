# Domain, service, repository, handler directory structure

- Session: `29b3dde5-71cc-45ba-85d7-2f4930333e37`
- Started: 2026-12-01 11:49 (Istanbul)
- Exported from Claude Code. Thinking, system reminders and images are left out; long tool
  inputs and results are shortened; API keys and personal details are redacted.

## 👤 User

Current dir structure vs domain, service, repository, handler separation?

**🔧 Bash** — List Go package dirs and read architecture doc

```
find internal cmd -type d | grep -v gen/ | sort && echo --- && sed -n '1,200p' docs/architecture.md | head -150
```
<details><summary>Result</summary>

```
cmd
cmd/api
cmd/mockllm
cmd/mockprovider
cmd/seed
cmd/segmentation
cmd/sender
cmd/simulator
internal
internal/api
internal/api/access
internal/api/auth
internal/api/campaign
internal/api/composer
internal/api/httpapi
internal/api/ingestkeys
internal/api/llm
internal/api/llm/anthropic
internal/api/llm/guard
internal/api/llm/recorder
internal/api/members
internal/api/pgstore
internal/api/pgstore/migrations
internal/api/segclient
internal/api/senderclient
internal/api/settings
internal/emailhtml
internal/gen
internal/ingestkey
internal/mockllm
internal/mockprovider
internal/personalize
internal/platform
internal/platform/breaker
internal/platform/buildinfo
internal/platform/config
internal/platform/httpx
internal/platform/internaltoken
internal/platform/jobs
internal/platform/logging
internal/platform/migrate
internal/platform/pg
internal/platform/run
internal/platform/tenant
internal/platform/testinfra
internal/platform/valkey
internal/seed
internal/segmentation
internal/segmentation/audience
internal/segmentation/catalog
internal/segmentation/chstore
internal/segmentation/chstore/migrations
internal/segmentation/chstore/testdata
internal/segmentation/chstore/testdata/golden
internal/segmentation/httpapi
internal/segmentation/ingest
internal/segmentation/kafkastore
internal/segmentation/previewcache
internal/segmentation/rule
internal/segmentation/snapshot
internal/sender
internal/sender/delivery
internal/sender/dispatch
internal/sender/fanout
internal/sender/feeder
internal/se
… [6524 more characters]
```
</details>

**🔧 Bash** — Look for layering docs and sample package contents

```
grep -n -i -A40 "## Package\|## Code layout\|## Layers\|hexagonal\|ports" docs/architecture.md | head -80; echo ---; ls internal/api/campaign internal/sender/dispatch internal/api/pgstore internal/api/httpapi | head -80; echo ---; grep -n -i "layer\|package by\|hexagonal\|repository\|service layer" DECISIONS.md | head -20
```
<details><summary>Result</summary>

````
257:## Code layout
258-
259-```
260-cmd/<binary>/main.go          # run() error; the only place that exits
261-contracts/*.yaml              # OpenAPI contracts between services and with the browser
262-prompts/<id>/v<n>/            # versioned prompts, built into the binary
263-internal/
264-  gen/<name>api/              # generated: strict servers, Go clients, models
265-  platform/                   # technical building blocks (config, logging, httpx, pg, ch, valkey,
266-                              #   jobs, retry, breaker, buildinfo, migrate, llmjson)
267-  personalize/                # Liquid subset: shared by api and sender
268-  api/                        # user, auth, campaign, composer, llm/{anthropic,recorder}, settings,
269-                              #   audit, live, segclient, senderclient, pgstore, httpapi
270-  sender/                     # dispatch, fanout, message, delivery, quiethours, ratelimit, tracking,
271-                              #   provider, segclient, pgstore, httpapi
272-  segmentation/               # catalog, rule, audience, snapshot, ingest, chstore, httpapi
273-  mockprovider/  mockllm/  simulator/
274-test/eval/  test/integration/
275-build/                        # Dockerfiles, Caddyfile
276-web/                          # Vue app (Bun); UI strings in src/i18n/locales/{en,tr}.json
277-```
278-
279-### Dependency rules (enforced by depguard)
280-
281-- Domain packages (`campaign`, `rule`, `snapshot`, `message`, …) import neither `pgx`
… [4029 more characters]
````
</details>

**🔧 Bash** — Read layering decision and service/store wiring

```
sed -n 425,450p DECISIONS.md; echo ---; grep -n "^type\|^func\|^var _" internal/api/campaign/service.go | head -30; echo ---; grep -n "^type .* interface" -r internal/api/campaign internal/sender/dispatch internal/segmentation/snapshot; echo; grep -rn "^var _" internal/api/pgstore | head
```
<details><summary>Result</summary>

```
**Decision.** Contracts are written in OpenAPI (`contracts/`). `oapi-codegen` generates strict servers on
`net/http` and Go clients for calls between services. `@hey-api/openapi-ts` generates the TypeScript
client and TanStack Query hooks. Incoming requests are checked against the spec by
`oapi-codegen/nethttp-middleware`. No HTTP framework.

**Why.** The contracts are the interfaces between services and the frontend; generating both sides keeps
them in sync. Go's standard router is enough, and our few middlewares are small functions.

## 23. Package layout: by domain concept, adapters at the edges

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


… [3348 more characters]
```
</details>

**🔧 Bash** — List files per package and check domain imports

```
for d in internal/sender/*/ internal/segmentation/*/ internal/api/*/; do echo "$d: $(ls $d | grep -v _test | tr '\n' ' ')"; done; echo; ls internal/platform; echo; grep -rln "pgx\|net/http" internal/sender/dispatch internal/sender/delivery internal/sender/fanout internal/sender/feeder internal/api/campaign internal/api/composer 2>/dev/null
```
<details><summary>Result</summary>

```
internal/sender/delivery/: delivery.go ref.go timing.go 
internal/sender/dispatch/: dispatch.go format.go 
internal/sender/fanout/: fanout.go 
internal/sender/feeder/: feeder.go 
internal/sender/httpapi/: httpapi.go 
internal/sender/optout/: optout.go 
internal/sender/pgstore/: dispatches.go messages.go migrations migrations.go stats.go 
internal/sender/providerclient/: providerclient.go 
internal/sender/ratelimit/: ratelimit.go 
internal/sender/segclient/: segclient.go 
internal/segmentation/audience/: audience.go 
internal/segmentation/catalog/: catalog.go schema.go 
internal/segmentation/chstore/: compile.go migrations migrations.go store.go testdata 
internal/segmentation/httpapi/: httpapi.go ingestauth.go metrics.go 
internal/segmentation/ingest/: ingest.go 
internal/segmentation/kafkastore/: kafkastore.go 
internal/segmentation/previewcache/: previewcache.go 
internal/segmentation/rule/: check.go match.go problem.go rule.go 
internal/segmentation/snapshot/: service.go snapshot.go 
internal/api/access/: access.go 
internal/api/auth/: auth.go 
internal/api/campaign/: campaign.go service.go 
internal/api/composer/: composer.go content.go extract.go llm.go plan.go problem.go revise.go 
internal/api/httpapi/: campaigns.go dispatch.go idempotency.go ingestkeys.go members.go metrics.go server.go unsubscribe.go 
internal/api/ingestkeys/: ingestkeys.go 
internal/api/llm/: anthropic guard recorder 
internal/api/members/: members.go 
internal/api/pgstore/: audit.go auth.go campaig
… [315 more characters]
```
</details>

**🔧 Bash** — Inspect sender wiring and use-case placement

```
wc -l internal/sender/*.go internal/sender/httpapi/httpapi.go internal/sender/dispatch/dispatch.go internal/sender/pgstore/*.go; grep -n "^import\|^	\"github" internal/sender/httpapi/httpapi.go | head; grep -n "pgstore\.\|\.InTenant" internal/sender/httpapi/httpapi.go | head; grep -n "^type .* interface\|^func (\(s\|a\) \*" internal/sender/*.go | head -30
```
<details><summary>Result</summary>

```
61 internal/sender/config.go
      69 internal/sender/metrics.go
      18 internal/sender/migrate.go
     137 internal/sender/sender.go
      46 internal/sender/workers.go
     406 internal/sender/httpapi/httpapi.go
     265 internal/sender/dispatch/dispatch.go
     241 internal/sender/pgstore/dispatches.go
     103 internal/sender/pgstore/fairness_test.go
     173 internal/sender/pgstore/messages.go
      19 internal/sender/pgstore/migrations.go
      31 internal/sender/pgstore/schema_test.go
     232 internal/sender/pgstore/stats.go
    1801 total
5:import (
19:	"github.com/google/uuid"
20:	"github.com/prometheus/client_golang/prometheus"
23:	"github.com/ahmethakanbesel/smart-campaign-composer/internal/platform/breaker"
24:	"github.com/ahmethakanbesel/smart-campaign-composer/internal/platform/httpx"
25:	"github.com/ahmethakanbesel/smart-campaign-composer/internal/platform/tenant"
26:	"github.com/ahmethakanbesel/smart-campaign-composer/internal/sender/delivery"
27:	"github.com/ahmethakanbesel/smart-campaign-composer/internal/sender/dispatch"
28:	"github.com/ahmethakanbesel/smart-campaign-composer/internal/sender/pgstore"
43:	store        *pgstore.Store
55:func New(store *pgstore.Store, breakers *breaker.Set, refs *delivery.RefSigner, opts Options, now func() time.Time, log *slog.Logger, reg prometheus.Registerer) *Server {
326:		applied, err := s.store.ApplyCallback(ctx, tenant.Trusted(tenantID), pgstore.Callback{EventID: e.EventId, MessageID: msgID, Status: string(e.Status)
… [12 more characters]
```
</details>

## 🤖 Claude

Still mapping the layout: the api service follows the layering cleanly, but the sender's HTTP handler talks to the store directly. I'm checking how far that goes.

**🔧 Bash** — See how sender handlers reach storage and domain

```
grep -n "s\.store\.\|dispatch\.\(New\|FromState\)\|\.Pause\|\.Resume\|\.Cancel" internal/sender/httpapi/httpapi.go | head -30; echo ---; grep -n "^func" internal/sender/dispatch/dispatch.go | head -20; echo ---; grep -n "^func\|^type" internal/sender/fanout/fanout.go internal/sender/delivery/delivery.go | head -20
```
<details><summary>Result</summary>

```
135:	d, err := s.store.Create(ctx, t, dispatch.FromState(st))
152:	d, err := s.store.Get(ctx, t, req.DispatchId)
171:	d, err := s.store.Control(ctx, t, req.DispatchId, func(d *dispatch.Dispatch) error {
174:			return d.Pause("user", now)
176:			return d.Resume(now)
178:			return d.Cancel(now)
211:	rows, err := s.store.Messages(ctx, t, req.DispatchId, statuses, after, limit)
238:	n, err := s.store.Retry(ctx, t, req.DispatchId, req.Body.MessageIds)
252:		added, err := s.store.Suppress(ctx, t, sp.CustomerId, string(sp.Channel), sp.Reason)
326:		applied, err := s.store.ApplyCallback(ctx, tenant.Trusted(tenantID), pgstore.Callback{EventID: e.EventId, MessageID: msgID, Status: string(e.Status), At: e.At})
375:	stats, err := s.store.Stats(ctx, t, st.ID, 10*time.Minute)
387:	if st.PauseReason != "" {
388:		r := st.PauseReason
389:		out.PauseReason = &r
---
47:func (e *StatusError) Error() string {
58:func PieceKey(channel, language, variant string) string {
96:func FromState(s State) *Dispatch { return &Dispatch{State: s} }
99:func (d *Dispatch) Start(now time.Time) error {
108:func (d *Dispatch) Frozen(members map[string]int64, now time.Time) error {
117:func (d *Dispatch) Fail(reason string, now time.Time) {
122:func (d *Dispatch) Pause(reason string, now time.Time) error {
131:func (d *Dispatch) Resume(now time.Time) error {
140:func (d *Dispatch) Cancel(now time.Time) error {
151:func (d *Dispatch) PageRead(channel string, next uint64, done bool, now time.Time) {
163:func (d *Dis
… [1803 more characters]
```
</details>

**🔧 Bash** — Compare Dispatch and Campaign aggregate fields

```
sed -n 85,100p internal/sender/dispatch/dispatch.go; grep -n "^type Campaign struct" -A6 internal/api/campaign/campaign.go
```
<details><summary>Result</summary>

```
SendAt           time.Time
	Members          map[string]int64
	Cursors          map[string]uint64 // channel → last customer id read
	FanoutDone       []string
	CreatedAt        time.Time
	UpdatedAt        time.Time
	CompletedAt      *time.Time
	Version          int
}

// FromState rebuilds a dispatch.
func FromState(s State) *Dispatch { return &Dispatch{State: s} }

// Start moves a scheduled dispatch to freezing when its time has come.
func (d *Dispatch) Start(now time.Time) error {
	if d.Status != Scheduled {
98:type Campaign struct {
99-	id         uuid.UUID
100-	name       string
101-	brief      string
102-	status     Status
103-	plan       *composer.Plan
104-	languages  []string
```
</details>

## 🤖 Claude

Short answer: the four layers are all there, but each is grouped by domain concept rather than by layer. There's no `services/` or `repositories/` folder. That's deliberate (DECISIONS.md #23). What keeps the layers apart is the import direction, which depguard enforces, not the folder names.

## How the classic layers map

| Classic layer | Here | Example |
|---|---|---|
| **Domain** (entities, rules) | One package per concept, holding the aggregate with unexported fields and methods that enforce its rules | `api/campaign/campaign.go` (`Campaign.Approve`), `segmentation/rule`, `sender/dispatch` |
| **Service** (use cases) | `service.go` inside the same concept package. It loads, calls the domain method and saves with a version check | `api/campaign/service.go` (`Service.Create/Approve/Launch/HandOver`), `segmentation/snapshot/service.go` |
| **Repository** | Interfaces live in the package that uses them (`campaign.Store`, `snapshot.Store`, `delivery.Store`). The code that implements them sits in one storage package per service | `api/pgstore`, `sender/pgstore`, `segmentation/chstore`, `segmentation/kafkastore`. Each is checked at compile time: `var _ campaign.Store = (*CampaignStore)(nil)` |
| **Handler** | `httpapi`, which implements the server generated from OpenAPI and converts between request types and domain types | `api/httpapi`, `sender/httpapi`, `segmentation/httpapi` |
| Outbound clients (no classic equivalent) | `*client` adapters behind interfaces the consumer declares | `api/segclient`, `api/senderclient`, `sender/providerclient` |
| Wiring | `<service>.go` at the root of each service, plus `cmd/<binary>/main.go` | `internal/sender/sender.go` |

Compared with layer folders, this keeps a domain type and its use cases together. It also stops a dependency from pointing the wrong way, and you avoid generic package names like `service` or `models`. The cost is that the "repository layer" is spread out: the interfaces sit in many packages, while the code behind them is concentrated in one `pgstore` per service.

## Where the code doesn't match its own rules

1. **The sender has no use-case layer.** `sender/httpapi/httpapi.go:43` holds `*pgstore.Store` directly and calls `s.store.Create`, `Control`, `Retry`, `Suppress` and `ApplyCallback` (lines 135–326). So the sender's handler goes straight to the repository. The api goes through `campaign.Service` instead. The sender also has no `dispatch.Store` interface, so its handlers can't be tested without Postgres. Some orchestration, such as `Control` taking a callback that runs `d.Pause` / `Resume` / `Cancel`, lives in the store.
2. **`dispatch.Dispatch` isn't a rich aggregate.** It embeds an exported `State` (`dispatch.go:96`, `&Dispatch{State: s}`), so any caller can read and write `d.Status` or `Cursors` directly. That breaks the "unexported fields" rule that `campaign.Campaign` follows (`campaign.go:98`).
3. **`docs/architecture.md:257–305` is out of date.** It lists packages that don't exist: `api/{user,audit,live}`, `sender/{message,quiethours,tracking,provider}`, `platform/{retry,llmjson}`. It leaves out several that do: `api/{access,members,ingestkeys,settings}`, `sender/{feeder,optout,providerclient}`, `segmentation/{kafkastore,previewcache}`, `internal/{emailhtml,ingestkey,unsubscribe}`.
4. **Use cases aren't always in `service.go`.** `segmentation/audience` and `ingest` keep them in the package's main file, and `sender/fanout` and `delivery` keep them in job workers. That's acceptable under the decision ("each holding … their use cases"), just less consistent.

The api and segmentation services already match the structure you'd want. The real gap is the sender: it would need a `dispatch.Service` with a `dispatch.Store` interface between `httpapi` and `pgstore`, and `Dispatch`'s fields would need to become unexported behind `FromState` / `State()`. I can make that change and update the outdated layout section of the architecture doc too.
