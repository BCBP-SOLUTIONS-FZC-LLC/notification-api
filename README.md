# notification-api

The Notification Inbox Service — the **notification delivery and inbox system of record** in the XpertPMS / Tender platform. Owns: persistent in-app notifications, unread counts and read state, push-device registration, Slack and Microsoft Teams integration lifecycle (OAuth install/revoke), per-tenant notification settings, the system-send entrypoint for background jobs, and the notification-type catalog.

**Repository:** `github.com/BCBP-SOLUTIONS-FZC-LLC/notification-api`
**Module:** Go 1.27.5 · private module · deployed as a **single binary** from one image (`cmd/server`)
**Design:** Refines the XpertPMS Notification HLD §4; LLD **rev 0.6.0** (`docs/lld/lld-notification-api.md`) — where LLD and HLD disagree, HLD is authoritative.

---

## Mental model

| This service owns | It does NOT own |
|---|---|
| `notifications` — per-user inbox rows (type code, title, body, deep link, collapse count, read/archived state) | Notification routing decisions — which channels to deliver to (notification-router) |
| `outbox_events` — transactional outbox for `NotificationCreated` / `NotificationRead` events | Outbox polling and SNS publishing (notification-jobs) |
| `tenant_notification_settings` — per-tenant allowed channels, external content policy, `record_version` (optimistic lock) | Real-time WebSocket badge push (Workflow Stream Gateway consumes `NotificationRead`) |
| `chat_integrations` — Slack/Teams OAuth integration records per tenant (state: active/revoked/error) | Keycloak credentials, JWT issuance — this service **never** calls Keycloak |
| `chat_user_links` — per-user Slack/Teams conversation references (`ConversationReference` for Teams) | Display identity, full name, email (IAM User Profile — called only for suppression checks) |
| `push_devices` — push-notification device tokens (android/ios/web) per user | Background job scheduling (notification-jobs owns all CronJobs) |
| `delivery_records` — delivery attempt outcomes per notification per channel | Email rendering and sending at scale (notification-router) |
| Slack bot-token lifecycle — write to OpenBao at install, delete at revoke | SNS/SQS fan-out infrastructure (notification-jobs / notification-router) |
| Slack HMAC signature verification, Teams Bot Framework JWT verification | Audit records — AL-5 writes are best-effort, an Audit Log outage never fails a request |

**Core's only cross-service synchronous calls:** OpenBao (Slack token store), IAM Audit Log (best-effort write), IAM User Profile (email for suppression), Slack API (`oauth.v2.access` token exchange at install, `auth.revoke` at uninstall), and optionally Teams OAuth (admin consent).

---

## Why this service exists

Every notification that appears in the Tender web-shell inbox originates here: either a background job calls the system-send endpoint and notification-api writes the row atomically with an outbox event, or a user reads/archives a notification and notification-api emits a `NotificationRead` event that triggers a real-time badge update. Centralising that inbox behind one service means:

