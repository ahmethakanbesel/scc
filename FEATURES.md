# Features

The feature set of Smart Campaign Composer and the acceptance criteria for each feature.
Decisions and their reasons are in [DECISIONS.md](DECISIONS.md). How the parts fit together is in
[docs/architecture.md](docs/architecture.md).

A marketer describes a campaign in plain language. Claude turns the description into a campaign plan
(audience, channels, schedule, A/B variants, tone) and writes SMS and email content for every language
and variant. The marketer reviews, edits and approves. The system sends through a queue to a mock
provider and shows delivery status live.

## Scope at a glance

| # | Feature | Priority | Source |
|---|---|---|---|
| F1 | Sign-in, users, RBAC with channel permissions | Core | Our scope |
| F2 | Brief → campaign plan (LLM) | Core | Case |
| F3 | Segment rules, checking, live reach preview | Core | Case |
| F4 | Content generation with streaming, limits, personalization | Core | Case |
| F5 | Localization (configurable languages, fallback) | Bonus | Case bonus |
| F6 | A/B variants (defined in the brief, up to 10) | Bonus | Case bonus |
| F7 | Review, editing, approval | Core | Case |
| F8 | Scheduling and quiet hours | Bonus | Case bonus + our scope |
| F9 | Sending: queue, rate limit, no duplicates, retries, circuit breaker, pause/resume/cancel | Core | Case |
| F10 | Tracking and live dashboard | Core | Case |
| F11 | Failed recipients: manual retry and CSV export | Core | Our scope |
| F12 | Event and consent intake, event simulator | Core | Our scope |
| F13 | Mock SMS/email provider and mock LLM | Core | Case |
| F14 | Settings (languages, fallback language, quiet hours) | Core | Our scope |
| F15 | Metrics, health checks, version endpoint | Core | Case |
| F16 | One-command setup, tests, CI, lint, docs | Core | Case + bonus (CI) |
| F17 | Tenant-ready multi-tenancy (tenant in the URL, Postgres row-level security) | Core | Our scope |
| F18 | Internationalized frontend (TR and EN UI, locale formatting) | Core | Our scope |

## F1. Sign-in, users and RBAC

- [ ] Users sign in with email and password. Sessions are kept in an httpOnly, SameSite cookie.
- [ ] Permissions: `campaign.view`, `campaign.create`, `campaign.approve`, `campaign.send`,
      `campaign.pause`, `campaign.retry`, `campaign.export`, `contact.unmask`, `settings.manage`,
      `users.manage`.
- [ ] Default roles are bundles of permissions: **Admin** (everything), **Marketer** (view, create,
      approve, send, pause, retry, export), **Viewer** (view only).
- [ ] Each user has channel permissions (SMS, email). A campaign can only use channels its creator is
      allowed to use, and the plan's channels are limited to them.
- [ ] Every permission check happens in the backend. The UI only hides what the user can't do.
- [ ] Approvals, sends, pauses, retries, exports and settings changes are written to an audit log.
- [ ] Admins can create users, assign roles and channel permissions, and deactivate users.
- [ ] Roles and channel permissions belong to a membership: the same user can have different roles in
      different tenants (see F17).

## F2. Brief → campaign plan

- [ ] The marketer writes a free-text brief (Turkish or English).
- [ ] Claude returns a **campaign plan** as JSON: segment rule, channels, schedule, variants (angle and
      weight), tone, campaign variables (discount, coupon code, expiry date), `assumptions` and
      `unsupported`.
- [ ] Every part of the plan is shown in the UI and can be edited: rule editor, channel selection,
      schedule picker, variant list with weights.
- [ ] `assumptions` (interpretations Claude made) and `unsupported` (parts of the brief it couldn't
      express) are shown to the marketer and never dropped silently.
