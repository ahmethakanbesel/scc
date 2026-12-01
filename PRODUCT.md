# Product

<!-- impeccable:product-schema 1 -->

## Platform

Web, desktop-first. Vue 3 + Nuxt UI 4 (without Nuxt), Bun (DECISIONS.md, 25).

## Users

A CRM marketer at an e-commerce brand who writes briefs in Turkish or English, reviews generated content
and watches sends; an admin who manages users, permissions, languages and quiet hours; a viewer who only
reads results.

## Product Purpose

Brief in plain language → the AI proposes segment, channels, schedule, variants and content → the
marketer edits and approves → reliable sending with a live dashboard. Features: FEATURES.md.

## Brand Commitments

- UI copy never names a model or vendor: it says "the AI" ("yapay zekâ").
- Visual style: dark navy sidebar, light blue-grey page, flat white panels with 1px borders and small
  radii, small uppercase panel titles, an indigo accent. Tokens and patterns: DESIGN.md.
- All data in the demo is synthetic.

## Product Principles

1. Nothing is sent without an explicit, informed approval.
2. Show the AI's assumptions, unsupported requests and check results.
3. Reliability is visible: retries, rate limits, quiet hours and breakers show as they happen.
4. Every number on screen comes from the system.

## Accessibility & Inclusion

WCAG 2.2 AA, full keyboard use, status never shown by colour alone, Turkish casing (İ/ı) handled.
