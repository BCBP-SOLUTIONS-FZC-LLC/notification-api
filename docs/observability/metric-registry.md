# notification-api Metric Registry

| Field | Value |
|---|---|
| Service | `notification-api` |
| Domain | `notification` |
| Standard | Enterprise Platform Observability Standard |
| Generated | CI (`metricslint --config .metricslint.yaml --generate-registry`) |
| Last reviewed | 2026-12-11 |

---

## Const Labels — injected centrally (Standard Rule 8)

All metrics registered through the labeled registerer (`metrics.LabeledRegisterer(base, env)`)
automatically carry the following const labels.  Instrumentation call sites **never** set these.

| Label | Value | Required by tier |
|---|---|---|
| `domain` | `notification` | Tier 1 |
| `service` | `api` | Tier 1, Tier 2 |
| `environment` | `ENVIRONMENT` env var (`development` \| `staging` \| `production`) | Tier 1, Tier 2 |

---

## Tier 1 — Platform Shared (`platform_*`)

Registered automatically by `platform-gincommon/v2` via `ObservabilityMiddlewares`.
This service does **not** define or register Tier 1 metrics directly.

| Metric | Type | Labels | Semantic |
|---|---|---|---|
| `platform_http_request_duration_seconds` | histogram | `method, path, status` | HTTP request latency (SLO source) |
| `platform_http_requests_total` | counter | `method, path, status` | HTTP request count |
| `platform_outbox_pending_events` | gauge | — | Outbox rows not yet published to SNS |

**SLO references:**

| SLO | Metric query |
|---|---|
| Inbox list 100 ms p99 | `histogram_quantile(0.99, rate(platform_http_request_duration_seconds_bucket{path="/api/v1/notifications",service="api"}[5m]))` |
| Unread count 30 ms p99 | `histogram_quantile(0.99, rate(platform_http_request_duration_seconds_bucket{path="/api/v1/notifications/unread-count",service="api"}[5m]))` |
| Availability 99.9 % | `1 - rate(platform_http_requests_total{status=~"5..",service="api"}[1h]) / rate(platform_http_requests_total{service="api"}[1h])` |

**Registry note:** Any new `platform_*` metric requires Platform Observability Registry ratification
before adoption. Submit proposed name, semantic definition, required labels, and aggregation
expectations to the observability governance board.

---

## Tier 2 — Domain Shared (`notifications_*`)

Registered by `notification-common/pkg/notifmetrics` via `notifmetrics.RegisterWithGincommon(labeledReg)`.
This service does **not** define or register Tier 2 metrics directly.

| Metric | Type | Labels | Semantic |
|---|---|---|---|
| `notifications_deliveries_total` | counter | `channel, type_code, status` | Delivery lifecycle transitions |
| `notifications_rls_violations_total` | counter | `table` | RLS policy violations by table |

**Semantic alignment requirement:** These metrics MUST have identical meanings across
`notification-api`, `notification-router`, `notification-dispatcher`, and `notification-jobs`.
Changes to Tier 2 semantics require domain registry approval.

**Allowed label values:**

`notifications_deliveries_total`:
- `channel`: `email` \| `in_app` \| `push` \| `slack` \| `teams`
- `type_code`: catalog type code (e.g. `work.task_assigned`) — bounded, ~67 values
- `status`: `pending` \| `held` \| `sent` \| `delivered` \| `failed` \| `suppressed` \| `cancelled`

`notifications_rls_violations_total`:
- `table`: `notifications` \| `notification_deliveries` \| `push_devices` \| `chat_integrations` \| `chat_user_links` \| `tenant_notification_settings`

---

## Tier 3 — Service-Specific (`notification_api_*`)

Registered by `internal/metrics.Init(labeledReg)` in `main()`.
Owned by the notification-api team. No cross-service semantic alignment required.

### Classification rationale (Standard decision tree)

For each metric:
1. Can it be emitted by IAM, Billing, Workflow with identical semantics? **NO** → not Tier 1.
2. Can it be emitted by router, dispatcher, jobs with identical semantics? **NO** → not Tier 2.
3. Therefore: **Tier 3** (`notification_api_*`).

---

### `notification_api_unread_cache_lookups_total`

| Field | Value |
|---|---|
| Type | counter |
| Endpoint | U-3 `GET /api/v1/notifications/unread-count` |
| Semantic | Every Valkey GET attempt for the per-user unread count, regardless of hit or miss |
| Labels | *(const labels only)* |
| Cardinality | O(1) |
| Alert | None; use as denominator for cache-hit-rate ratio alert |

---

### `notification_api_unread_cache_hits_total`

