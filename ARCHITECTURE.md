# Architecture

This document describes the internal structure, dependency rules, and runtime data flows of `notification-api`.

`notification-api` is a **private Go service** (`github.com/BCBP-SOLUTIONS-FZC-LLC/notification-api`, Go 1.27.5) deployed as a containerised microservice, refining **XpertPMS Notification HLD §4** (LLD rev 0.6.0, `docs/lld/lld-notification-api.md`; where LLD and HLD disagree, HLD is authoritative). It owns the **notification inbox layer** of the Tender platform — persistent in-app notifications, unread counts, read state, push-device registration, Slack and Microsoft Teams integrations, tenant notification settings, the system-send entrypoint, and the notification-type catalog. It ships as a **single binary** from `cmd/server` (all 32 HTTP routes, graceful shutdown, /healthz + /readyz).

**Does not own:** notification routing decisions (notification-router), outbox polling (notification-jobs), real-time badge delivery (Workflow Stream Gateway), Keycloak credentials or JWT issuance (Keycloak), display identity (IAM User Profile), audit records (IAM Audit Log), Slack/Teams bot-token storage on disk (OpenBao).

**notification-api has no in-pod background workers.** The outbox relay, inbox routing, and CronJobs all live in `notification-router` and `notification-jobs`.

---

## Layer model

The service is organised in concentric Clean Architecture layers. Inner layers have **zero knowledge** of outer layers; dependencies always point inward.

> Source: `docs/architecture/mermaid/layer-model.mmd`

