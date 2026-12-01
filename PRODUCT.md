# Product

<!-- impeccable:product-schema 1 -->

## Platform

web

## Stack

Vue 3 + TypeScript + Vite, Nuxt UI 4 (used without Nuxt, Tailwind CSS v4), TanStack Vue Query, Pinia,
ECharts, TipTap (through Nuxt UI's editor), Bun. Decided in DECISIONS.md (25). Desktop-first web app.

## Users

**Primary:** a lifecycle / CRM marketer at an e-commerce brand, at a desktop during the workday. They
launch several campaigns a week (cart reminders, discounts, re-engagement), write briefs in Turkish or
English, review generated SMS and email content, and watch sends while they run.

**Secondary:** an admin who manages users, roles, channel permissions, languages and quiet hours; a
viewer who only reads results.

**Evaluation audience:** this is a case study for Insider One (AI Software Engineer role). Insider
engineers review the working product, its code and its decisions.

## Product Purpose

Turn a campaign brief written in plain language into a ready-to-send campaign: Claude proposes the
audience segment, channels, schedule, A/B variants and the content for every channel × language ×
variant; the marketer reviews, edits and approves; the system sends reliably through a queue and shows
delivery live. Success: a marketer goes from brief to a running, trustworthy send in minutes, and always
understands what will be sent to whom.

## Positioning

Claude suggests, the human decides. Every AI proposal is visible, explained (`assumptions`,
`unsupported`), checked by the backend and editable before anything is sent. Reliability is visible,
not hidden: retries, rate limits, quiet hours and circuit breakers are shown as they happen.

## Operating Context

- Flow: brief → plan (segment rule, reach preview, channels, schedule, variants) → content grid
  (streamed, character counters, per-piece edit or regenerate) → approve → launch now or schedule →
  live dashboard → failed recipients (retry or export).
- Content is a grid: channel (SMS, email) × language (TR, EN, configurable) × variant (up to 10).
- Limits that shape the UI: SMS ≤ 160 characters, email subject ≤ 80 characters, both counted with
  personalization at its maximum length; placeholders such as `{{ first_name }}`; Turkish content never
  attaches suffixes to placeholders.
- Sending: 100 messages/second per channel, retries with backoff, `Retry-After`, quiet hours in the
  recipient's time zone, circuit breaker per provider and channel, pause/resume/cancel.
- Roles and channel permissions decide what each user sees and can do.

## Capabilities and Constraints

See FEATURES.md (F1–F16) and docs/architecture.md. All sending goes to a mock provider and all LLM
calls can go to a mock LLM; no real person receives messages. Customer data never goes to the LLM.

## Brand Commitments

Name: "Smart Campaign Composer" (short prefix `scc`).

UI copy never names a model, AI vendor or other brand: it says "the AI" ("yapay zekâ"), e.g. "AI proposal",
"The AI is reading the brief…". Code, docs and DECISIONS.md may name the provider.

**Visual direction (chosen by the user): Insider One's product UI is the reference.** Follow its
structure and density: a dark navy app frame beside a light blue-grey page, flat white panels with 1px
borders and small radii (no shadows), small uppercase panel titles, metric strips split by thin rules,
dotted-leader key–value rows, soft square status badges, saturated chart series on light gridlines.
Never use Insider One's logo, name, trademarks or marketing copy; the accent colour is our own (indigo in
the current mock), not Insider's orange. The working mock is `prototypes/insider-reference/`.

UI text in Turkish and English (i18n-ready, DECISIONS.md 33); campaign content in Turkish and English.

## Evidence on Hand

No real customers, metrics, logos or testimonials. All customer data, campaigns and numbers in mocks
and the demo are synthetic (seeded) and must be labelled as such where they could be mistaken for real.

## Product Principles

1. The human decides: nothing is sent without an explicit, informed approval.
2. Show the machine's reasoning and limits: assumptions, unsupported requests, check results, retries.
3. Reliability is a feature the user can see, not a log line.
4. Dense where the marketer works daily, calm where a decision is made.
5. Every number and claim on screen comes from the system, never decoration.

## Accessibility & Inclusion

WCAG 2.2 AA. Full keyboard operation of the wizard and grid. Status never conveyed by color alone
(sending, retrying, failed, breaker open). Turkish and English UI-content handling (İ/ı casing).
