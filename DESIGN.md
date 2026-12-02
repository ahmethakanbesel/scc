# Design

The visual system of the Smart Campaign Composer UI. It is built with Nuxt UI 4 (used without Nuxt) and
Tailwind CSS v4; tokens live in `web/src/assets/main.css`.

## Character

An operations tool for a CRM marketer who works in it every day: dense, calm, exact. Flat panels on a
light blue-grey page beside a dark navy rail. Colour carries status and data, not decoration. Every
number on screen comes from the system.

## Layout

- **Shell:** a fixed dark navy rail (15 rem) on the inline start with the product name, the primary
  action ("New campaign"), navigation, the tenant switcher and the signed-in user. The page area is the
  light canvas; each page has a header bar (title, breadcrumbs, page actions) and a scrolling body.
- **Panels:** white, 1 px border, 4 px radius, no shadows. A panel has a small uppercase title row and
  optional actions on the inline end.
- **Grid:** pages are 12-column with 16 px gaps; dashboards use full width, forms and reading views cap
  at 64 rem.
- **Desktop first.** Below 1024 px the rail collapses to a drawer and panels stack.

## Tokens

| Token | Value | Use |
|---|---|---|
| `--color-rail` | `#101731` | Navigation rail |
| `--color-canvas` | `#f2f4f8` | Page background |
| `--ui-bg` | `#ffffff` | Panels |
| `--ui-bg-muted` / `-elevated` / `-accented` | `#f6f7fa` / `#eef1f6` / `#e2e6ee` | Table stripes, hover, selected |
| `--ui-border` / `-muted` / `-accented` | `#e2e6ee` / `#edf0f4` / `#cfd5e0` | Panel borders, rules, inputs |
| `--ui-text-highlighted` / `text` / `toned` / `muted` / `dimmed` | `#121a2e` / `#283146` / `#3c465c` / `#556078` / `#687287` | Text levels |
| Primary `scc` | indigo scale, `scc-600` `#5745db`, `scc-700` `#4837bf` | Actions, focus, active navigation, live indicators |
| Semantic | success emerald-700, warning amber-700, error red-700, info sky-700 | Status only |
| Chart series | SMS `#5745db`, email `#0b7fc7`, variants from the indigo/azure/amber family | Data |
| `--ui-radius` | `0.25rem` | Everything |

The rail re-scopes Nuxt UI tokens (`.scc-rail`) so stock components read on navy.

## Type

- **Plus Jakarta Sans** for UI text, **JetBrains Mono** for placeholders, ids, rule JSON and SMS
  previews. Both self-hosted.
- Sizes: page title 20/28 bold; panel title 11/16 bold, uppercase, `0.07em` tracking, `text-toned`; body
  13/20; table 13/20; captions 12/16; metric values 24/32 semibold.
- Numbers always use tabular figures and are formatted with `vue-i18n` (`n`, `d`).

## Patterns

- **Metric strip:** a row of label/value cells split by 1 px rules inside one panel (the rules survive
  wrapping); the value is large, the label small and muted. A status tone colours the value; the note
  below explains the number and stays muted.
- **Key–value rows:** label, dotted leader, value (`.kv`). Used for plan details, settings summaries and
  message details.
- **Status badges:** Nuxt UI `UBadge`, `subtle` variant, square, always with an icon and a word, never
  colour alone. Campaign, dispatch and message states each have a fixed icon and colour.
- **Content grid:** channel × language × variant cells. Two views: *As received* (the default) shows the
  API's `example`, filled in with the catalog's example customer and link and ending with the SMS opt-out
  line; *Template* shows placeholders as mono chips. Each cell has a character counter at maximum length
  (`86 / 80` turns error), the SMS budget explained in words, check results, and edit and regenerate
  actions. While the AI writes, the cell shows the fields parsed from the stream with a caret, never raw
  JSON, and a live region announces each finished piece.
- **Send review:** approving and launching open one dialog that gathers what the send will do: matching
  and reachable customers (split by fallback), expected messages, a warning when fewer than half can be
  reached, when it counted, send time, quiet hours, languages, variants and how many pieces pass. After
  approval the launch step moves into the page body ("Review and send"), away from where Approve was, and
  takes focus.
- **Live indicators:** a pulsing dot for live data and a caret for streaming text; both stop under
  `prefers-reduced-motion`.
- **Charts:** ECharts, light grid lines, saturated series, no gradients or 3D, legends and tooltips
  translated, axis numbers through `vue-i18n`.
- **Reliability states** (retrying, waiting on quiet hours, breaker open, paused) appear in the metric
  strip and as badges with an explanation, not only in logs.
- **Forms:** labels above fields, help text below, errors from API codes translated inline; destructive
  actions and access changes (cancel, remove, revoke, role or channel change) ask in a confirmation
  dialog that says what will happen.
- **Type floor:** nothing below 11 px; small badges are 11/16, page titles 20/28 bold (set in the Nuxt
  UI theme in `vite.config.ts`).
- **Empty and loading states:** skeletons shaped like the content; empty states explain the next step.

## Accessibility

WCAG 2.2 AA: text contrast at least 4.5:1, visible focus rings in `scc-600` (rail: `scc-300`), full
keyboard use of the wizard and the grid, status never by colour alone, live regions for streamed
content and send progress. Logical CSS properties only (`ms-`, `pe-`, `start`, `end`).

## Don'ts

- No shadows, gradients, glassmorphism or decorative illustrations.
- No raw text in templates; every string comes from the i18n catalogs.
- No third-party brand names, logos or copy.