```mermaid
graph TD
    subgraph cmd["Composition Root  —  cmd/server/ (one binary)"]
        main["server/main.go\nos.Exit(run()) shell only\nbuilds pool (notification_api role, GUCSetFromContext)\nschema version gate (notification-common/pkg/schema)\nbuilds Valkey client, OpenBao, external adapters\ncalls buildAdapters() / buildServices() / buildHandlers() (wiring.go)\nregisters routes via routes.Register (router/routes.go)\n/healthz = liveness · /readyz = DB pool health\nSIGTERM → gracefulStop (43 s budget, lifecycle.go)"]
        wiring["server/wiring.go\nbuildAdapters() — OpenBao, AuditLog, UserProfile, addr hasher, SES\nbuildServices() — InboxService, SlackService, TeamsService, SystemSendService\nbuildHandlers() — all 13 handler instances"]
        lifecycle["server/lifecycle.go\nshutdown budget 43 s · gracefulStop\npoolCloser — drains app pool\nreadiness() / liveness() ping helpers"]
        config["server/config.go\nConfig struct · loadConfig() reads all env vars\n20 required + 2 optional env vars validated at startup"]
        swagger_info["server/swagger_info.go\nSwaggo global API metadata annotations"]
    end

    subgraph adapters_in["Inbound Adapters  —  internal/adapter/inbound/"]
        http_h["http/handler/\nInboxHandler (U-1,3-6) · PushDeviceHandler (U-7,8)\nChannelsHandler (U-9) · ChatLinksHandler (U-10,11,12)\nCatalogHandler (A-1) · SettingsHandler (T-1,2)\nSlackHandler (T-3,4,6,7) · TeamsHandler (T-8,10,11)\nDeliveryStatusHandler (T-12) · SlackCallbackHandler (CB-1)\nTeamsCallbackHandler (CB-2) · OperatorHandler (O-1,2,3)\nSystemSendHandler (I-1)\nerrors.go · helpers.go (runInTxTenantOnly)"]
        router["http/router/routes.go\nSingle source of truth for all routes + middleware chains\n/api/v1 — ObsMW + ProtectedMW + GUCBridge + requireJSON\n/integrations — ObsMW only (OAuth callbacks, state-HMAC auth)\n/hooks — ObsMW only (Slack HMAC / Teams Bot Framework JWT)\n/internal/v1 — ObsMW only (Istio AuthorizationPolicy gate)\n/asyncapi.yaml — served unauthenticated"]
        middleware["http/middleware/\nGUCBridgeMiddleware — pgcommon.GUCSetFromContext binding\nRequireTenantAdmin() · RequireOperatorRole()\nTenantID(c) · UserID(c) context extractors"]
        botframework["botframework/\nHMAC-SHA256 request validator (Slack signing secret)\nJWT validator (Teams Bot Framework)\nactivity dispatcher (conversationUpdate, message)\nvalidator_testhelper.go — shared test helper"]
    end

    subgraph adapters_out["Outbound Adapters  —  internal/adapter/outbound/"]
        postgres["postgres/ (package repo)\nInboxRepo — List, UnreadCount, MarkRead, MarkAllRead, Archive, InsertIfNew\nChatRepo — GetActiveIntegration, UpsertIntegration, GetIntegrationByExternalID,\n             ListIntegrations, SetDefaultChannel, GetUserLink, UpsertUserLink,\n             DeleteUserLink, CancelPendingForIntegration, GetUserLinksByProvider,\n             DeleteIntegration, GetUserLinkByConvRef, GetUserLinkByExternalUser\nPushDeviceRepo — Register, Remove\nDeliveryRepo — Get, Upsert, BulkGet\nSettingsRepo — Get, Upsert (optimistic concurrency: record_version)\nSuppressionRepo — Get, Delete\nOutboxRepo — Enqueue (outbox_events, same tx as business write)\nTxRunner — RunInTx wrapping pgcommon.RunInTx"]
        valkey["valkey/\nUnreadStore (go-redis/v9) implementing port.UnreadCache\nGet / Increment / Decrement\nKey: notif:unread:{tenantID}:{userID}\n50 ms timeout · best-effort (error logged, not propagated)"]
        openbao["openbao/\nOpenBaoClient implementing port.OpenBaoClient\nWriteToken(ctx, tenantID, token)\nReadToken(ctx, tenantID) → string\nDeleteToken(ctx, tenantID)\nPath: secret/data/notifications/slack/{tenant_id}"]
        auditlog["auditlog/\nClient — best-effort AL-5 writes for integration events (T-4,T-7,T-8,T-11)\nAn Audit Log outage never fails a request (fail-open)"]
        userprofile["userprofile/\nClient — GET /users/:id/profile to look up email for suppression checks (U-9)\nFail-open: suppression check is advisory"]
        ses["ses/ (via notification-common)\nEmail adapter for direct email sending (SES)"]
        metrics["metrics/metrics.go\nPrometheus metrics — three-tier Platform Observability Standard\nTier 1 (platform_*): request duration, error totals — platform-gincommon middleware\nTier 3 (notification_api_*): business outcomes (notifications_created_total,\n  notifications_read_total, slack_installs_total, teams_installs_total,\n  system_send_accepted_total, suppressed_total, unread_cache_hits_total,\n  unread_cache_lookups_total)\nLabeledRegisterer(gincommon.MetricsRegisterer(), environment)"]
        logger_out["logger/\nZap structured logger via platform-gincommon\nCarries tenant_id, user_id, notification_id — never tokens or secrets\npg_bridge.go — PGLogger adapter: maps gincommon.Logger (map fields) to pgcommon.domain.Logger (variadic Field)"]
    end

    subgraph core["Core  —  internal/core/"]
        service_layer["service/\nInboxService (inbox.go) — List, UnreadCount, MarkRead, MarkAllRead, Archive\n  Uses: TxRunner, InboxRepository, OutboxRepository, UnreadCache\nSlackService (slack.go) — Install, Callback, Revoke, RevokeByExternalID, mintStateToken\n  Uses: TxRunner, ChatRepository, redis.Client (state JWT), SlackConfig, OpenBaoClient, SystemSendService\nTeamsService (teams.go) — InstallURL, HandleCallback, Uninstall\n  Uses: TxRunner, ChatRepository, OutboxRepository, TeamsConfig, SystemSendService\nSystemSendService (systemsend.go) — Execute (per recipient: InsertIfNew + Enqueue + Increment)\n  UUID v5 deterministic notification IDs (NT-1 idempotency namespace)\n  systemSendTypes allowlist: 'tenant.integration_broken'\n  Uses: TxRunner, InboxRepository, OutboxRepository, UnreadCache"]
        port["port/\nInboxRepository · ChatRepository (13 methods) · PushRepository\nSettingsRepository · SuppressionRepository · DeliveryRepository\nOutboxRepository · UnreadCache · TxRunner · OpenBaoClient · Logger\ninbound.go — InboxService · SlackService · TeamsService · SystemSendService interfaces\noutbound.go — OpenBaoClient interface"]
        domain["domain/\nNotification (API-layer projection of notifications table)\nInboxCursor (base64url-encoded keyset: {CreatedAt, ID})\nEncodeCursor / DecodeCursor helpers\nListInboxParams · InsertParams\nChatIntegration · ChatUserLink\nPushDevice · Delivery\nTenantNotificationSettings · DefaultAllowedChannels\nSuppressionResult · SystemSendRequest\nDomainError catalogue (sentinel errors, RFC 9457 codes)"]
    end

    subgraph tests["Tests  —  test/ + internal/adapter/**/*_test.go"]
        unit_t["test/unit/\nBlack-box tests with fake port implementations (IAM pattern)\nfakes_test.go — passthroughTxRunner · errTxRunner · captureOutbox\n               fakeInboxRepo · fakeUnreadCache · fakeChatRepo\n               fakeOpenBao · fakeSystemSendSvc\ninbox_service_test.go — 35 catch-based event tests\nsystemsend_service_unit_test.go — 15 tests (Execute, buildSystemView all branches)\nservice_coverage_test.go — 27 tests (tokenURL, revokeURL, valkey errors)\ncoverage_gaps_test.go — gap closers for all service branches\nadapter_outbound_coverage_test.go — 14 outbound adapter tests\nadapter_ses_test.go · adapter_userprofile_test.go · logger_test.go\nmetrics_test.go · middleware_*.go tests"]
        postgres_t["test/postgres/\ntestcontainers-go — one Postgres per test, build tag: postgres\nharness_test.go — setupTestDB with wait.ForListeningPort + wait.ForLog (flaky guard)\nchat_repo_test.go · inbox_repo_test.go · pushdevice_repo_test.go\ndelivery_repo_test.go · settings_repo_test.go · suppression_repo_test.go\nchatlinks_pushdevice_test.go · openbao_adapter_test.go\nslack_service_test.go · teams_service_test.go · systemsend_service_test.go\ninbox_service_test.go · handler_integration_test.go\nteamscallback_integration_test.go\nadapter_coverage_test.go — REVOKE/GRANT permission revocation (error branch coverage)"]
        handler_t["internal/adapter/inbound/http/handler/\nhandler_gaps_test.go — 198 handler tests with stub services\n  (stubInboxSvc, stubSlackSvc, stubTeamsSvc, stubSysSendSvc)\nbotframework/validator_coverage_test.go — 11 botframework tests"]
    end

    main        --> wiring
    main        --> lifecycle
    main        --> config
    wiring      --> http_h
    wiring      --> postgres
    wiring      --> valkey
    wiring      --> openbao
    wiring      --> auditlog
    wiring      --> userprofile
    wiring      --> metrics
    wiring      --> logger_out
    wiring      --> service_layer
    router      --> http_h
    router      --> middleware
    http_h      --> service_layer
    http_h      --> port
    http_h      --> domain
    botframework --> http_h
    service_layer --> port
    service_layer --> domain
    service_layer --> metrics
    postgres    --> port
    postgres    --> domain
    valkey      --> port
    openbao     --> port
    auditlog    --> port
    userprofile --> port
    metrics     --> port
    port        --> domain
    unit_t      -.->|imports| service_layer
    unit_t      -.->|imports| domain
    postgres_t  -.->|imports| postgres
    handler_t   -.->|imports| http_h
```

