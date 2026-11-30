# Observability

Every service exposes metrics, health and version on its admin port (`ADMIN_ADDR`, default `:9090`).
Prometheus and Grafana are not part of the Compose setup; the metrics are ready to be collected.

## Endpoints

| Endpoint | Purpose |
|---|---|
| `/metrics` | Prometheus format |
| `/healthz` | The process is alive |
| `/readyz` | Dependencies (databases, Valkey) are reachable; used by Compose and for traffic decisions |
| `/version` | Service name, git commit, build time, dirty flag, stage |

Distroless images have no shell, so Compose health checks run each binary's `healthcheck` command,
which calls its own `/readyz`.

## Logs

`log/slog`: text in dev and test, JSON in prod. Every request carries a request id that is passed to
other services and logged. Errors are logged once, where they are handled (the HTTP layer or the job
runner), never logged and returned. The marketer's brief and customer contact details are never logged.

## Metric rules

- Every metric we define starts with `scc_`. Go runtime and process metrics keep their standard
  `go_` and `process_` names.
- `snake_case` names, base units (`_seconds`, `_bytes`), `_total` on counters.
- Labels only take a small, fixed set of values. No `campaign_id`, `customer_id`, `message_id` or
  `user_id` labels. Routes are labelled by pattern (`/campaigns/{id}`).
- Per-campaign numbers on the live dashboard come from the sender's database, not from Prometheus.

## Every service

| Metric | Type | Labels |
|---|---|---|
| `scc_build_info` (value 1) | gauge | service, commit, stage |
| `scc_http_server_requests_total` | counter | route, method, code |
| `scc_http_server_request_duration_seconds` | histogram | route, method |
| `scc_http_client_requests_total` | counter | target, code |
| `scc_http_client_request_duration_seconds` | histogram | target |
| `scc_circuit_breaker_state` (0 closed, 1 half-open, 2 open) | gauge | target |
| `scc_circuit_breaker_transitions_total` | counter | target, to |
| `scc_circuit_breaker_forced` (1 when forced) | gauge | target, state (`open`, `closed`) |
| `scc_circuit_breaker_store_errors_total` | counter | target (Valkey unavailable; local fallback used) |
| Database connection pools: in use, idle, waiting | gauge | db |
| Go runtime and process collectors | — | — |

## api

| Metric | Type | Labels | Answers |
|---|---|---|---|
| `scc_llm_requests_total` | counter | prompt, model, outcome (`ok`, `invalid_output`, `refusal`, `error`) | How reliable is each prompt? |
| `scc_llm_request_duration_seconds` | histogram | prompt | |
| `scc_llm_time_to_first_token_seconds` | histogram | prompt | How quickly streaming starts |
| `scc_llm_tokens_total` | counter | prompt, kind (`input`, `output`, `cache_read`) | Cost; whether prompt caching works |
| `scc_llm_validation_retries_total` | counter | prompt | How often output fails our checks |
| `scc_campaign_transitions_total` | counter | from, to | |
| `scc_optimistic_lock_conflicts_total` | counter | entity | |
| `scc_idempotency_replays_total` | counter | route | |
| `scc_sse_connections` | gauge | — | |
| `scc_auth_logins_total` | counter | result | |
| `scc_unsubscribes_total` | counter | channel, source (`link`, `sms_keyword`) | |

## sender

| Metric | Type | Labels | Answers |
|---|---|---|---|
| `scc_messages_enqueued_total` | counter | channel | |
| `scc_message_attempts_total` | counter | channel, result (`success`, `retryable`, `permanent`, `systemic`) | Which error classes we see |
| `scc_messages_final_total` | counter | channel, status (`sent`, `failed`, `dead`, `skipped`, `cancelled`), reason (`no_consent`, `missing_contact`, `invalid_contact`, `suppressed`, or empty) | Final outcomes and why messages were skipped; `rate()` gives send speed |
| `scc_messages_deferred_total` | counter | channel, reason (`quiet_hours`, `rate_limit`, `retry_after`, `breaker_open`, `paused`) | Why messages wait |
| `scc_provider_request_duration_seconds` | histogram | channel, code_class | |
| `scc_ratelimit_wait_seconds` | histogram | channel | How hard the 100/s limit pushes back |
| `scc_delivery_callbacks_total` | counter | channel, status (`delivered`, `failed`, `opened`, `clicked`) | |
| `scc_callbacks_rejected_total` | counter | reason (`bad_signature`, `too_old`, `too_large`, `unknown_message`, `stale_status`) | |
| `scc_send_to_delivery_seconds` | histogram | channel | |
| `scc_dispatches` | gauge | status | |
| `scc_fanout_page_duration_seconds` | histogram | — | |
| `scc_feeder_admitted_total` | counter | channel | Jobs created by the round-robin feeder |
| `scc_feeder_tenants_waiting` | gauge | channel | Tenants with messages waiting for admission |
| `scc_admission_wait_seconds` | histogram | channel | Message created → admitted; shows whether tenants wait fairly |
| `scc_jobs_queued` | gauge | queue, state | Queue depth, read periodically from River |
| `scc_job_duration_seconds` | histogram | kind, outcome | |

## segmentation

| Metric | Type | Labels | Answers |
|---|---|---|---|
| `scc_segment_preview_duration_seconds` | histogram | outcome | Whether p95 stays under 1 s (see DECISIONS.md, 4) |
| `scc_segment_preview_cache_hits_total` / `scc_segment_preview_cache_misses_total` | counter | — | |
| `scc_rule_validation_failures_total` | counter | code | Which mistakes the LLM makes most |
| `scc_snapshot_duration_seconds` | histogram | outcome | |
| `scc_snapshot_members` | histogram | — | Segment sizes |
| `scc_clickhouse_query_duration_seconds` | histogram | query (`preview`, `snapshot`, `members`, `ingest`) | |
| `scc_events_ingested_total` | counter | type | |
| `scc_events_rejected_total` | counter | reason | Per-event `drop` results |
| `scc_event_adjustments_total` | counter | reason (`future_timestamp_clamp`) | |
| `scc_ingest_auth_failures_total` | counter | — | Wrong or revoked ingest keys |
| `scc_consent_changes_total` | counter | channel, action | |

## mockprovider

| Metric | Type | Labels |
|---|---|---|
| `scc_mock_faults_injected_total` | counter | kind (`error`, `429`, `timeout`, `auth`, `invalid_recipient`) |

Comparing injected faults with the sender's attempts, deferrals and breaker transitions shows the
reliability logic at work.

## Example alerts

| Alert | Expression idea |
|---|---|
| Provider breaker open > 1 minute | `scc_circuit_breaker_state{target=~"provider.*"} == 2` for 1m |
| Dead messages above 1% | `rate(scc_messages_final_total{status="dead"}[5m]) / rate(scc_messages_final_total[5m]) > 0.01` |
| LLM invalid output above 10% | `rate(scc_llm_requests_total{outcome="invalid_output"}[15m]) / rate(scc_llm_requests_total[15m]) > 0.1` |
| Segment preview p95 above 1 s | `histogram_quantile(0.95, rate(scc_segment_preview_duration_seconds_bucket[5m])) > 1` |
| Queue growing while sending at the limit | `deriv(scc_jobs_queued[10m]) > 0` and send rate near the limit |