| Field | Value |
|---|---|
| Type | counter |
| Endpoint | U-3 |
| Semantic | Valkey GET hits; miss triggers SQL fallback |
| Labels | *(const labels only)* |
| Cardinality | O(1) |
| Derived metric | `cache_hit_rate = notification_api_unread_cache_hits_total / notification_api_unread_cache_lookups_total` |
| SLO target | > 90 % hit rate under steady load |

---

### `notification_api_slack_install_total`

| Field | Value |
|---|---|
| Type | counter |
| Endpoint | T-5 `GET /integrations/slack/callback` |
| Semantic | Completed Slack OAuth install flow; incremented at callback, not at initiation |
| Labels | `outcome` |
| Allowed values | `outcome`: `success` \| `failed` |
| Cardinality | O(2) series |

---

### `notification_api_teams_install_total`

| Field | Value |
|---|---|
| Type | counter |
| Endpoint | T-9 `GET /integrations/teams/callback` |
| Semantic | Completed Teams admin-consent flow; `failed` includes admin denial and state errors |
| Labels | `outcome` |
| Allowed values | `outcome`: `success` \| `failed` |
| Cardinality | O(2) series |

---

### `notification_api_callback_total`

| Field | Value |
|---|---|
| Type | counter |
| Endpoints | CB-1 `POST /hooks/slack/events`, CB-2 `POST /hooks/teams/messages` |
| Semantic | Provider callback events processed; incremented for every inbound event regardless of type |
| Labels | `provider`, `event_type`, `outcome` |
| Allowed values | `provider`: `slack` \| `teams`; `event_type`: bounded set of Slack/Teams event strings; `outcome`: `success` \| `rejected` \| `error` |
| Cardinality | O(2 × ~10 × 3) = O(60) series |
| Note | `rejected` = signature or JWT validation failed; `error` = internal processing error |

---

### `notification_api_integration_revocations_total`

| Field | Value |
|---|---|
| Type | counter |
| Endpoints | T-7 `DELETE /api/v1/tenant/integrations/slack`, T-11 `DELETE /api/v1/tenant/integrations/teams`, CB-1 (app_uninstalled / tokens_revoked) |
| Semantic | Successful integration revocations — the transaction committed (pending deliveries cancelled via ST-5, user links unlinked). Best-effort operations (OpenBao delete, I-1) are NOT required for increment. |
| Labels | `provider`, `trigger` |
| Allowed values | `provider`: `slack` \| `teams`; `trigger`: `admin` (T-7/T-11) \| `callback` (CB-1) |
| Cardinality | O(2 × 2) = O(4) series |
| Alert candidate | Sudden spike in `trigger="callback"` may indicate Slack/Teams workspace issues |

---

### `notification_api_suppression_removes_total`

| Field | Value |
|---|---|
| Type | counter |
| Endpoint | O-3 `DELETE /api/v1/operator/email-suppressions` |
| Semantic | Successful email suppression removals by an operator. Only incremented when a suppression row existed and was deleted; no-op removes (address not suppressed) are excluded. |
| Labels | *(const labels only)* |
| Cardinality | O(1) |
| Security signal | High rate may indicate bulk suppression removal; audit AL-5 for context |

---

### `notification_api_audit_log_failures_total`

| Field | Value |
|---|---|
| Type | counter |
| Endpoints | T-2 `PUT /api/v1/tenant/notification-settings` (config.tenant_setting.changed), O-3 DELETE (email.suppression_removed) |
| Semantic | Best-effort AL-5 HTTP call failures. Audit log unavailability must never block business operations (settings update or suppression remove). |
| Labels | *(const labels only)* |
| Cardinality | O(1) |
| Paging | **Non-paging.** Alert only on sustained elevation (e.g. > 5 failures in 5 minutes) as indicator of IAM Audit Log service degradation. |

---

## Prohibited Labels

The following labels are **never permitted** on any tier due to unbounded cardinality:

`user_id` · `email` · `tenant_id` · `request_id` · `event_id` · `session_id` · `correlation_id` · `trace_id`

CI enforces this via `.metricslint.yaml` `prohibited_labels`.

---

## Governance

| Action | Requirement |
|---|---|
| New Tier 1 (`platform_*`) metric | Platform Observability Registry ratification — submit semantic definition, required labels, allowed values, aggregation expectations |
| New Tier 2 (`notification_*`) metric | Domain Metric Registry approval — submit as above |
| New Tier 3 (`notification_api_*`) metric | notification-api team decision; update this file and `.metricslint.yaml` |
| New label on shared metric | Registry approval required; labels are part of the API contract |
| High-cardinality label on any metric | Prohibited; CI will fail |