**Rule:** `domain` ← `port` ← `service` ← `adapter` ← `cmd`. Nothing in `core/` may import `adapter/`. Enforced structurally — `cmd/server/wiring.go` is the only place concrete adapters are injected into services. No arch-lint violation has been found since the Clean Architecture restructure.

---

## Package dependency graph

```mermaid
graph LR
    cmd(["cmd/server"])
    router_pkg(["adapter/inbound/http/router"])
    http_pkg(["adapter/inbound/http/handler"])
    mw_pkg(["adapter/inbound/http/middleware"])
    bf_pkg(["adapter/inbound/botframework"])
    repo_pkg(["adapter/outbound/postgres (repo)"])
    valkey_pkg(["adapter/outbound/valkey"])
    openbao_pkg(["adapter/outbound/openbao"])
    auditlog_pkg(["adapter/outbound/auditlog"])
    userprofile_pkg(["adapter/outbound/userprofile"])
    metrics_pkg(["adapter/outbound/metrics"])
    logger_pkg(["adapter/outbound/logger"])
    svc_pkg(["core/service"])
    port_pkg(["core/port"])
    domain_pkg(["core/domain"])
    api_pkg(["api (embedded asyncapi.yaml)"])

    cmd --> router_pkg
    cmd --> repo_pkg
    cmd --> valkey_pkg
    cmd --> openbao_pkg
    cmd --> metrics_pkg
    cmd --> logger_pkg
    cmd --> svc_pkg

    router_pkg --> http_pkg
    router_pkg --> mw_pkg
    router_pkg --> api_pkg

    http_pkg --> svc_pkg
    http_pkg --> port_pkg
    http_pkg --> domain_pkg
    http_pkg --> metrics_pkg
    http_pkg --> auditlog_pkg
    http_pkg --> repo_pkg

    bf_pkg --> port_pkg

    svc_pkg --> port_pkg
    svc_pkg --> domain_pkg
    svc_pkg --> metrics_pkg

    repo_pkg --> port_pkg
    repo_pkg --> domain_pkg
    valkey_pkg --> port_pkg
    openbao_pkg --> port_pkg
    auditlog_pkg --> port_pkg
    userprofile_pkg --> port_pkg
    metrics_pkg --> port_pkg
    port_pkg --> domain_pkg
```

`core/domain` is the dependency sink — no internal imports. `core/port` may depend on `domain` only. The `api/` package (embedding `api/asyncapi.yaml` via `api/embed.go`) is a standalone leaf. `test/`, `scripts/`, `deploy/` are excluded from the arch-lint scope entirely.

---

## Middleware execution model

The router (`internal/adapter/inbound/http/router/routes.go`, `Register`) is the single source of truth for every path, method and middleware — shared by `cmd/server/main.go` and `test/postgres/handler_integration_test.go`:

```
1 MB body cap (Gin default)
  gincommon.ObservabilityMiddlewares (PanicRecovery · RequestID · Tracing · CorrelationHeaders
                                      Metrics · Logging · Timeout(requestTimeout = 30s))
      [/api/v1 group]
        gincommon.ProtectedMiddlewares (RequireAuth · ContextMiddleware)
          GUCBridgeMiddleware          — pgcommon.WithGUCSet(ctx) + TenantID/UserID from RequestContext (RLS-1)
            requireJSONContentType     — 415 on a non-JSON POST/PUT/PATCH body

            [/tenant group]            middleware.RequireTenantAdmin()
            [/operator group]          middleware.RequireOperatorRole()
              Handler ← executes here

      [/integrations group]
        ObservabilityMiddlewares only  — OAuth callbacks; state-HMAC token proves identity, no RequireAuth
          Handler ← executes here

      [/hooks group]
        ObservabilityMiddlewares only  — Slack HMAC / Teams Bot Framework JWT verified inside handler
          Handler ← executes here

      [/internal/v1 group]
        ObservabilityMiddlewares only  — Istio AuthorizationPolicy blocks all callers except notification-jobs SA
          Handler ← executes here
```

`/healthz` and `/readyz` are registered directly on the engine before this chain — a load-balancer probe with no headers still gets `200`.

`/readyz`: checks app Postgres pool health. Returns `503` on pool failure.
`/healthz`: always up (notification-api has no background loops; those live in notification-router and notification-jobs).

---

## Request flows

### U-1: List inbox notifications

```
API Gateway → GET /api/v1/notifications?limit=20&cursor=...&category=work
  → ObsMW → ProtectedMW → GUCBridge → InboxHandler.List
    → uuid.Parse(x-tenant-id), uuid.Parse(x-user-id)   [400 on failure]
    → InboxService.List(ctx, tenantID, userID, ListInboxParams)
      → TxRunner.RunInTx (GUCSetFromContext injects app.tenant_id transaction-locally, RLS-1)
        → InboxRepository.List(ctx, tx, params)
          → SELECT from notifications WHERE tenant_id=$1 AND user_id=$2 keyset-paged by (created_at, id)
          → optional filter: type_code category mapping, is_read, is_archived
        ← []domain.Notification
      ← []domain.Notification, nil
    ← 200 {items:[{id,type_code,title,body,deep_link,is_read,created_at,...}], next_cursor?}
```

