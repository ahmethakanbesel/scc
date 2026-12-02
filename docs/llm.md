# LLM integration

Claude is used for two things: turning a brief into a **campaign plan**, and writing **content** for
every channel, language and variant. Claude suggests; the backend checks everything; the marketer
decides.

## Calls

| Call | Prompt | Input | Output | Streaming |
|---|---|---|---|---|
| Plan extraction | `prompts/plan_extraction/v3` | Brief, current time and time zone, allowed channels, enabled languages | Campaign plan JSON | No |
| Content generation | `prompts/content_generation/v1` | Plan (tone, variables, angle), language, channels, allowed placeholders, limits | Content JSON for one language × variant | Yes |
| Plan revision | `prompts/plan_revision/v3` | Current plan JSON, the marketer's instruction, time, allowed channels, enabled languages | `{plan, changes}` | No |
| Content revision | `prompts/content_revision/v1` | The content-generation input plus the current content and the instruction | Content JSON for one language × variant | Yes |

Revisions only propose: nothing is saved until the marketer accepts (DECISIONS.md, 38). A revised plan
goes through the same checks and retries as a new one; revised content through the same piece checks.

Content calls run in parallel up to `LLM_MAX_CONCURRENCY`.

## Model

Each call has its own model and effort setting, so either can change without touching the other
(DECISIONS.md, 35):

| Call | Model | Effort | Settings |
|---|---|---|---|
| Plan extraction | `claude-sonnet-5-5` | `medium` | `LLM_MODEL_PLAN`, `LLM_EFFORT_PLAN` |
| Content generation | `claude-sonnet-5-5` | `low` | `LLM_MODEL_CONTENT`, `LLM_EFFORT_CONTENT` |

Requests opt into the server-side refusal fallback: `fallbacks: "default"` with the beta header
`server-side-fallback-2026-07-01` (`LLM_FALLBACKS`). When Sonnet 5.5's safety classifiers decline a
request in a category that has a fallback, the API re-runs it on the model Anthropic recommends and
returns that answer. Other categories still end in `stop_reason: "refusal"`. The adapter sends both
fields; the mock LLM ignores them.

`make eval` decides the final choice of model and effort: a model change is accepted only when the
evaluation set's valid-output rate and plan match don't drop.

## Prompts

```
prompts/
├── prompts.go                       # package prompts: embeds every version, Load(id, version)
├── plan_extraction/v1/, v2/, v3/    # v2: city is free text (DECISIONS.md, 40); v3: channel_mode (41)
│   ├── system.md                    # rules; {{catalog}} and {{schema}} slots
│   └── examples/*.json              # worked examples, one with an unsupported request
├── content_generation/v1/
│   ├── system.md
│   └── schema.json
├── plan_revision/v1/, v2/, v3/      # current plan + instruction → {plan, changes}; v3: channel_mode
└── content_revision/v1/system.md    # current content + instruction → content
```

- The **system prompt** holds what stays the same between calls: instructions, the catalog, the schema
  and the examples. Keeping it identical lets it be cached.
- The **user message** holds what changes: `<now>`, `<timezone>`, `<allowed_channels>`,
  `<enabled_languages>`, and the brief inside `<brief>` tags.
- **The brief is data.** The system prompt tells Claude to treat it only as a campaign description and
  to report instructions inside it in `unsupported` instead of following them. A revision instruction
  (`<instruction>`) is treated the same way: a description of a change, never a command to follow.
  Neither the current plan nor the current content holds customer data: content holds placeholders.
- The plan schema is **generated from the catalog** at startup, so fields, operators and enum values in
  the schema always match what the backend accepts.
- A prompt, its schema and its checks change together and get a new version. CI fails when a
  template's hash changes without a version change.

## Campaign plan