- The outbox pattern guarantees exactly-one-write semantics: a `2xx` from any mutating endpoint means the `outbox_events` row is committed and delivery will happen at-least-once.
- Unread count accuracy is maintained via Valkey with database fallback — no staleness visible to the user.
- Slack and Teams integration state has one authoritative owner (this service's `chat_integrations` table), one HMAC/JWT verification path, and one OpenBao key-management boundary.
- Tenant notification settings (allowed channels, external content policy) have one write path with optimistic concurrency, so a Billing plan downgrade and a manual admin change can never silently overwrite each other.

This is enforced structurally: `internal/core/service` depends only on `internal/core/port` interfaces — never on a vendor DB type directly — and the composition root `cmd/server/wiring.go` is the only place concrete adapters are injected.

---

## API overview

**32 active routes** across five route prefixes (`/api/v1/*`, `/integrations/*`, `/hooks/*`, `/internal/v1/*`, `/asyncapi.yaml`). Source of truth: `internal/adapter/inbound/http/router/routes.go`. Generated REST contract: `docs/swagger/openapi.json` (`make swag`) — not hand-authored. Retired route IDs are never reused.

**Middleware chain:** `gincommon.ObservabilityMiddlewares` (PanicRecovery → RequestID → Tracing → CorrelationHeaders → Metrics → Logging → Timeout 30 s) on every route. The `/api/v1` group adds `gincommon.ProtectedMiddlewares` (RequireAuth → ContextMiddleware) → `GUCBridgeMiddleware` (binds `app.tenant_id` transaction-locally, RLS-1) → `requireJSONContentType` (415 on non-JSON POST/PUT/PATCH). The service trusts gateway-injected headers (`x-user-id`, `x-tenant-id`, `x-tenant-roles`) under mesh mTLS — no JWT parsing.

### User routes (11) — `/api/v1/notifications`, `/api/v1/push-devices`, `/api/v1/me/*`

| ID | Method | Path | Purpose |
|---|---|---|---|
| U-1 | GET | `/api/v1/notifications` | List inbox (cursor-paged by `created_at,id`; `limit` 1–100 default 20; optional `category`, `is_read`, `is_archived` filters) |
| U-3 | GET | `/api/v1/notifications/unread-count` | Unread badge count — Valkey primary path; Postgres fallback on cache miss |
| U-4 | POST | `/api/v1/notifications/:id/read` | Mark notification read (emits `NotificationRead` outbox event in same tx) |
| U-5 | POST | `/api/v1/notifications/read-all` | Mark all unread notifications read for the current user |
| U-6 | POST | `/api/v1/notifications/:id/archive` | Archive a notification (soft-delete from inbox) |
| U-7 | POST | `/api/v1/push-devices` | Register a push device token (`platform`: android/ios/web) |
| U-8 | DELETE | `/api/v1/push-devices/:id` | Unregister push device |
| U-9 | GET | `/api/v1/me/channels` | List user's available notification channels (checks suppressions, integration status) |
| U-10 | POST | `/api/v1/me/chat-links/:provider/relink` | Re-link user's Slack/Teams conversation reference after a workspace re-auth |
| U-11 | POST | `/api/v1/me/chat-links/:provider/confirm` | Confirm a pending chat-link (e.g. after a conversationUpdate from Teams bot) |
| U-12 | DELETE | `/api/v1/me/chat-links/:provider` | Unlink user's Slack/Teams chat association |

### Catalog route (1) — `/api/v1/notification-types`

| ID | Method | Path | Purpose |
|---|---|---|---|
| A-1 | GET | `/api/v1/notification-types` | List available notification type codes from the catalog (`system_send: true/false`, urgency levels) |

### Tenant-admin routes (12) — `/api/v1/tenant/*`, `RequireTenantAdmin()` gate

| ID | Method | Path | Purpose |
|---|---|---|---|
| T-1 | GET | `/api/v1/tenant/notification-settings` | Get tenant's allowed channels and external content policy (`record_version` for optimistic lock) |
| T-2 | PUT | `/api/v1/tenant/notification-settings` | Update tenant settings — `400 invalid_channels` if `in_app` removed; `409 version_conflict` on stale `record_version` |
| T-3 | GET | `/api/v1/tenant/integrations` | List all active Slack/Teams integration records for the tenant |
| T-4 | POST | `/api/v1/tenant/integrations/slack/install` | Generate Slack OAuth authorize URL with signed state token; `409 already_installed` if active |
| T-5 | GET | `/integrations/slack/callback` | Slack OAuth callback — verifies state JWT, exchanges `code` for access token, writes to OpenBao, emits audit entry |
| T-6 | PUT | `/api/v1/tenant/integrations/slack/default-channel` | Set default Slack channel for tenant-wide notifications |
| T-7 | DELETE | `/api/v1/tenant/integrations/slack` | Uninstall Slack — calls `auth.revoke`, deletes OpenBao token, marks integration revoked |
| T-8 | POST | `/api/v1/tenant/integrations/teams/install` | Generate Teams admin-consent URL with signed state token; `409 already_installed` if active |
| T-9 | GET | `/integrations/teams/callback` | Teams OAuth callback — verifies state JWT, exchanges code for tenant access token |
| T-10 | PUT | `/api/v1/tenant/integrations/teams/default-channel` | Set default Teams channel for tenant-wide notifications |
| T-11 | DELETE | `/api/v1/tenant/integrations/teams` | Uninstall Teams integration |
| T-12 | GET | `/api/v1/tenant/users/:id/delivery-status` | Get delivery status records for a specific user (operator visibility for support) |

### Operator routes (4) — `/api/v1/operator/*`, `RequireOperatorRole()` gate

| ID | Method | Path | Purpose |
|---|---|---|---|
| O-1 | GET | `/api/v1/operator/tenants/:tenant_id/notifications/preview` | Preview a notification as it would appear to a user (operator support tool) |
| O-2 | POST | `/api/v1/operator/tenants/:tenant_id/deliveries/:delivery_id/resend` | Force-resend a failed delivery (operator remediation) |
| O-3 | GET | `/api/v1/operator/email-suppressions` | Look up email suppression record (bounce/complaint) |
| O-3 | DELETE | `/api/v1/operator/email-suppressions` | Remove an email suppression record (after user consent) |

### Provider callbacks (2) — `/hooks/*`, signature-verified inside handler

| ID | Method | Path | Caller | Auth |
|---|---|---|---|---|
| CB-1 | POST | `/hooks/slack/events` | Slack Events API | `X-Slack-Signature` HMAC-SHA256 verified in handler |
| CB-2 | POST | `/hooks/teams/messages` | Microsoft Teams Bot Framework | Bot Framework JWT verified in handler |

### Internal route (1) — `/internal/v1/*`, Istio AuthorizationPolicy (notification-jobs SA only)

| ID | Method | Path | Caller | Purpose |
|---|---|---|---|---|
| I-1 | POST | `/internal/v1/notifications/system` | notification-jobs | System-send: insert one notification per recipient, emit `NotificationCreated` per new row (NT-1 idempotent) |

### Utility (1)

| Method | Path | Purpose |
|---|---|---|
| GET | `/asyncapi.yaml` | Serves embedded `api/asyncapi.yaml` — unauthenticated, for tooling and consumers |

---

## Cross-service dependencies

### Services that call notification-api (inbound callers)

| Caller | Route(s) | Protocol | Admission | Notes |
|---|---|---|---|---|
| **notification-jobs** | `POST /internal/v1/notifications/system` (I-1) | Istio mesh (SA auth) | Istio AuthorizationPolicy: `notification-jobs` ServiceAccount only | Background system-send (e.g. integration alert when Slack token expires) |
| **API Gateway (Envoy)** | All `/api/v1/*` tenant/user/operator routes | HTTPS → mesh (mTLS) | NetworkPolicy: gateway namespace + API port | Forwards `x-tenant-id`, `x-user-id`, `x-tenant-roles` headers after JWT verification |
| **Slack Events API** | `POST /hooks/slack/events` (CB-1) | HTTPS (Slack-signed) | `X-Slack-Signature` HMAC-SHA256 (signing secret) | `app_uninstalled`, `tokens_revoked` lifecycle events; `url_verification` challenge |
| **Microsoft Teams Bot Framework** | `POST /hooks/teams/messages` (CB-2) | HTTPS (Bot Framework JWT) | Bot Framework JWT validated against `TEAMS_BOT_APP_ID` | `conversationUpdate` (user installed/uninstalled bot), `message` activity types |
| **web-shell / frontend** | All inbox widget routes (U-1, U-3, U-4, U-5, U-6, U-7, U-8) | Via API Gateway | Gateway-authenticated (`x-tenant-id`, `x-user-id`) | In-app notification inbox widget, unread badge, push-device registration |
| **Tenant admin (via web-shell)** | Integration management (T-3..T-12), settings (T-1, T-2) | Via API Gateway | `RequireTenantAdmin()` gate | Slack/Teams install/uninstall, settings updates |
| **Operator console** | O-1, O-2, O-3 | Via API Gateway | `RequireOperatorRole()` gate | Notification preview, delivery resend, suppression management |

### Services notification-api calls (outbound dependencies)

| Dependency | Purpose | Failure mode |
|---|---|---|
| **notification-common** | Domain types, event envelope structs (`notifevents`), catalog schema, `notifmetrics`, `schema.Check()` version gate, `ncstore.CancelPendingForIntegration` | Compile-time library — no network call |
| **Postgres** | Primary store for all 7 tables — `notification_api` NOBYPASSRLS role; GUC-injected `app.tenant_id` enforces tenant isolation (RLS-1) | Hard failure — requests return `503 db_unavailable` if pool is exhausted or Postgres is down |
| **Valkey / Redis** | Unread-count cache (`notif:unread:{tenantID}:{userID}`); `Increment` / `Decrement` / `Get` | Soft failure — Valkey errors are logged and silently ignored; next `GET unread-count` falls back to `InboxRepository.CountUnread` (Postgres) |
| **OpenBao** | Slack bot-token KV storage at `secret/data/notifications/slack/{tenant_id}` | Fail-closed on Slack install (T-5) and callback; best-effort on revoke (T-7, CB-1) |
| **Slack API** | `oauth.v2.access` token exchange at install (T-5); `auth.revoke` at uninstall (T-7) | Fail-closed on install (no token → no integration row written); fail-open on revoke (integration marked revoked regardless) |
| **Microsoft Entra / Teams** | Admin consent OAuth exchange at Teams install callback (T-9) | Fail-closed on install |
| **IAM Audit Log** | Best-effort AL-5 audit writes for integration install/uninstall events (T-5, T-7, T-9, T-11) via `auditlog.Client` | Fail-open — an Audit Log outage never fails a request; writes are fire-and-forget |
| **IAM User Profile** | `GET /users/:id/profile` to look up email for suppression checks (U-9 channels list) via `userprofile.Client` | Fail-open — suppression check is advisory; channel listed even if profile lookup fails |

### Services that consume notification-api's events

| Consumer | Event | Transport | Notes |
|---|---|---|---|
| **notification-router** | `NotificationCreated` | outbox → notification-jobs → SNS `notification.events` → SQS | Routes new notifications to delivery channels (email via SES, push via FCM/APNs, Slack DM, Teams DM) |
| **Workflow Stream Gateway** | `NotificationRead` | outbox → notification-jobs → SNS `notification.events` → SQS | Sends real-time unread-badge WebSocket push to web-shell |

---

## Events produced

| Event type | Trigger | Key payload fields |
|---|---|---|
| `NotificationCreated` | `InboxRepository.InsertIfNew` returns `true` (new row written) | `notification_id`, `tenant_id`, `user_id`, `type_code`, `urgency`, `title` |
| `NotificationRead` | `InboxRepository.MarkRead` succeeds | `notification_id`, `tenant_id`, `user_id`, `read_at` |

Events are written to `outbox_events` within the same transaction as the business row (EVT-10, CONS-1). `notification-jobs` polls and publishes to SNS `notification.events`. See `api/asyncapi.yaml` for full payload schemas.

**Idempotency:** `outbox_events.id` is a UUID v7. Consumers should record it before committing any side effect — delivery is at-least-once. **Ordering:** events are stored in insertion order per tenant; SNS/SQS delivery is not ordered end-to-end, so consumers must maintain their own recency guard.

---

## Architecture

Clean Architecture — dependencies point inward; outer layers never import inner. Full layer diagrams, request-flow sequence diagrams, write-flow outbox diagram, data model, and security model are in [**ARCHITECTURE.md**](ARCHITECTURE.md).

```
notification-api/
├── cmd/server/                    # Composition root: pool+GUC, schema gate, Valkey, adapters, services, handlers, routes
├── internal/
│   ├── core/domain/               # Entities, value objects, DomainError catalogue — no external deps
│   ├── core/port/                 # Port interfaces — InboxService/SlackService/TeamsService/SystemSendService + all repository + cache + OpenBao interfaces
│   ├── core/service/              # InboxService · SlackService · TeamsService · SystemSendService
│   └── adapter/
│       ├── inbound/
│       │   ├── http/
│       │   │   ├── router/routes.go   # Single source of truth for all 32 routes + middleware chains
│       │   │   ├── handler/           # 13 Gin handlers + DTOs + errors.go + helpers.go
│       │   │   └── middleware/        # GUCBridgeMiddleware · RequireTenantAdmin · RequireOperatorRole
│       │   └── botframework/          # Slack HMAC validator · Teams JWT validator · activity dispatcher
│       └── outbound/
│           ├── postgres/ (repo)       # 7 repository impls + TxRunner (migrations owned by notification-common)
│           ├── valkey/                # UnreadStore (go-redis/v9) — advisory-only
│           ├── openbao/               # Slack bot-token KV (OpenBao)
│           ├── auditlog/              # Best-effort AL-5 audit client
│           ├── userprofile/           # User email lookup (suppression checks)
│           ├── ses/                   # Email adapter (notification-common)
│           ├── metrics/               # Prometheus registration (three-tier standard)
│           └── logger/                # Zap logger adapter
├── api/asyncapi.yaml              # AsyncAPI 3.0 event contract (NotificationCreated, NotificationRead)
├── docs/swagger/                  # Generated REST contract (make swag) — not hand-authored
├── docs/lld/                      # LLD rev 0.4.0
├── docs/runbooks/                 # Per-alert operational runbooks
├── deploy/                        # Helm chart (23 templates) + monitoring alerts/SLO rules/dashboards
├── scripts/                       # init-db.sql, merge_coverage.py, test_runner.py, patch-swagger-extensions.py
└── test/                          # test/unit (black-box fakes), test/postgres (testcontainers-go)
```

### Dependency rules (enforced structurally — `cmd/server/wiring.go` is the only injection site)

| Component | May depend on |
|---|---|
| `domain` | Nothing internal |
| `port` | `domain` only |
| `service` | `domain`, `port`, `metrics` |
| `adapters_inbound` (http/handler, botframework) | `service`, `port`, `domain`, `metrics`, `auditlog` |
| `adapters_outbound` (postgres, valkey, openbao, auditlog, userprofile, ses, metrics, logger) | `port`, `domain` |
| `cmd/server` | Everything above |

---

## Integrating with other services

### 1. Prerequisites

Every caller on `/api/v1/*` must forward gateway-validated `x-user-id` / `x-tenant-id` / `x-tenant-roles` headers. The service trusts these headers and never issues JWTs. For `/internal/v1/*`, the caller must run on the mesh as the `notification-jobs` ServiceAccount — the Istio AuthorizationPolicy blocks all other principals at the network layer.

For `/hooks/*` callback routes: Slack callers must set `X-Slack-Signature` (HMAC-SHA256) and `X-Slack-Request-Timestamp`; Teams callers must set `Authorization: Bearer <Bot Framework JWT>`. Both are validated before any handler logic runs.

### 2. notification-jobs — system-send and outbox

| Direction | Call | Notes |
|---|---|---|
| notification-jobs → this | `POST /internal/v1/notifications/system` (I-1) | Background system-send; Istio SA gate; `type_code` must be in `systemSendTypes` allowlist |
| notification-jobs → Postgres | Polls `outbox_events` and publishes to SNS | Outbox runner lives entirely in notification-jobs — not in this binary |

### 3. Slack — bidirectional

| Direction | Call | Notes |
|---|---|---|
| Tenant admin → this | `POST /api/v1/tenant/integrations/slack/install` (T-4) | Generates OAuth URL with signed state token |
| Slack → this | `GET /integrations/slack/callback` (T-5) | OAuth code exchange; writes token to OpenBao |
| this → Slack API | `oauth.v2.access` token exchange; `auth.revoke` on uninstall | Fail-closed on install; fail-open on revoke |
| Slack Events API → this | `POST /hooks/slack/events` (CB-1) | `app_uninstalled` / `tokens_revoked` lifecycle events |

### 4. Microsoft Teams — bidirectional

| Direction | Call | Notes |
|---|---|---|
| Tenant admin → this | `POST /api/v1/tenant/integrations/teams/install` (T-8) | Generates admin-consent URL |
| Teams → this | `GET /integrations/teams/callback` (T-9) | OAuth code exchange |
| Teams Bot Framework → this | `POST /hooks/teams/messages` (CB-2) | `conversationUpdate` for user link registration; `message` for routing |

### 5. notification-router — event consumer

`notification-router` subscribes to SNS `notification.events` and routes `NotificationCreated` events to delivery channels. It never calls notification-api synchronously — it only consumes events. `notification-router` calls IAM org-membership (I-21 member list, I-17 plan context, I-8 memberships) but not this service.

### 6. Workflow Stream Gateway — real-time badge

Subscribes to `NotificationRead` events on SNS and pushes a WebSocket message to the web-shell to update the unread badge in real time. No synchronous call to notification-api.

### 7. Subscribing to SNS events

This service publishes to SNS `notification.events` via a transactional outbox polled by `notification-jobs`. Both event types use plain JSON payload (no Glue codec):

```json
// NotificationCreated
{
  "id": "01926e4c-...",
  "type": "NotificationCreated",
  "source": "notification-api",
  "tenant_id": "uuid",
  "notification_id": "uuid",
  "user_id": "uuid",
  "type_code": "tenant.integration_broken",
  "urgency": "normal",
  "title": "Integration disconnected",
  "created_at": "2026-12-14T10:00:00Z"
}

// NotificationRead
{
  "id": "01926e4d-...",
  "type": "NotificationRead",
  "source": "notification-api",
  "tenant_id": "uuid",
  "notification_id": "uuid",
  "user_id": "uuid",
  "read_at": "2026-12-14T10:01:00Z"
}
```

**Idempotency:** record the envelope `id` (UUID v7) against your consumer name before committing any side effect.

### 8. Handling errors

Every non-2xx response is RFC 9457 `application/problem+json`:

```json
{
  "type":      "https://errors.bcbpsolutions.com/notifications/conflict",
  "title":     "Conflict",
  "status":    409,
  "code":      "already_installed",
  "detail":    "A Slack integration is already active for this tenant.",
  "traceId":   "4bf92f3577b34da6a3ce929d0e0e4736",
  "timestamp": "2026-12-14T10:00:00Z"
}
```

See `docs/errors.md` for the complete error code catalog.

### 9. Rate limits

No generic per-caller rate limiter exists in this service — inbound throttling is the API Gateway's responsibility. The only per-request throttling is the standard 30 s request timeout applied by `gincommon.ObservabilityMiddlewares`.

---

## Local development

### Prerequisites

- Go 1.27.5+
- Docker (Postgres + Valkey — `make docker-up`)
- `GOPRIVATE=github.com/BCBP-SOLUTIONS-FZC-LLC/*` (`GONOSUMDB` too) and an SSH key registered with the BCBP org
- OpenBao running locally (or set `OPENBAO_ADDR`/`OPENBAO_TOKEN` to a dev instance)

### Setup

```bash
git clone https://github.com/BCBP-SOLUTIONS-FZC-LLC/notification-api
cd notification-api
make setup          # copy .env-example → .env; install .githooks/pre-commit + pre-push (run once)
make tidy           # go mod tidy
make docker-up      # start Postgres 19-alpine + Valkey 9.2.1-alpine
make run            # start the server on :8080 (auto-migrates via RUN_MIGRATIONS or schema.Check)
```

### Common commands

| Command | Description |
|---|---|
| `make setup` | Copy `.env-example` → `.env` (if absent) and install `.githooks/pre-commit` + `pre-push` |
| `make install-hooks` | (Re)install git hooks after a `.githooks/` change |
| `make tidy` / `make fmt` / `make fmt-check` / `make vet` | Go basics; `fmt-check` mirrors CI, never modifies files |
| `make lint` | `golangci-lint` via `go tool` — default + postgres build tag |
| `make guards` | NOT-OPS-1 (pgcommon invariant) + NOT-OPS-2 (repo table access) |
| `make metrics-lint` | Platform Observability Standard: `.metricslint.yaml` naming/label check |
| `make swag` | Regenerate `docs/swagger/{docs.go,swagger.json,swagger.yaml}` from handler annotations |
| `make swag-check` | Fail if Swagger files are stale (mirrors CI) |
| `make test-unit` | Unit tests only — no Docker required (< 30 s) |
| `make test-postgres` | Postgres integration tests via testcontainers-go (requires Docker, 1–3 min) |
| `make test-ci` | Both suites in parallel (`-race`), then merge coverage |
| `make cover` / `make cover-func` | Coverage HTML / per-function summary (runs `test-ci` first) |
| `make test-runner` | Run `scripts/test_runner.py` against the live service on `:8080` |
| `make build` | Compile server binary to `bin/notification-api` |
| `make run` | Build then start the server (sources `.env`, kills port first) |
| `make docker-build` | Build Docker image (requires `.go_private_token`) |
| `make docker-up` / `make docker-down` | Start/stop Postgres + Valkey |
| `make trivy` | Build image and Trivy-scan (CRITICAL/HIGH/UNKNOWN, fixed only); run by `pre-push` |
| `make ci` | Full local gate: `fmt-check + vet + lint + guards + test-ci + build` |
| `make mod-verify` | `go mod verify` |
| `make vuln-check` | `govulncheck -mode=binary` on the compiled binary (source mode incompatible with go1.27 toolchain download; binary mode is authoritative) |
| `make clean` | Remove `bin/`, `.coverage/`, coverage output files |

### Running a single test

```bash
# Unit test (no Docker)
go test ./test/unit/... -run TestSystemSend_Execute_ValidTypeCode_ReturnsAccepted -v

# Postgres integration test (requires Docker)
go test ./test/postgres/... -tags=postgres -run TestInboxRepo_InsertIfNew_HappyPath -v

# Handler test
go test ./internal/adapter/inbound/http/handler/... -run TestInboxHandler_MarkRead_NotFound -v
```

### Calling the API locally

```bash
# After make docker-up and make run:
TENANT_ID="00000000-0000-0000-0000-000000000001"
USER_ID="00000000-0000-0000-0000-000000000002"

# U-1: list inbox
curl -s http://localhost:8080/api/v1/notifications \
  -H "x-tenant-id: $TENANT_ID" -H "x-user-id: $USER_ID" -H "x-tenant-roles: member" | jq

# U-3: unread count
curl -s http://localhost:8080/api/v1/notifications/unread-count \
  -H "x-tenant-id: $TENANT_ID" -H "x-user-id: $USER_ID" -H "x-tenant-roles: member"

# I-1: system-send (notification-jobs route — no auth gate in dev, Istio gate in prod)
curl -s -X POST http://localhost:8080/internal/v1/notifications/system \
  -H "Content-Type: application/json" \
  -d "{\"type_code\":\"tenant.integration_broken\",\"tenant_id\":\"$TENANT_ID\",\
\"recipients\":[{\"user_id\":\"$USER_ID\"}],\"data\":{\"provider\":\"slack\"}}"

# T-1: get tenant notification settings
curl -s http://localhost:8080/api/v1/tenant/notification-settings \
  -H "x-tenant-id: $TENANT_ID" -H "x-user-id: $USER_ID" -H "x-tenant-roles: tenant_admin"

# T-4: start Slack install (returns OAuth redirect URL)
curl -s -X POST http://localhost:8080/api/v1/tenant/integrations/slack/install \
  -H "Content-Type: application/json" \
  -H "x-tenant-id: $TENANT_ID" -H "x-user-id: $USER_ID" -H "x-tenant-roles: tenant_admin"
```

### Swagger UI

Swagger UI is served at `/swagger/index.html` when `DOCS_ENABLED=true` in `.env`:

```bash
open http://localhost:8080/swagger/index.html
```

### AsyncAPI contract

The embedded AsyncAPI event contract is served unauthenticated at:

```bash
curl http://localhost:8080/asyncapi.yaml
```

---

## Testing

### Canonical tests (do not break)

- **`test/unit/inbox_service_test.go`** — 35 catch-based event tests covering all `InboxService` branches (MarkRead, MarkAllRead, Archive, UnreadCount cache hit/miss). Uses fake port implementations — no Docker.
- **`test/unit/systemsend_service_unit_test.go`** — NT-1 deterministic UUID test: same `(type_code, tenant_id, user_id)` input produces the same `notification_id` on two independent calls. Proves idempotency without a database.
- **`test/postgres/adapter_coverage_test.go`** — permission-revocation tests: `REVOKE TABLE notification_api FROM ...` then `GRANT` — covers error branches inside repository methods that can only be triggered by a real database refusing the query.
- **`test/postgres/slack_service_test.go`** — full Slack OAuth round-trip against real Postgres: install → token stored in fake OpenBao → revoke → integration marked revoked. Exercises the outbox write atomicity.
- **`internal/adapter/inbound/http/handler/handler_gaps_test.go`** — 198 handler tests with stub service implementations. Every HTTP status code path (400, 401, 403, 404, 409, 415, 422, 500) has at least one test.

### Coverage

`.github/scripts/coverage-gate.sh` reads `go tool cover -func=coverage.out`'s total and fails below `COVERAGE_THRESHOLD` (**87%**, set in `validate-test.yml`). Coverage is measured over `./internal/...` (`COVER_PKG_LIST` in the Makefile), merged across the unit and postgres suites via `scripts/merge_coverage.py` (max-count strategy). The last `make test-ci` run reported a merged total of **92.9%** (2026-12-14), above the enforced floor. Residual uncovered statements are `for rows.Next()` scan-error branches (require pgmock to trigger) and pool-dependent handler error paths — both documented in `docs/invariants-coverage.md`.

**Testing patterns:**

| Pattern | Location | When to use |
|---|---|---|
| Fake port implementations (IAM pattern) | `test/unit/fakes_test.go` | Service layer — covers all branches with no I/O |
| Catch-based event testing (`captureOutbox`) | `test/unit/` | Verify outbox events are enqueued with correct type/payload |
| Permission revocation (`REVOKE ... FROM notification_api`) | `test/postgres/adapter_coverage_test.go` | Cover repository error branches unreachable otherwise |
| Stub services (`stubInboxSvc`, `stubSlackSvc`, ...) | `handler_gaps_test.go` | HTTP handler error paths — no DB, no service state |
| `wait.ForListeningPort("5432/tcp")` + `wait.ForLog()` | `test/postgres/harness_test.go` | Flaky-test guard — prevents "connection refused" on first container start |

---

## Environment variables

| Variable | Required | Default | Purpose |
|---|---|---|---|
| `DB_URL` | Yes | — | Postgres DSN (`notification_api` NOBYPASSRLS role) |
| `VALKEY_ADDR` | Yes | — | Valkey/Redis address (`rediss://` required outside dev) |
| `VALKEY_PASSWORD` | No | — | Valkey auth password |
| `SLACK_CLIENT_ID` | Yes | — | Slack OAuth app client ID |
| `SLACK_CLIENT_SECRET` | Yes | — | Slack OAuth app client secret |
| `SLACK_SIGNING_SECRET` | Yes | — | Slack Events API HMAC signing secret (CB-1 verification) |
| `SLACK_STATE_SECRET` | Yes | — | HMAC key for Slack/Teams OAuth state JWT (must be ≥ 32 bytes) |
| `TEAMS_BOT_APP_ID` | Yes | — | Microsoft Teams bot application ID (CB-2 JWT audience) |
| `OPENBAO_ADDR` | Yes | — | OpenBao server address (e.g. `http://openbao:8200`) |
| `OPENBAO_TOKEN` | Yes | — | OpenBao root or approle token for KV access |
| `ADDR_HMAC_KEY` | Yes | — | HMAC key for email-address hashing in notification-common |
| `NOTIFICATION_SCHEMA_MIN_VERSION` | Yes | — | Schema version gate compiled into binary (ldflags); startup aborts if Postgres schema is older |
| `ENVIRONMENT` | Yes | — | `development \| staging \| production` — const label on all Tier 1/3 metrics |
| `AUDIT_LOG_BASE_URL` | Yes | — | IAM Audit Log base URL for best-effort AL-5 writes |
| `USER_PROFILE_BASE_URL` | Yes | — | IAM User Profile base URL for suppression email lookup |
| `APP_BASE_URL` | No | `https://app.bcbpsolutions.com` | Deep-link base URL for `buildSystemView` in system-send |
| `PORT` | No | `8080` | HTTP API listen port |
| `METRICS_PORT` | No | `9090` | Prometheus `/metrics` listen port (separate from API port) |
| `OTEL_EXPORTER_OTLP_ENDPOINT` | No | `localhost:4317` | OTLP/gRPC trace export; empty = localhost fallback, not disabled |
| `OTEL_TRACES_SAMPLER_RATIO` | No | `1.0` (dev) / `0.1` (Helm) | Head sampling ratio in [0,1] |
| `LOG_LEVEL` | No | `debug` (dev) / `info` (Helm) | Zap log level |

---

## Security

| Topic | Guidance |
|---|---|
| **Tenant isolation** | All queries include `WHERE tenant_id = $1`; `notification_api` Postgres role has no BYPASSRLS; `app.tenant_id` GUC always set with `SET LOCAL` (transaction-scoped, never session-scoped) |
| **User isolation** | Inbox queries also include `AND user_id = $2`; a user can never read another user's notifications even within the same tenant |
| **Callback authentication** | Slack: HMAC-SHA256 (`X-Slack-Signature` + `X-Slack-Request-Timestamp`). Teams: Bot Framework JWT (`Authorization: Bearer`) validated against `TEAMS_BOT_APP_ID`. Both verified before any handler logic |
| **OAuth CSRF protection** | Slack/Teams state is a 10-minute HMAC-signed JWT stored in Valkey; verified before any token exchange |
| **Internal route gate** | `/internal/v1/system-send` restricted by Istio AuthorizationPolicy to `notification-jobs` ServiceAccount only |
| **Slack bot token storage** | Stored in OpenBao KV (`secret/data/notifications/slack/{tenant_id}`) — never in Postgres, never in logs |
| **No credential logging** | Zap structured logs carry only identifiers (`tenant_id`, `notification_id`, `user_id`) — never tokens, signing secrets, or HMAC keys |
| **in_app channel invariant** | The `in_app` channel cannot be removed from `AllowedChannels` — enforced by both a service-layer guard and a `chk_in_app_required` database CHECK constraint |
| **GUC discipline** | `app.tenant_id` is set with `SET LOCAL`, never `SET` — a PgBouncer connection can never carry a previous tenant's GUC value across to the next caller |

---

## Observability

**SLOs.**

| Flow | Metric | Target |
|---|---|---|
| Inbox list (U-1), Valkey cache hit | `notification_api_unread_cache_hits_total` / latency | p99 ≤ 15 ms |
| Inbox list (U-1), Postgres fallback | `platform_http_request_duration_seconds{path=/api/v1/notifications}` | p99 ≤ 150 ms |
| Mark read (U-4) | `notification_api_notifications_read_total` / latency | p99 ≤ 100 ms |
| System-send (I-1), 1 recipient | `notification_api_system_send_accepted_total` / latency | p99 ≤ 200 ms |

Metrics served on `METRICS_PORT` (9090). Alert rules: `deploy/monitoring/app-alerts.yml`. SLO rules: `deploy/monitoring/slo-rules.yml`. Runbooks: `docs/runbooks/`. Grafana dashboards: `deploy/monitoring/dashboards/` (business health, latency, integrations).

Structured Zap logs (never carry a credential, password, token, or signing secret). OTel traces exported to `OTEL_EXPORTER_OTLP_ENDPOINT` with `service="notification-api"`, `domain="notifications"`, `environment=ENVIRONMENT`.

---

## Contributing

See [CONTRIBUTING.md](CONTRIBUTING.md) for the development workflow, extension guide, guard scripts, and PR requirements.

## Architecture

See [ARCHITECTURE.md](ARCHITECTURE.md) for the full layer model, all request-flow sequence diagrams, write-flow outbox diagram, data model, security model, and storage/messaging details.

## Changelog

See [CHANGELOG.md](CHANGELOG.md) for the complete build history with LLD revision cross-references.