### U-3: Unread count

```
API Gateway → GET /api/v1/notifications/unread-count
  → InboxHandler.UnreadCount
    → InboxService.UnreadCount(ctx, tenantID, userID)
      → metrics.UnreadCacheLookups.Inc()
      → UnreadStore.Get(ctx, tenantID, userID)
        [cache hit]  → return count directly (SLO: p99 ≤ 15 ms)
        [cache miss] → InboxRepository.CountUnread(ctx, tx, tenantID, userID)
                       → SELECT COUNT(*) FROM notifications WHERE ... AND read_at IS NULL
      ← int64, bool(ok), error
    ← 200 {unread_count: N}
```

### U-4: Mark notification read

```
API Gateway → POST /api/v1/notifications/:id/read
  → InboxHandler.MarkRead
    → uuid.Parse(:id)   [400 invalid_uuid on failure]
    → InboxService.MarkRead(ctx, tenantID, userID, notifID)
      → TxRunner.RunInTx
        → InboxRepository.MarkRead(ctx, tx, tenantID, userID, notifID)
          → UPDATE notifications SET read_at=now() WHERE id=$1 AND tenant_id=$2 AND user_id=$3
            [no row affected] → domain.ErrNotFound → 404 not_found
        → OutboxRepository.Enqueue(ctx, tx, NotificationRead{notification_id, tenant_id, user_id, read_at})
          (atomic with MarkRead — EVT-10, CONS-1)
        → UnreadCache.Decrement(ctx, tenantID, userID)   [best-effort: Valkey failure logged, ignored]
      ← nil
    ← 204 No Content
```

### T-4 / T-5: Slack OAuth install flow

```
Tenant admin → POST /api/v1/tenant/integrations/slack/install
  → RequireTenantAdmin() [403 insufficient_role if not admin]
  → SlackHandler.Install
    → SlackService.Install(ctx, tenantID, userID)
      → TxRunner.RunInTx
        → ChatRepository.GetActiveIntegration(ctx, tx, tenantID, "slack")
          [exists and state=active] → 409 already_installed
        → SlackService.mintStateToken(tenantID, userID)
          → HMAC-SHA256 JWT containing {tenantID, userID, exp=10 min} signed with SlackConfig.StateSecret
          → stored in Valkey at slack:state:{token} with 10 min TTL
      ← redirectURL (Slack OAuth authorize URL + scope + state JWT)
    ← 200 {url: "https://slack.com/oauth/v2/authorize?..."}

Slack → GET /integrations/slack/callback?code=...&state=...
  → SlackHandler.Callback (no RequireAuth — state JWT proves identity)
    → SlackService.HandleCallback(ctx, code, state)
      → SlackService.verifyState(state) → tenantID, userID   [400 on invalid/expired]
      → http.POST(SlackConfig.TokenURL, {code, client_id, client_secret, redirect_uri})
        → {access_token, team_id, bot_user_id, ...}   [400/500 on Slack error]
      → TxRunner.RunInTx
        → ChatRepository.UpsertIntegration(ctx, tx, tenantID, "slack", teamID, botUserID, ...)
        → OpenBaoClient.WriteToken(ctx, tenantID, accessToken)   [fail-closed]
        → AuditLog.Write(ctx, "integration.installed", tenantID, ...)   [best-effort, fail-open]
      ← integrationID
    ← 302 → AppBaseURL/settings/integrations (or 200 JSON in API mode)
```

### CB-1: Slack Events API callback

```
Slack → POST /hooks/slack/events (application/json, X-Slack-Signature header)
  → SlackCallbackHandler.HandleEvent (no RequireAuth)
    → botframework.VerifySlackSignature(signingSecret, body, timestamp, signature)
      [invalid] → 401 invalid_signature
    → dispatch by event.type:
        "app_uninstalled" → SlackService.RevokeByExternalID(ctx, teamID)
          → ChatRepository.GetIntegrationByExternalID(ctx, tx, "slack", teamID)
            [nil] → no-op (idempotent)
          → TxRunner.RunInTx
            → ChatRepository.CancelPendingForIntegration(ctx, tx, integrationID)
            → OpenBaoClient.DeleteToken(ctx, tenantID)   [best-effort]
            → ChatRepository.DeleteIntegration(ctx, tx, integrationID)
            → OutboxRepository.Enqueue(ctx, tx, IntegrationRevoked{...})
        "tokens_revoked" → same path as app_uninstalled per revoked token
        "url_verification" → 200 {challenge: req.Challenge}
    ← 200 OK
```

### CB-2: Teams Bot Framework callback

```
Teams Bot Framework → POST /hooks/teams/messages (application/json)
  → TeamsCallbackHandler.HandleMessage (no RequireAuth)
    → botframework.VerifyTeamsJWT(teamsBotAppID, authHeader)
      [invalid] → 401 invalid_signature
    → dispatch by activity.type:
        "conversationUpdate" → ChatRepository.UpsertUserLink(ctx, tx, tenantID, userID, ...)
        "message" → OutboxRepository.Enqueue(ctx, tx, TeamsMessageReceived{...})
    ← 200 OK
```

### I-1: System-send (notification-jobs only)