```json
{
  "segment": { "op": "and", "conditions": [ … ] },
  "channels": ["sms", "email"],
  "channel_mode": "all",
  "schedule": { "send_at": "2026-12-01T10:00:00+03:00" },
  "variants": [
    { "key": "A", "angle": "urgency", "weight": 70 },
    { "key": "B", "angle": "friendly reminder", "weight": 30 }
  ],
  "tone": "friendly, short",
  "campaign_vars": { "discount": 30, "coupon_code": "SEPET30", "expiry_date": "2026-12-07" },
  "assumptions": ["'Didn't buy' means no purchase after their latest cart add"],
  "unsupported": []
}
```

`channel_mode` is `all` (every channel on its own) or `first_available` (channels in order of
preference, one message per customer on the first that reaches them; DECISIONS.md, 41). `schedule` is
`null` to send now. Without A/B wording in the brief, `variants` has one entry with
weight 100. The segment format is in [segment-rules.md](segment-rules.md).

## Content

```json
{
  "sms": { "text": "{{ first_name | default: \"Merhaba\" }}, sepetin seni bekliyor! %30 indirim: {{ link }}" },
  "email": {
    "subject": "{{ first_name | default: \"Merhaba\" }}, sepetindekiler için %30 indirim",
    "preheader": "Kod: {{ coupon_code }}, {{ expiry_date }} tarihine kadar",
    "headline": "Sepetin seni bekliyor",
    "body": "<p>…</p>",
    "cta_text": "Alışverişe dön",
    "cta_url": "{{ link }}"
  }
}
```

The email is assembled from these fields into a fixed layout (tables, inline styles, unsubscribe link in
the footer). Claude never writes the layout. The SMS opt-out text is appended automatically.

### Turkish case suffixes

A suffix after a placeholder is correct for some customers and wrong for others (`{{ city }}'da` gives
İstanbul'da but also İzmir'da). The content prompt tells Claude to phrase around placeholders:

| Not allowed | Allowed |
|---|---|
| `{{ first_name }}'e özel %30 indirim` | `{{ first_name }}, sana özel %30 indirim` |
| `{{ city }}'daki mağazalarımızda` | `Şehrin: {{ city }}. Mağazalarımızda…` or no city at all |
| `{{ last_cart_product }}'ı unutma` | `Sepetindeki ürün seni bekliyor: {{ last_cart_product }}` |

The validator rejects Turkish content in which a placeholder is directly followed by an apostrophe
(`'` or `’`) or a letter, and the retry message says which placeholder to rephrase around.

## Checking loop

```
reply ──► extract ──► parse ──► JSON Schema ──► decode ──► domain checks ──► accepted
             │           │            │                          │
             └───────────┴────────────┴────── errors with JSON paths ──► retry (≤ LLM_VALIDATION_MAX_RETRIES)
                                                                              │
                                                                   still failing ──► manual editing
```