- [ ] Channels follow the brief: one named channel is used alone; a brief that names none (or several
      without an order) uses every allowed channel and says so in `assumptions`; a fallback ("SMS if they
      have a phone, otherwise email") sets `channel_mode: first_available`, so each customer gets one
      message on the first channel that reaches them, and nothing when none does (DECISIONS.md, 41).
- [ ] If the brief doesn't ask for A/B testing, the plan has one variant. If it asks for more variants
      than allowed, the UI warns and the marketer decides.
- [ ] Times such as "tomorrow at 10" are resolved using the current time and time zone given to Claude.
      A schedule in the past is rejected.
- [ ] Claude's output is checked in Go: JSON parse, JSON Schema, then domain checks. On failure, the
      errors (with JSON paths) are sent back to Claude, up to `LLM_VALIDATION_MAX_RETRIES` times.
      After that, the plan opens in the editor with the faulty parts highlighted.
- [ ] If the LLM is unavailable (circuit breaker open, timeouts), the marketer can build the plan and
      write the content by hand. Manual input goes through the same checks.

## F3. Segment rules and reach preview

- [ ] A segment is a rule tree: `and`/`or`/`not` groups with conditions on catalog fields, at most 3
      levels deep and at most 20 conditions.
- [ ] Only fields in the catalog are allowed, and each field only allows the operators that fit its type.
- [ ] Enum values are matched ignoring case and Turkish accents, with "did you mean" suggestions.
- [ ] Rules are turned into **parameterized** ClickHouse SQL. Nothing written by the LLM is ever part of
      the SQL text.
- [ ] Rule queries run as a read-only ClickHouse user with per-query time, row and memory limits.
- [ ] The preview shows total reach, reach per channel (consent applied), the breakdown by language and a
      few sample customers, with the time the count was taken. With a channel fallback it shows how many
      the first channel reaches, how many the second reaches instead, and how many neither reaches.
- [ ] A count of 0, or the whole customer base, shows a warning.
- [ ] Previews are cached by rule hash for a short time and time out after `PREVIEW_TIMEOUT`.

## F4. Content generation

- [ ] Content is generated for every channel × language × variant in the plan and **streams** to the UI
      as it is written.
- [ ] SMS: at most **160 characters**, counted after personalization at its maximum length, including the
      opt-out text added automatically.
- [ ] Email: subject (at most **80 characters**), preview text, headline, body, button text and link. The
      email uses a fixed layout; Claude writes fields, never raw HTML.
- [ ] Personalization uses a small part of Liquid: `{{ first_name }}`, `{{ first_name | default: "Merhaba" }}`.
      Only variables from the catalog are allowed. No loops or conditions.
- [ ] Available variables: `first_name`, `last_name`, `city`, `last_cart_product`, `last_cart_price`,
      `cart_item_count`, `loyalty_tier`, `discount`, `coupon_code`, `expiry_date`, `link`.
      Email address and phone number can never be used in content.
- [ ] Turkish case suffixes are never attached to a placeholder. Content in which a placeholder is
      directly followed by an apostrophe or a letter (`{{ city }}'da`) is rejected, and the retry asks
      Claude to rephrase around the placeholder.
- [ ] Every piece is checked against the limits. Failed pieces are retried with the errors, then marked
      for manual editing.
- [ ] A single piece can be regenerated or edited by hand. The email body is edited in a rich-text editor
      whose HTML is cleaned against an allowed-tag list on the server.
- [ ] When the plan changes after generation, only the content it affects is marked out of date and must
      be regenerated before approval: a new tone or new campaign values affect every piece, a new angle
      affects its variant, a new variant starts empty, and a new segment or schedule affects nothing.
- [ ] The marketer can ask for changes in plain language ("add Ankara", "make the SMS more urgent").
      Claude proposes a revised plan with a list of what changed, or revised content per language ×
      variant; the marketer sees old next to new and accepts or discards. Nothing is saved until accepted.

## F5. Localization

- [ ] Languages are data: a settings table with code, name and an enabled flag. TR and EN are seeded.
      Adding a language needs no code change.
- [ ] Content is generated for every enabled language present in the segment, written directly in that
      language.
- [ ] Each customer gets content in their language. If their language has no content, the fallback
      language (a system setting, TR by default) is used.
- [ ] Number, price and date variables are formatted per language (`1.299,90 TL` / `TRY 1,299.90`).

## F6. A/B variants

- [ ] Variants come from the brief ("two versions, one urgent and one friendly, 70/30").
- [ ] Up to `MAX_VARIANTS` (10) variants. Weights add up to 100.
- [ ] A customer's variant is decided by a hash of campaign id and customer id, so it is stable across
      retries and **the same on every channel**.
- [ ] Each customer receives exactly one variant per channel.
- [ ] The UI warns when a variant group would be very small.
- [ ] The dashboard compares variants on sent, delivered, failed, opened and clicked, showing the size of
      each group.

## F7. Review, editing and approval

- [ ] Campaign states (api): `draft → ready → approved → launched`, plus `cancelled`. Moves outside these
      transitions are refused.
- [ ] The preview shows every channel × language × variant piece with a real sample customer filled in
      and live character counters.
- [ ] Approval requires every piece to pass its checks. Approval freezes that exact content version
      (stored with its hash).
- [ ] Editing after approval moves the campaign back to `ready`.
- [ ] Simultaneous edits are detected with optimistic locking (409 with the current version).
- [ ] Approve, launch, pause, resume, cancel, retry and export accept an `Idempotency-Key` header and
      return the stored response for a repeated key.

## F8. Scheduling and quiet hours

- [ ] A campaign is launched to send now or at a future date and time.
- [ ] A scheduled campaign can be moved or cancelled until it starts.
- [ ] A schedule starts exactly once, also after restarts and with several workers.
- [ ] Quiet hours are set per channel (for example SMS 21:00–09:00) and applied in the **recipient's time
      zone**, with the system time zone as fallback.
- [ ] Messages falling inside quiet hours are held until the window ends, not dropped. Holding them does
      not use up retry attempts.
- [ ] Scheduling inside quiet hours shows a warning.

## F9. Sending

- [ ] When a send starts, the segment is frozen once (a snapshot with a fixed `as_of` time).
- [ ] The sender reads the frozen members page by page and creates message rows in one transaction per
      page. A unique key on `(campaign, customer, channel)` makes repeated pages harmless.
- [ ] Delivery jobs are created round robin across tenants with a short ready queue per channel, so one
      tenant's large campaign doesn't hold up another tenant's send for more than a few seconds.
- [ ] Launch, pause, snapshot polling and opt-outs run in their own queues, never behind deliveries.
- [ ] Content is filled in when the message row is created and stored, so retries send the same text.
- [ ] At most `RATE_LIMIT_*_PER_SECOND` (100) messages per second per channel, across all workers.
- [ ] Consent is applied when members are read and checked again for messages that waited longer than
      `CONSENT_RECHECK_AFTER`.
- [ ] Each provider call carries an idempotency key (`message_id` + generation). The mock provider ignores
      repeats.
- [ ] Errors are classified:
  - **Temporary** (408, 429, 5xx, timeouts, connection errors): retried with exponential backoff and
    random spread, honouring `Retry-After`, keeping the same idempotency key.
  - **Permanent for one recipient** (invalid number, rejected mailbox): the message fails, no retry.
  - **Systemic** (401/403, invalid sender account): the campaign is paused and an alert is shown.
- [ ] A circuit breaker per provider and channel stops calls while the provider is failing. Messages are
      postponed without using up attempts and resume when the breaker closes.
- [ ] Breaker state is shared by every sender process through Valkey, and only one process sends the
      test requests. Without Valkey, each process falls back to a local breaker.
- [ ] Admins can force a breaker open or closed (audited); the dashboard shows forced states.
- [ ] Each message has a maximum number of attempts and a total deadline. After that it is marked `dead`.
- [ ] A running send can be paused, resumed and cancelled.
- [ ] No message is ever sent twice to the same customer on the same channel for the same campaign.
- [ ] A message that is not sent on purpose is `skipped` with a reason: `no_consent`, `missing_contact`,
      `invalid_contact`, `suppressed`, or with a channel fallback `fallback_not_needed` (an earlier
      channel reached the customer).

## F10. Tracking and live dashboard

- [ ] The mock provider reports delivery status (delivered, failed) and simulated opens and clicks back to
      the sender. Repeated callbacks are ignored.
- [ ] Callbacks must carry a valid HMAC signature no older than `CALLBACK_MAX_AGE`; statuses only move
      forward; callbacks for unknown messages are acknowledged and counted.
- [ ] The campaign dashboard updates live over server-sent events: queued, sent, delivered, retrying,
      failed, dead, opened, clicked, skipped (by reason); broken down by channel, variant and language;
      with send speed and progress.
- [ ] The campaign list shows every campaign with its status and key numbers.
- [ ] Circuit breaker state is shown ("SMS provider unavailable, sending paused").

## F11. Failed recipients

- [ ] After a send, failed, dead and undelivered messages are listed with their failure reasons, in three
      groups: worth retrying (`dead`: unknown outcome, out of attempts or time), rejected by the provider
      (`failed`) and not delivered (`undelivered`). Skipped messages are counted by reason.
- [ ] The marketer can retry messages (permission `campaign.retry`). "Retry all" queues only the ones
      worth retrying; rejected ones can be selected by hand, since a retry goes to the same contact.
      Undelivered ones were accepted by the provider and can't be retried.
- [ ] A manual retry runs consent, quiet hours and rate limits again. A clearly rejected message gets a new
      idempotency key generation; an unknown outcome (timeout) keeps the same key.
- [ ] Failed recipients can be exported as CSV (permission `campaign.export`). Contact details are masked
      unless the user has `contact.unmask`. Cells starting with `=`, `+`, `-` or `@` are escaped.
- [ ] Retries and exports are written to the audit log.

## F12. Event and consent intake

- [ ] The segmentation service accepts batched events (`cart_add`, `purchase`, …) with a client
      `event_id` (duplicates are ignored) and a numeric `customer_id`.
- [ ] Customer features are safe against duplicate events: ingesting the same batch twice leaves every
      feature and every segment count unchanged (integration test).
- [ ] Consent changes (opt-in, opt-out per channel) come in through the same service.
- [ ] Per-customer features (`last_cart_add_at`, `last_purchase_at`, `total_orders`, `cart_open`, …) are
      updated as events arrive. They never go stale with time; time windows are applied at query time.
- [ ] Consent is eventually consistent: a change takes effect once stored in ClickHouse.
- [ ] A customer with no consent row for a channel has no marketing consent and is never messaged on it.
- [ ] Unsubscribing takes effect immediately: a signed unsubscribe link (email, with one-click
      `List-Unsubscribe` headers) or an SMS opt-out keyword writes a suppression the sender checks before
      every provider call, and sends the consent change to segmentation. Unsubscribe links work without
      signing in and can't be forged.
- [ ] A simulator service produces events and opt-outs so segment counts change visibly in the demo.
- [ ] Event intake uses ClickHouse async inserts and only answers 2xx once events are stored; the
      simulator sends batches rather than one event per request.
- [ ] Intake requires a secret ingest key per tenant (stored hashed); the tenant comes from the key.
- [ ] Intake answers with one result per `event_id` (`ok`, `drop` with a reason, `retry`); invalid events
      don't fail the whole batch. A retried request with the same `Idempotency-Key` inserts nothing twice.
- [ ] Body size is limited before and after decompression; batches, properties and strings have limits;
      timestamps far in the future are clamped to now and counted.
- [ ] Request volume is rate limited per key (429 with `Retry-After`); an overloaded ClickHouse gives 503
      with `Retry-After`.

## F13. Mocks

- [ ] **Mock provider:** configurable error, 429 (with `Retry-After`), timeout, invalid-recipient and
      authentication-failure rates; latency; idempotency; delivery, open and click callbacks with
      different rates per variant. Tests choose a fault with a request header.
- [ ] **Mock LLM:** imitates the Claude Messages API, streaming included, so the real SDK and our parsing
      are exercised. Scenarios: `valid`, `invalid_json`, `schema_error`, `refusal`, `slow`, chosen by a
      default setting or a request header.
- [ ] Everything runs without an API key.

## F14. Settings

- [ ] Admins manage enabled languages, the fallback language, the system time zone and quiet hours per
      channel from the UI.
- [ ] Settings use optimistic locking and are audited.

## F15. Metrics, health and version

- [ ] Every service exposes `/metrics` (Prometheus format), `/healthz`, `/readyz` and `/version` on its
      admin port. See [docs/observability.md](docs/observability.md).
- [ ] Every binary reports the git commit it was built from.

## F16. Setup, tests and quality

- [ ] `docker compose up` starts everything with seed data and the mocks, without an API key.
- [ ] `make test` runs unit and integration tests. `make lint` runs golangci-lint and the frontend linters.
- [ ] CI runs lint, tests, the frontend build and tests, builds the images and runs an end-to-end smoke test.
- [ ] README, DECISIONS.md and `docs/` match the code. `docs/configuration.md` is generated from the
      configuration structs.
- [ ] Commits follow Conventional Commits without a scope.

## F17. Tenant-ready multi-tenancy

- [ ] Every tenant-owned row in Postgres and ClickHouse carries a `tenant_id`; dev and test seed two
      tenants with their own customers, campaigns and users.
- [ ] The tenant is part of every UI and API URL: `/t/{tenant}/campaigns/…`. Links can be shared and two
      tenants can be open in two tabs.
- [ ] A user can belong to several tenants; the top bar has a tenant switcher listing their memberships.
      A tenant the user doesn't belong to returns 404.
- [ ] No request or response body contains `tenant_id`; services pass the tenant in the signed internal
      token.
- [ ] Postgres row-level security on every tenant-owned table: the column default fills `tenant_id`,
      `WITH CHECK` rejects another tenant's id, the app role can't update `tenant_id`, composite foreign
      keys stop cross-tenant references, and a missing tenant setting fails closed.
- [ ] ClickHouse queries always carry the tenant condition added by the compiler.
- [ ] Idempotency keys, rate-limiter buckets, caches, snapshots and live-update channels are scoped per
      tenant.
- [ ] A schema test fails when a tenant-owned table lacks row-level security, and leak tests prove that
      one tenant can't read, list, change or delete another tenant's data through any endpoint or store.

## F18. Internationalized frontend

- [ ] Every UI string lives in message catalogs (`web/src/i18n/locales/en.json`, `tr.json`); none is
      hard-coded in components. A lint check (`web/scripts/check-raw-text.ts`) rejects raw text in templates.
- [ ] TR and EN ship complete; CI fails when a key exists in one catalog but not the other. Adding a UI
      language means adding a catalog, no code change.
- [ ] The UI language is a user preference (stored on the user, default from the browser, fallback EN)
      and is independent of the campaign content languages (F5).
- [ ] Numbers, percentages, prices, dates and times are formatted with `Intl` for the UI locale; time
      zones are always named next to times.
- [ ] Plurals use the locale's plural rules; Turkish case mapping (İ/ı) and sorting use the `tr` locale.
- [ ] Nuxt UI's own component texts follow the UI locale.
- [ ] The API returns machine-readable error and check codes with parameters (`subject_over_limit`,
      `{limit: 80, actual: 86}`), never translated sentences; the frontend translates them.
- [ ] Layouts tolerate strings 40% longer than English and use logical CSS properties, so a
      right-to-left language could be added later.

## Out of scope (known limitations and future work)

| Item | Why not now |
|---|---|
| Personal-data check on the brief before LLM calls | Time and QA budget. No customer data is sent to the LLM by design; only the marketer's free text could contain it |
| Second-person approval | Time budget. RBAC is in place, so it is a rule on top |
| Saved segments with periodic refresh | Every campaign starts from a new brief; on-demand evaluation fits this flow |
| Automatic A/B winner selection | Needs a test phase and a second send phase |
| Unique coupon codes per customer | Needs a code pool and assignment without reuse |
| Turkish suffix filters (`{{ city \| locative }}`) | Content phrases around placeholders instead; filters need hand-written forms and name rules with edge cases |
| Limits on messages per customer (frequency capping) | Not asked for |
| SMS segment counting (GSM-7 / UCS-2) | The case defines the limit as 160 characters |
| Our own job queue implementation | River sits behind an interface; our own version is a stretch goal |
| Prometheus and Grafana in Compose | Metrics are exposed; collecting them is left to the environment |
| Per-tenant custom customer fields | Needs a per-tenant catalog and ClickHouse `Map`/`JSON` columns; the LLM schema becomes per tenant |
| Per-tenant provider accounts, breakers and rate limits | One provider account for every tenant in the demo |
| Per-tenant rate limits and quotas (send share, previews, LLM calls, API requests) | Round robin covers fairness in sending; quotas need plans and an admin UI |
| Tenant admin UI, tenant data export and deletion | Time budget; the data model already allows them |