```
notification-jobs → POST /internal/v1/notifications/system
  (Istio AuthorizationPolicy: only notification-jobs SA admitted)
  → SystemSendHandler.Send
    → validate type_code ∈ systemSendTypes {"tenant.integration_broken"}  [400 invalid_type_code]
    → uuid.Parse(tenant_id), uuid.Parse(recipients[].user_id)              [400 invalid_uuid]
    → SystemSendService.Execute(ctx, SystemSendRequest{TypeCode, TenantID, Recipients, Data})
      (per recipient):
        → notifID = uuid.NewV5(systemNamespace, typeCode+tenantID+userID)  (NT-1 deterministic)
        → TxRunner.RunInTx
          → InboxRepository.InsertIfNew(ctx, tx, InsertParams{...})
            → INSERT INTO notifications ... ON CONFLICT DO NOTHING
            [inserted=true]  → OutboxRepository.Enqueue(ctx, tx, NotificationCreated{...})
                              → UnreadCache.Increment(ctx, tenantID, userID)   [best-effort]
            [inserted=false] → no-op (idempotent replay)
        → accepted++
    ← 200 {accepted: N}
```

---

## Write flow and transactional outbox

Every mutating operation that emits an event commits its business-table row and its outbox event inside **one** `pgcommon.RunInTx` — no event without state, no committed state without an event (EVT-10, CONS-1).

```mermaid
sequenceDiagram
    participant H as Handler
    participant SVC as core/service
    participant TX as TxRunner.RunInTx (pgcommon)
    participant DB as PostgreSQL (notifications)
    participant OB as outbox_events
    participant Cache as Valkey (UnreadStore)
    participant Runner as notification-jobs (outbox runner)
    participant SNS as SNS (notification.events)

    Note over H,SVC: Example — POST /api/v1/notifications/:id/read (U-4 MarkRead)

    H ->>+ SVC: MarkRead(ctx, tenantID, userID, notifID)
    SVC ->>+ TX: RunInTx(ctx, func(txCtx))
    TX ->> DB: BEGIN + GUCSetFromContext injects app.tenant_id transaction-locally (RLS-1)

    TX ->>+ DB: UPDATE notifications SET read_at=now() WHERE id=$1 AND tenant_id=$2 AND user_id=$3
    alt no row matched (not_found or wrong tenant)
        DB -->> TX: 0 rows affected
        Note over SVC: return domain.ErrNotFound → handler returns 404
    else row marked read
        DB -->>- TX: 1 row affected

        TX ->>+ OB: INSERT INTO outbox_events (type=NotificationRead, payload={...}, tenant_id)
        Note over OB: Business row + outbox row commit atomically (EVT-10, CONS-1)
        OB -->>- TX: inserted
    end

    TX ->> DB: COMMIT
    TX -->>- SVC: nil

    SVC ->>+ Cache: Decrement(ctx, tenantID, userID)
    Note over Cache: Post-commit, best-effort — a Valkey error is logged and ignored (CACHE-9)
    Cache -->>- SVC: (ok or ignored error)

    SVC -->>- H: nil

    Note over Runner: notification-jobs outbox runner (separate pod), every OUTBOX_POLL_INTERVAL
    Runner ->>+ OB: SELECT ... FROM outbox_events WHERE published_at IS NULL FOR UPDATE SKIP LOCKED
    OB -->>- Runner: envelope batch

    Runner ->>+ SNS: Publish NotificationRead event
    SNS -->>- Runner: MessageID
    Runner ->> OB: UPDATE outbox_events SET published_at=now()
```

**No background goroutines in the HTTP server.** Unlike `iam-org-membership` which runs the outbox runner inline in `cmd/server`, `notification-api` deliberately has no ticker goroutines — `/healthz` is permanently `200` for this reason. The outbox runner is a separate pod (`notification-jobs`) that polls `outbox_events` and publishes to SNS.

---

## Data model

The service owns 7 Postgres tables in the `notifications` schema. The app role (`notification_api`) is `NOBYPASSRLS`; migrations use `notification_migrator` (`BYPASSRLS`).

| Table | Purpose | Key constraints |
|---|---|---|
| `notifications` | One row per delivered notification per user | `(id, tenant_id)` PK; `(tenant_id, type_code, user_id)` UNIQUE for ON CONFLICT idempotency (NT-1) |
| `outbox_events` | Transactional outbox; polled by notification-jobs | `published_at` NULL until published; `attempts` counted for dead-letter threshold |
| `tenant_notification_settings` | Per-tenant allowed channels + external content policy | `tenant_id` PK; `record_version` optimistic locking; `chk_in_app_required` CHECK |
| `chat_integrations` | Slack/Teams OAuth integration records per tenant | `(tenant_id, provider)` partial UNIQUE on active rows; `state` ∈ {active, revoked, error} |
| `chat_user_links` | Per-user Slack/Teams conversation references | `(tenant_id, user_id, integration_id)` UNIQUE |
| `push_devices` | Push-notification device tokens per user | `(tenant_id, user_id, platform, device_token)` UNIQUE |
| `delivery_records` | Delivery attempt outcomes per notification per channel | `(notification_id, tenant_id, channel)` PK |

All 7 tables have `tenant_id` columns. The app pool's `GUCProvider = pgcommon.GUCSetFromContext` injects `app.tenant_id` transaction-locally on every connection checkout (RLS-1) — a row can never be accessed without the GUC set, because the connection goes through `runInTxTenantOnly` or `TxRunner.RunInTx`, both of which call `pgcommon.WithGUCSet`.

**Optimistic locking:** `tenant_notification_settings.record_version` incremented by `Upsert`. A version mismatch returns `409 version_conflict` with the current version in the body.

---

## Input validation