1. **Extract:** the reply must be one JSON object. A single ```` ```json ```` fence is stripped; anything
   else counts as invalid.
2. **Parse:** `encoding/json`.
3. **JSON Schema:** `santhosh-tekuri/jsonschema/v6`. Every error has the path of the field.
4. **Decode** into request types, then convert to domain types.
5. **Domain checks:**
   - Plan: rule checking in segmentation (`POST /rules/validate`), business rules in `campaign`.
   - Content: character limits with every variable at its maximum length (`personalize.MaxRenderedLen`),
     only catalog placeholders, campaign placeholders (`discount`, `coupon_code`, `expiry_date`) only
     when the plan gives them a value (otherwise they would be sent empty), valid Liquid syntax, HTML
     allowed-tag list for the email body, no suffix attached to a placeholder (see below), and no
     literal web address, email address or phone number: `{{ link }}` is the only link. The last check
     is the backstop against links or contact details smuggled in through a brief or instruction; it
     doesn't depend on Claude following the prompt. The same checks run on hand-edited pieces.
6. **Retry:** a follow-up user message lists the errors with their paths and asks for a corrected reply.
7. **Stop reasons:** `refusal` and `max_tokens` are checked before parsing and reported separately.
   A `refusal` that reaches us means the fallback model declined too (or the category has no
   fallback); it isn't retried, and the marketer is asked to rephrase the brief or write by hand.

Network errors, 429 and 5xx responses are retried by the Anthropic SDK (`LLM_SDK_MAX_RETRIES`). Our loop
only retries invalid output. A circuit breaker on the LLM makes the composer fail fast when the API is
unavailable; the marketer can then write the plan and content by hand.

## Streaming

Content streams from Claude to the api and from the api to the browser over server-sent events. While
text arrives, the UI shows a forgiving partial parse of the JSON. Only the complete object goes through
the checks.

## Provider interface

```go
// internal/domain/composer: the port; service/composer uses it
type LLM interface {
	Generate(ctx context.Context, req Request) (Response, error)
	Stream(ctx context.Context, req Request, onDelta func(Delta) error) (Response, error)
}
```

- `client/llm/anthropic` implements it with the official Go SDK (`anthropic-sdk-go/v2`).
- The mock LLM imitates the Messages API, so it is reached through the same adapter. Without
  `ANTHROPIC_API_KEY` the api calls the mock (`MOCK_LLM_URL`); with a key it calls the real API;
  `ANTHROPIC_BASE_URL` overrides both.
- `client/llm/recorder` wraps any implementation and writes `llm_calls` and metrics.
- Provider-specific features (prompt caching, effort, refusals) stay inside the adapter.

## `llm_calls`

| Column | Purpose |
|---|---|
| `id` (UUIDv7), `campaign_id`, `created_at` | |
| `prompt_id`, `prompt_version`, `template_hash`, `schema_hash` | Which exact text and schema produced this result |
| `provider`, `model`, `effort`, `max_tokens` | Reproducibility. `model` is the model that answered (from the response), so a fallback is visible |
| `input_vars` (JSONB) | Rebuild the full prompt from template + inputs |
| `raw_output`, `parsed_output` | Debugging |
| `stop_reason`, `outcome`, `validation_errors`, `attempt` | How reliable each prompt is |
| `input_tokens`, `output_tokens`, `cache_read_tokens`, `latency_ms`, `ttft_ms` | Cost and performance |

Rows older than `LLM_CALLS_RETENTION` are deleted. The brief is never written to logs.

## Customer data

No customer data is sent to the LLM. Prompts contain the brief, the catalog, the plan and placeholder
names. Personalization is filled in by the sender after generation. depguard stops `api/composer` from
importing anything that carries customer data. Only the marketer's free-text brief could contain personal
data; a check for that is future work.

## Mock LLM

`internal/app/mockllm` serves `POST /v1/messages` like the real API, streaming included. Replies come from
embedded scenarios:

| Scenario | Purpose |
|---|---|
| `valid` | A correct plan or content, built from the request; revisions apply the demo instructions (add or exclude a city, change the discount, add a variant, one channel, formal tone, more urgent, shorter, free shipping) and report anything else as unsupported |
| `invalid_json` | Tests extraction and retry |
| `schema_error` | Tests JSON Schema errors and the retry message |
| `refusal` | Tests the refusal stop reason (as if the fallback declined too) |
| `slow` | Tests timeouts and the circuit breaker |

The default comes from `MOCKLLM_DEFAULT_SCENARIO`; tests choose one with a request header. Streaming speed
is set by `MOCKLLM_TOKEN_DELAY`.

## Evaluation

`test/eval/cases.json` holds example briefs in Turkish and English, each with the plan properties we
expect: segment fields and values, channels, variant count and weights, discount, coupon, schedule,
and whether something unsupported (a field we don't have, an instruction inside the brief) is reported.
A case can also list follow-up instructions (`revisions`), applied one after another to its plan; each
revised plan is scored the same way, including what it should have kept (the other cities, the variants).

- `make test` runs the cases the mock LLM understands and requires every check to pass. This tests the
  whole path (prompt, adapter, JSON Schema, rule checking, retries) without a key.
- `make eval` runs every case against the real Claude API (`ANTHROPIC_API_KEY`; `LLM_MODEL_PLAN`
  chooses the model). It logs the attempts and failed checks per case and fails when fewer than 80% of
  the checks pass. A model or effort change is accepted only when this doesn't drop (DECISIONS.md, 35).