Domain-rule failures are raised as errors wrapping sentinel values in `internal/adapter/inbound/http/handler/errors.go`; `problemJSON` maps each sentinel to an RFC 9457 `application/problem+json` response:

```json
{
  "type": "https://errors.bcbpsolutions.com/notifications/conflict",
  "title": "Conflict",
  "status": 409,
  "code":   "already_installed",
  "detail": "A Slack integration is already active for this tenant.",
  "traceId": "4bf92f3577b34da6a3ce929d0e0e4736"
}
```

A raw `pgx.PgError` escaping the repository layer is classified by platform-pgcommon's SQLSTATE helpers:
- `IsConnectionException` / `IsPoolClosed` → `503 db_unavailable`
- `IsQueryCanceled` / `IsLockNotAvailable` → `503 request_timeout`
- Other → `500 internal_error`

### Notable validation rules

| Rule | Enforcement |
|---|---|
| `tenant_id` from body is never trusted for authorisation | Identity from gateway-injected headers only; RLS returns zero rows on any mismatch |
| `in_app` channel can never be removed from AllowedChannels | `chk_in_app_required` database CHECK constraint + service-layer guard |
| Settings `record_version` must match | Postgres `WHERE record_version = $N` in Upsert — 0 rows returned → `409 version_conflict` |
| System-send TypeCode must be in allowlist | `systemSendTypes` map checked before any DB access |
| Slack state token must not be expired | HMAC-signed JWT with `exp=10 min`; verified before Slack token exchange |
| Slack/Teams callback signature must match | HMAC-SHA256 (Slack) or Bot Framework JWT (Teams) verified before any handler logic |
| Push device platform must be `android`, `ios`, or `web` | `validPlatforms` map; `400 invalid_platform` |

---

## Security model

| Concern | Implementation |
|---|---|
| **Tenant isolation** | All queries include `WHERE tenant_id = $1`; `notification_api` Postgres role has no BYPASSRLS; GUC set transaction-locally (never session-scoped, RLS-1) |
| **User isolation** | Inbox queries also include `AND user_id = $2`; a user can never read another user's notifications even within the same tenant |
| **Gateway-authenticated routes** | `/api/v1/*` trusts `x-tenant-id`, `x-user-id`, `x-tenant-roles` headers injected by API Gateway under mesh mTLS — no JWT parsing in this service |
| **OAuth callback authentication** | Slack: HMAC-SHA256 (`X-Slack-Signature` + `X-Slack-Request-Timestamp`). Teams: Bot Framework JWT (`Authorization: Bearer`) validated against `teamsBotAppID` |
| **Internal routes** | `/internal/v1/system-send` restricted by Istio AuthorizationPolicy to `notification-jobs` ServiceAccount; no application-layer token check |
| **Slack bot token storage** | Stored in OpenBao KV (`secret/data/notifications/slack/{tenant_id}`) — never in Postgres |
| **State token security** | Slack/Teams OAuth state is an HMAC-signed JWT with 10-minute expiry; verified before any token exchange — prevents CSRF on the OAuth callback |
| **No credential logging** | Zap structured logs carry only identifiers (`tenant_id`, `notification_id`) — never tokens or signing secrets |
| **GUC always transaction-local** | `app.tenant_id` is set with `SET LOCAL`, never `SET` — a Valkey/PgBouncer connection can never carry a previous tenant's GUC value to the next caller (RLS-1) |

---

## Event and outbox flow

The outbox pattern ensures at-least-once delivery of `NotificationCreated` and `NotificationRead` events. The table `outbox_events` is written in the same transaction as the business row:

```mermaid
sequenceDiagram
    participant SVC as core/service (InboxService / SystemSendService)
    participant TX as TxRunner.RunInTx
    participant OB as outbox_events (Postgres)
    participant Jobs as notification-jobs (outbox runner)
    participant SNS as SNS notification.events
    participant Router as notification-router (subscriber)
    participant WSG as Workflow Stream Gateway (subscriber)

    SVC ->>+ TX: RunInTx
    TX ->> OB: INSERT business row (notifications / mark read)
    TX ->> OB: INSERT outbox_events (NotificationCreated | NotificationRead)
    Note over OB: Atomic — 2xx response guarantees outbox row exists
    TX -->>- SVC: committed

    Note over Jobs: notification-jobs pod polls outbox_events every OUTBOX_POLL_INTERVAL
    Jobs ->>+ OB: SELECT ... FOR UPDATE SKIP LOCKED (batch)
    OB -->>- Jobs: envelopes

    Jobs ->>+ SNS: Publish (plain JSON payload)
    SNS -->>- Jobs: MessageID
    Jobs ->> OB: SET published_at=now()

    SNS -->> Router: NotificationCreated → route to delivery channels (email, push, Slack DM, Teams DM)
    SNS -->> WSG: NotificationRead → WebSocket push to web-shell (real-time unread badge)
```

**Idempotency:** `outbox_events.id` is a UUID v7 (time-ordered). Consumers should record it before committing any side effect — delivery is at-least-once.

**Dead-letter:** after `OUTBOX_MAX_ATTEMPTS` failures, the outbox runner moves the record to `outbox_dead_letters`; replay goes through `notification-jobs`' own operator tool, never hand-written SQL.

---

## Observability

### Metrics (three-tier Platform Observability Standard)

```
Tier 1 — platform_* (concept common across domains)
  platform_http_request_duration_seconds{method,status,path}
  platform_http_requests_total{method,status,path}
  — recorded by gincommon.ObservabilityMiddlewares

Tier 3 — notification_api_* (unique to this service)
  notification_api_notifications_created_total
  notification_api_notifications_read_total
  notification_api_slack_installs_total
  notification_api_teams_installs_total
  notification_api_system_send_accepted_total{type_code}
  notification_api_suppressed_total{channel}
  notification_api_unread_cache_lookups_total
  notification_api_unread_cache_hits_total
  — recorded by internal/adapter/outbound/metrics/metrics.go
```

Metrics served on `METRICS_PORT` (9090). Lint rules in `.metricslint.yaml`, checked by `make metrics-lint`. Naming and label rules enforced per the Platform Observability Standard.

### SLOs

| Flow | SLO |
|---|---|
| Inbox list (U-1), Valkey cache hit | p99 ≤ 15 ms |
| Inbox list (U-1), Postgres fallback | p99 ≤ 150 ms |
| Mark read (U-4) | p99 ≤ 100 ms |
| System-send (I-1), 1 recipient | p99 ≤ 200 ms |
| Slack install (T-4) | p99 ≤ 500 ms (Slack API call) |

### Tracing

`gincommon.InitTracingWithConfig` with `service="notification-api"`, `domain="notifications"`, `environment=cfg.Environment`, exporting to `OTEL_EXPORTER_OTLP_ENDPOINT`. A `db.query` span per query via `pgcommon.Config.Tracer`. Zap logs carry `tenant_id`, `user_id`, `notification_id`.

### Alerts and dashboards

Alert rules in `deploy/monitoring/app-alerts.yml`. SLO rules in `deploy/monitoring/slo-rules.yml`. Recording rules in `deploy/monitoring/recording-rules.yml`. Dashboards in `deploy/monitoring/dashboards/`. Per-alert runbooks in `docs/runbooks/`.

---

## Deployment

### Container image — single binary

| Binary | Path in image | Purpose |
|---|---|---|
| `notification-api` | `/notification-api` | HTTP server (`cmd/server`) — the image's `ENTRYPOINT`. Serves all 32 routes, /healthz, /readyz |

Three-stage Dockerfile: `golang:1.27.5-alpine` builder → `debian:bookworm-slim` CA-cert patcher → `gcr.io/distroless/static-debian12:nonroot` runtime. Base images SHA-pinned in `Dockerfile` and `.docker-digests`; `validate-quality.yml` verifies the two match on every PR.

Schema migration: Helm runs `notification-jobs`' migrate image as a pre-install/pre-upgrade Job. For local dev, `RUN_MIGRATIONS=true` causes the binary to apply migrations at startup via `notification-common/pkg/schema`.

### Ports

| Port | Purpose |
|---|---|
| `8080` (`PORT`) | HTTP API |
| `9090` (`METRICS_PORT`) | Prometheus `/metrics` — separate listener so a NetworkPolicy can admit the monitoring namespace without exposing the API |

### Key environment variables

| Variable | Required | Purpose |
|---|---|---|
| `DB_URL` | Yes | Postgres DSN (`notification_api` NOBYPASSRLS role) |
| `VALKEY_ADDR` | Yes | Valkey/Redis address (`rediss://host:port` in production) |
| `VALKEY_PASSWORD` | No | Valkey auth password |
| `SLACK_CLIENT_ID` / `SLACK_CLIENT_SECRET` | Yes | Slack OAuth app credentials |
| `SLACK_SIGNING_SECRET` | Yes | Slack Events API HMAC signing secret |
| `SLACK_STATE_SECRET` | Yes | HMAC key for Slack/Teams OAuth state JWT |
| `TEAMS_BOT_APP_ID` | Yes | Microsoft Teams bot application ID |
| `OPENBAO_ADDR` / `OPENBAO_TOKEN` | Yes | OpenBao server address and token |
| `ADDR_HMAC_KEY` | Yes | HMAC key for email-address hashing (notification-common) |
| `NOTIFICATION_SCHEMA_MIN_VERSION` | Yes | Schema version gate (ldflags at build time) |
| `ENVIRONMENT` | Yes | `development \| staging \| production` — const label on all metrics |
| `AUDIT_LOG_BASE_URL` | Yes | IAM Audit Log base URL for best-effort AL-5 writes |
| `USER_PROFILE_BASE_URL` | Yes | IAM User Profile base URL for suppression email lookup |
| `APP_BASE_URL` | No | Deep-link base URL for system-send notifications |
| `PORT` | No (default 8080) | HTTP listen port |
| `METRICS_PORT` | No (default 9090) | Prometheus metrics listen port |
| `OTEL_EXPORTER_OTLP_ENDPOINT` | No | OTLP/gRPC trace export endpoint |
| `OTEL_TRACES_SAMPLER_RATIO` | No | Head sampling ratio (1.0 dev, 0.1 Helm) |

---

## Module layout

```
cmd/server/
  main.go              ← thin os.Exit(run()) shell; pool, tracing, metrics init; routes.Register
  wiring.go            ← buildAdapters() · buildServices() · buildHandlers()
  lifecycle.go         ← shutdown budget (43 s) · gracefulStop · poolCloser · /healthz · /readyz
  identity.go          ← loggerEnv() helper
  config.go            ← Config struct · loadConfig() — 20 required + 2 optional env vars
  swagger_info.go      ← swaggo global annotations

internal/
  core/domain/         ← Entities, value objects, DomainError catalogue (no external deps)
    notification.go    ← Notification, InboxCursor, EncodeCursor/DecodeCursor, ListInboxParams, InsertParams
    chat.go            ← ChatIntegration, ChatUserLink
    push.go            ← PushDevice
    delivery.go        ← Delivery
    settings.go        ← TenantNotificationSettings, DefaultAllowedChannels
    suppression.go     ← SuppressionResult
    systemsend.go      ← SystemSendRequest

  core/port/           ← Interfaces (one file per concern)
    inbound.go         ← InboxService · SlackService · TeamsService · SystemSendService
    outbound.go        ← OpenBaoClient
    inbox_repository.go · chat_repository.go · push_repository.go
    delivery_repository.go · settings_repository.go · suppression_repository.go
    outbox_repository.go · unread_cache.go · tx_runner.go · logger.go

  core/service/        ← Use cases
    inbox.go           ← InboxService — List, UnreadCount, MarkRead, MarkAllRead, Archive
    slack.go           ← SlackService — Install, Callback, Revoke, RevokeByExternalID, mintStateToken
    teams.go           ← TeamsService — InstallURL, HandleCallback, Uninstall
    systemsend.go      ← SystemSendService — Execute, buildSystemView (NT-1 UUID v5)

  adapter/inbound/
    http/
      router/routes.go ← Single source of truth for all 32 routes + middleware chains
      handler/         ← 13 Gin handlers + DTOs + errors.go + helpers.go
      middleware/      ← GUCBridgeMiddleware · RequireTenantAdmin · RequireOperatorRole
    botframework/      ← Slack HMAC validator · Teams JWT validator · activity dispatcher

  adapter/outbound/
    postgres/ (repo)   ← 7 repository impls + TxRunner (migrations/ owned by notification-common)
    valkey/            ← UnreadStore (go-redis/v9)
    openbao/           ← OpenBaoClient (KV token storage)
    auditlog/          ← Best-effort AL-5 audit client
    userprofile/       ← User email lookup client
    ses/               ← Email adapter (notification-common)
    metrics/           ← Prometheus registration (three-tier)
    logger/            ← Zap logger adapter; pg_bridge.go — PGLogger bridging gincommon.Logger → pgcommon.domain.Logger

api/
  asyncapi.yaml        ← AsyncAPI 3.0 event contract (NotificationCreated, NotificationRead)
  embed.go             ← //go:embed asyncapi.yaml var AsyncAPI []byte

docs/lld/              ← LLD rev 0.6.0
docs/swagger/          ← OpenAPI 3.0 spec (make swag output — not hand-authored)
docs/runbooks/         ← 9 per-alert operational runbooks
docs/errors.md         ← Error code catalog (all RFC 9457 code strings)
docs/invariants-coverage.md ← 27 invariants tracked to implementation

deploy/helm/           ← Helm chart (23 templates)
deploy/monitoring/     ← Prometheus alert/recording/slo rules + Grafana dashboards

scripts/
  init-db.sql          ← Creates notification_api (NOBYPASSRLS) + notification_migrator (BYPASSRLS) roles
  merge_coverage.py    ← Max-count coverage merge across unit and postgres suites
  patch-swagger-extensions.py ← Patches swagger tag order after make swag
  test_runner.py       ← Automated test runner against live service on :8080

test/
  unit/                ← Black-box service tests (fake port implementations, no Docker)
  postgres/            ← Postgres integration tests (testcontainers-go, build tag: postgres)
```

### Dependency rules (enforced structurally)

| Component | May depend on |
|---|---|
| `domain` | Nothing internal |
| `port` | `domain` only |
| `service` | `domain`, `port`, `metrics` (business-outcome recording at the point of outcome) |
| `adapters_inbound` (http/handler, botframework) | `service`, `port`, `domain`, `metrics`, `auditlog` |
| `adapters_outbound` (postgres, valkey, openbao, auditlog, userprofile, metrics, logger) | `port`, `domain` |
| `cmd/server` | Everything above |
| `test/` | Excluded from arch-lint scope |

### Storage and messaging

| Concern | Technology | Notes |
|---|---|---|
| **Primary store** | PostgreSQL 19 (via platform-pgcommon, `pgx/v5`) | 7 tables; `notification_api` NOBYPASSRLS role; GUC `app.tenant_id` set transaction-locally (RLS-1) |
| **Unread cache** | Valkey (Redis-compatible) via go-redis/v9 | Advisory-only — a miss or outage falls through to Postgres, never a hard failure (CACHE-9) |
| **Secret storage** | OpenBao KV | Slack bot tokens at `secret/data/notifications/slack/{tenant_id}` |
| **Events (outbound)** | AWS SNS + transactional outbox (`outbox_events`) | Topic: `notification.events`; two event types: `NotificationCreated`, `NotificationRead` |
| **Events (inbound)** | None (notification-api is a pure producer) | notification-router and notification-jobs consume; this service only writes `outbox_events` |

### Shared library dependencies

| Library | Version | Purpose |
|---|---|---|
| `platform-gincommon/v2` | v2.11.1 | HTTP middleware, Zap logging, OTel tracing (`StartSpan`, `SetSpanAttribute`, `NewSpanTracer`), Prometheus metrics, Platform Observability Registry |
| `platform-pgcommon/v2` | v2.2.1 | pgx/v5 pool (`PoolName`, `Logger`, `Tracer`), GUC injection (RLS-1), slow-query logging, per-query OTel spans, SQLSTATE helpers; `pgmetrics.InitWithIdentity` for Tier 1 `platform_db_*` metrics |
| `platform-events/v2` | v2.5.0 | Transactional outbox (`outbox.Enqueue`), CloudEvents envelope, consumer-side dedup (`inbox.Handler`, `inbox.Store`) |
| `notification-common` | latest | Domain types, notification catalog, `notifevents` (event envelope types), `notifmetrics`, `schema` (version gate), `store` (ncstore — `EnqueueEvent`, `CancelPendingForIntegration`) |
