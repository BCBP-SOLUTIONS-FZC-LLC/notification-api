# notification-api — Low-Level Design

## Tender Management SaaS Platform — Notification Domain

| Field | Value |
|---|---|
| Document type | Low-Level Design (LLD) |
| Service | `notification-api` |
| Go module | `github.com/BCBP-SOLUTIONS-FZC-LLC/notification-api` (`go 1.26.10`, `toolchain go1.26.11`) |
| Status | Draft 0.1.0, for review. No code yet |
| Base HLD | `hld-notification-service-v0.29.md` §5.1, §6, §7.3, §8.3–§8.6, §9, §11, §12.4–§12.7, §13, §14, §15, §18 |
| Shared libraries | `platform-gincommon/v2` v2.11.1 · `platform-pgcommon/v2` v2.2.0 · `platform-events/v2` v2.4.0 |
| Common library | `notification-common` (catalog, domain, schema, store, notifevents, notifmetrics) |
| Sibling LLDs | `lld-notification-router.md`, `lld-notification-dispatcher.md`, `lld-notification-jobs.md`, `lld-notification-common.md` |
| Reference LLDs | `iam-lld-org-membership-service.md` (structure, RLS, migrations pattern) |
| Deployment stage | In development — nothing deployed to any environment |

### Revision history

| Rev | Date | Change |
|---|---|---|
| 0.6.0 | 2026-12-17 | **Dependency updates + vuln fix.** `govulncheck -mode=binary` found GO-2024-2947 (log info leak) in `hashicorp/go-retryablehttp@v0.7.6` → patched to v0.7.8 via `hashicorp/vault/api` v1.14.0 → v1.23.0. Direct dep updates: `golang-jwt/jwt/v5` v5.3.1 → v5.4.0, `redis/go-redis/v9` v9.7.3 → v9.24.1, `golang.org/x/net` v0.64.0 → v0.65.0. Transitives pulled: `golang.org/x/crypto` v0.60.0 → v0.61.0, `go-sockaddr` v1.0.2 → v1.0.7, `go-secure-stdlib/parseutil` v0.1.6 → v0.2.0. `go mod tidy` clean; build and 454 tests pass; re-scan shows no vulnerabilities. |
| 0.5.0 | 2026-12-17 | **Platform lib wiring + web-shell handoff.** `platform-gincommon/v2` v2.10.2 → v2.11.1. `pgmetrics.InitWithIdentity` added (Tier 1 `platform_db_*` metrics). Pool wired with `PoolName: "app"`, slow-query logger bridge (`PGLogger`), and `gincommon.NewSpanTracer`. Outbound clients (`userprofile`, `auditlog`, `openbao`) wrapped with `gincommon.StartSpan`. §16: added NA-OQ-6 (stale push device cleanup, blocked on notification-router) and NA-OQ-7 (SSE stream endpoint, blocked on Valkey pub/sub). |
| 0.4.0 | 2026-12-10 | **Resolved NA-OQ-3 and DISC-1.** §5.3: removed U-2 compatibility route (DISC-1 — service is pre-release; C-IAM-13 caller already references U-1 per IAM HLD v1.60 §10.5). §5.4 O-3 DELETE: added AL-5 best-effort audit write (`email.suppression_removed`, tier `security_3y`) after each successful suppression removal; actor resolved from `x-user-id`; Find-before-Remove pattern to capture reason for audit payload. `notification_api_suppression_removes_total` incremented on the same path. §16: marked NA-OQ-3 and DISC-1 as Resolved. New files: `internal/adapter/auditlog/client.go`, `internal/metrics/metrics.go`. |
| 0.3.0 | 2026-12-10 | **Resolved NA-OQ-2 and NA-OQ-5.** §4.3.5: defined exact JSON schema for `chat_user_links.conversation_ref` (Bot Framework `ConversationReference`). §5.4 CB-2: added explicit JSON structure stored on `conversationUpdate`. §5.4 T-9: clarified consent-denied redirect URL and state-token consumption on denial. §16: marked NA-OQ-2 and NA-OQ-5 as Resolved. |
| 0.2.0 | 2026-12-09 | **Aligned with `notification-common` v1.0.0-rc.1 (phases 1–8, LLD rev 0.2/0.3).** §4.2: `notif_channel` is now a text domain (open registry, LC-D20), not an enum; added `RecipientKind`, `LinkKind`, `SubjectRef` key table. §4.3.2 `notification_deliveries`: two new columns (`recipient_kind`, `credential_link_hash`), new constraint `chk_address_recipient`, three new indexes (`idx_delivery_held`, `idx_delivery_pending_age`, `idx_delivery_chat_target`). §4.3.1: added `idx_notif_user`. §4.3.3: added `idx_push_last_success`. §4.3.5: added `idx_chat_link_user`. §4.3.6: `allowed_channels` has no DB-level DEFAULT (D-78). §3.3: expanded store references (ST-1–ST-5). Catalog updated to 67 types (65 user-facing). T-7/T-11 uninstall now references `store.CancelPendingForIntegration` (ST-5); O-2 resend references `store.SetDeliveryStatus` (ST-1) and `store.EnqueueDispatch` (ST-2). |
| 0.1.0 | 2026-12-09 | First draft from HLD v0.29 and `notification-common` LLD rev 0.1.1 |

---

### Table of Contents

1. [Document Overview](#1-document-overview)
2. [Service Responsibilities and Boundaries](#2-service-responsibilities-and-boundaries)
3. [Architecture and Package Layout](#3-architecture-and-package-layout)
4. [Data Model](#4-data-model)
5. [API Contract](#5-api-contract)
6. [Caching Design](#6-caching-design)
7. [Event Architecture](#7-event-architecture)
8. [Key Request Flows](#8-key-request-flows)
9. [Concurrency, Consistency, and Failure Handling](#9-concurrency-consistency-and-failure-handling)
10. [Security](#10-security)
11. [Observability](#11-observability)
12. [Configuration](#12-configuration)
13. [Deployment and Scaling](#13-deployment-and-scaling)
14. [Testing Strategy](#14-testing-strategy)
15. [GDPR, Data Lifecycle, and Compliance](#15-gdpr-data-lifecycle-and-compliance)
16. [Open Questions and Sign-off Register](#16-open-questions-and-sign-off-register)
17. [Appendix — Error Taxonomy](#17-appendix--error-taxonomy)
18. [Integration Details](#18-integration-details)
19. [Migration Strategy](#19-migration-strategy)
20. [Operational Considerations](#20-operational-considerations)
21. [Performance Considerations](#21-performance-considerations)

---

## 1. Document Overview

`notification-api` is the **synchronous HTTP service** of the Notification domain. It is the only Notification deployable with an inbound route from the Envoy Gateway. Its peers — `notification-router` (async event consumer), `notification-dispatcher` (provider delivery), and `notification-jobs` (CronJobs) — have no public-facing routes.

The service serves:
- The **in-app inbox** (list, unread count, mark read, archive).
- **Push device registration** (FCM tokens).
- **Slack and Microsoft Teams** tenant installation, user linking, and provider callbacks.
- **Tenant notification settings** (allowed channels, content level).
- The **notification-type catalog** consumed by the preference UI.
- **Operator** management routes (template preview, delivery resend, suppression management).
- A **mesh-only system-send** path (`/internal/v1/notifications/system`) used exclusively by `notification-jobs`.

It also runs the domain's **Helm pre-upgrade migrate hook** using the `notification-migrate` image from `notification-common`.

### 1.1 Relationship to the HLD

| HLD section | Where it lands in this LLD |
|---|---|
| §5.1 notification-api | §2 responsibilities, §3 layout |
| §6.1 catalog model | §5.4 `A-1`, §8.1 catalog route |
| §7.3 preference evaluation | §5 (catalog only; preferences are written to User Profile) |
| §8.3 in-app inbox | §5.4 `U-1`–`U-5` |
| §8.4 push | §5.4 `U-6`–`U-7` |
| §8.5 Slack | §5.4 `T-1`–`T-5`, §8.3 |
| §8.6 Teams | §5.4 `T-6`–`T-9`, §8.4 |
| §9 schema | §4 |
| §11 API surface | §5 |
| §12.4 Slack install flow | §8.3 |
| §13 security/privacy | §10 |
| §14 reliability | §9 |
| §15 observability | §11 |
| §18 deployment | §13, §19 |
| §19 contract changes | referenced inline per route |

---

## 2. Service Responsibilities and Boundaries

### 2.1 In scope

| Concern | Routes |
|---|---|
| **Inbox** — list (keyset-paginated), unread count badge, mark read, mark-all-read, archive | `U-1`–`U-5` |
| **Push device registration** — register and remove FCM tokens | `U-6`–`U-7` |
| **Channel status** — per-user connection state across email, push, Slack, Teams | `U-8` |
| **Chat link management** — relink (re-run match), confirm `matched` → `confirmed`, unlink | `U-9`–`U-11` |
| **Notification-type catalog** — the public list the preference UI renders | `A-1` |
| **Tenant notification settings** — CRUD for `allowed_channels` and `external_content_level` | `T-1`–`T-2` |
| **Slack integration** — tenant OAuth install, callback, default channel, uninstall | `T-3`–`T-7` |
| **Teams integration** — Entra admin consent, callback, default channel, uninstall | `T-8`–`T-11` |
| **Admin delivery status** — whether a user's email is suppressed or channels are unlinked | `T-12` |
| **Provider callbacks** — Slack Events API, Teams Bot Framework (unauthenticated-at-gateway, signature-verified inside) | `CB-1`–`CB-2` |
| **Operator routes** — template preview, delivery resend, email suppression read and remove | `O-1`–`O-3` |
| **System send** — `POST /internal/v1/notifications/system`, mesh-only, used by `notification-jobs` | `I-1` |
| **Helm migrate hook** — the `notification-migrate` image runs as a Kubernetes pre-upgrade Job from this chart | §19 |
| **Outbox writes** — `NotificationRead` and system-send `NotificationCreated` written to `outbox_events`; relayed by the router | §7.3 |

### 2.2 Out of scope (owned elsewhere)

| Concern | Owner |
|---|---|
| Consuming domain events, recipient resolution, writing inbox rows | `notification-router` |
| Rendering templates and sending via SES / FCM / Slack / Teams | `notification-dispatcher` |
| Scheduled maintenance jobs | `notification-jobs` |
| Catalog types, templates, schema, migrations, shared queries | `notification-common` |
| User notification preferences (read and write) | User Profile (`user_notification_preferences`) |
| Signing the trial reactivation link | Signup BFF (RL-1) |
| Slack user matching after install (the background lookup job) | `notification-dispatcher` |
| Teams per-user app installation via Graph | `notification-dispatcher` |

### 2.3 Ownership split — API vs. dispatcher for Slack/Teams

The API owns the **tenant-level OAuth / consent flow** (install, token storage, uninstall) and the **provider callbacks** that signal revocation. The dispatcher owns the **user-level** side (matching platform users to Slack/Teams identities, per-user Teams app installation, sending messages). This split keeps internet egress in the dispatcher alone, as HLD N-D12 requires.

---

## 3. Architecture and Package Layout

The service follows the Clean Architecture layout of IAM §15.3: one `cmd/server` entry point, `internal/` for all application code, and no domain logic outside what `notification-common` exports.

```
notification-api/
├── cmd/server/main.go                      # wire-up: config → pool → Valkey → routes → server
├── internal/
│   ├── config/config.go                    # env-variable readers (platform-gincommon/v2 pattern)
│   ├── handler/
│   │   ├── inbox.go                        # U-1..U-5: list, unread-count, mark-read, read-all, archive
│   │   ├── pushdevice.go                   # U-6..U-7: register, remove
│   │   ├── channels.go                     # U-8: GET /api/v1/me/channels
│   │   ├── chatlinks.go                    # U-9..U-11: relink, confirm, unlink
│   │   ├── catalog.go                      # A-1: GET /api/v1/notification-types
│   │   ├── settings.go                     # T-1..T-2: tenant notification settings
│   │   ├── slack.go                        # T-3..T-7: Slack install, callback, default-channel, uninstall
│   │   ├── teams.go                        # T-8..T-11: Teams install, callback, default-channel, uninstall
│   │   ├── deliverystatus.go               # T-12: admin delivery status
│   │   ├── slackcallback.go                # CB-1: POST /hooks/slack/events
│   │   ├── teamscallback.go                # CB-2: POST /hooks/teams/messages
│   │   ├── operator.go                     # O-1..O-3: preview, resend, suppression
│   │   └── systemsend.go                   # I-1: POST /internal/v1/notifications/system
│   ├── middleware/
│   │   ├── tenant.go                       # extract x-* headers, set RLS GUC
│   │   └── operator.go                     # require platform_operator role
│   ├── repo/
│   │   ├── inbox.go                        # inbox queries + notification-common pkg/store wrappers
│   │   ├── pushdevice.go
│   │   ├── chat.go
│   │   ├── settings.go
│   │   ├── suppression.go                  # calls email_suppression_find() / email_suppression_remove()
│   │   └── outbox.go                       # outbox writes (NotificationRead, system-send NotificationCreated)
│   ├── service/
│   │   ├── inbox.go                        # mark-read: DB write + Valkey decrement + outbox in one tx
│   │   ├── slack.go                        # OAuth state mint/validate, token exchange, OpenBao write
│   │   ├── teams.go                        # admin consent, uninstall
│   │   └── systemsend.go                   # validate + write notification row + outbox
│   ├── valkey/
│   │   └── unread.go                       # Get, Increment, Decrement, SetZero, Invalidate
│   └── routes/routes.go                    # Gin router registration
├── Dockerfile
├── helm/
│   └── Chart.yaml / values.yaml / templates/
│       ├── deployment.yaml
│       ├── hpa.yaml
│       ├── networkpolicy.yaml
│       ├── authorizationpolicy.yaml
│       └── pre-upgrade-migrate-job.yaml    # the migrate hook (§19)
└── docs/
    └── observability/metric-registry.md   # generated by CI (metricslint)
```

### 3.1 Shared library dependencies (HLD §3.3)

```
require (
    github.com/BCBP-SOLUTIONS-FZC-LLC/notification-common   <pinned>
    github.com/BCBP-SOLUTIONS-FZC-LLC/platform-gincommon/v2 v2.11.1
    github.com/BCBP-SOLUTIONS-FZC-LLC/platform-pgcommon/v2  v2.2.0
    github.com/BCBP-SOLUTIONS-FZC-LLC/platform-events/v2    v2.4.0
    github.com/gin-gonic/gin                                 v1.10.x
    github.com/redis/go-redis/v9                             v9.x
    github.com/google/uuid                                   v1.6.0
)
```

No AWS SNS/SQS SDK is imported directly — all event publishing goes through `platform-events/v2` and the outbox.

### 3.2 Dependency rules (enforced in CI)

| Rule | Detail |
|---|---|
| **No direct AWS SDK** | Outbox writes only via `platform-events/v2`. `notification-api` never calls `sns:Publish` or `sqs:SendMessage`. |
| **No direct pgx** | All DB access via `platform-pgcommon/v2` pool and `RunInTx`. |
| **No direct Redis commands outside `internal/valkey`** | All Valkey operations isolated behind the `valkey.UnreadStore` interface. |
| **No business logic outside `notification-common`** | Catalog lookups, ID derivation, preference evaluation, content classes — all from the shared library. |

### 3.3 Shared library integration

| Library | Used for |
|---|---|
| `platform-gincommon/v2` | ObservabilityMiddlewares, header extraction, RFC 9457 problem details, metric registerer, logger |
| `platform-pgcommon/v2` | Pool, `SetTenantGUC`, `RunInTx`, schema migration runner |
| `platform-events/v2` | Outbox write (`outbox.Enqueue`); no SQS consumer in this service |
| `notification-common/pkg/catalog` | `All()`, `Lookup()`, `PublicCatalog(locale)` — 67 types (65 user-facing + 2 internal) |
| `notification-common/pkg/ids` | `NotificationID(sourceEventID, userID, typeCode)`, `DeliveryID(notifID, channel, targetRef)` — both deterministic UUIDv5 |
| `notification-common/pkg/addr` | `NormalizeEmail`, `NewHasher(key ≥ 32 bytes)` → `(*Hasher).Email(addr)`, `LinkHash(url)` (plain SHA-256) |
| `notification-common/pkg/links` | `NewBuilder(appBaseURL)` → `Build(slug, kind, ref)`, `SignIn(slug)`, `TenderLink(slug, deepLinkPath)` |
| `notification-common/pkg/notifevents` | `NewNotificationRead()`, `NewNotificationCreated()` envelope constructors; `RoutingPublisher` |
| `notification-common/pkg/store` | ST-1 `SetDeliveryStatus`, ST-2 `EnqueueDispatch`, ST-3 `EnqueueEvent`, ST-4 `CancelPendingForUser`, ST-5 `CancelPendingForIntegration` |
| `notification-common/pkg/notifmetrics` | Tier 2 `notifications_*` metric registration via `RegisterWithGincommon()` |
| `notification-common/pkg/domain` | Enums, structs, `SubjectRef`, `RecipientKind`, `LinkKind`, delivery state machine |

---

## 4. Data Model

`notification-api` **owns no database tables and writes no migrations.** The entire `notification` database schema — DDL, enums, indexes, RLS policies, triggers, SECURITY DEFINER functions, and migrations — is owned by `notification-common` and applied by the `notification-migrate` Helm hook (§19) before this service starts (see `lld-notification-common.md` §4 for authoritative definitions).

> **Why all table details are included here:** a developer working on this service should never need to open another document to understand a column, constraint, or index referenced in a handler. The table definitions below are mirrored from `notification-common` for reference. If a definition here conflicts with `notification-common`, the common library is authoritative.

### 4.1 Database role and connection pool

| Property | Value |
|---|---|
| DB role | `notification_api` |
| PgBouncer pool size | 20 connections (HLD §9.1) |
| `BYPASSRLS` | No — every query is RLS-enforced |
| Connection string | `DB_URL` env var, injected from OpenBao via External Secrets |

The pool is managed by `platform-pgcommon/v2`. The RLS GUC (`app.tenant_id`) is set via `pgcommon.SetTenantGUC(ctx, tx, tenantID)` before every transaction. A missing or malformed tenant ID causes `notification-common`'s fail-closed `rls_check_tenant()` function to deny all reads and writes.

### 4.2 Types and enums (defined in `notification-common`)

```sql
-- rev 0.3 (LC-D20): notif_channel is a TEXT DOMAIN, not an enum.
-- Channels are an open registry validated by pattern ^[a-z][a-z0-9_]{1,31}$.
-- The five built-in values are constants in pkg/domain: email, in_app, push, slack, teams.
-- New channels can be registered without a migration.
CREATE DOMAIN notif_channel AS text CHECK (VALUE ~ '^[a-z][a-z0-9_]{1,31}$');

CREATE TYPE notif_urgency     AS ENUM ('normal', 'high', 'critical');
CREATE TYPE delivery_status   AS ENUM ('pending', 'held', 'sent', 'delivered',
                                        'failed', 'suppressed', 'cancelled');
CREATE TYPE integration_state AS ENUM ('active', 'revoked', 'error');
```

**Additional domain types (Go, `pkg/domain`):**

| Type | Values | Used in |
|---|---|---|
| `Category` | `security`, `billing`, `usage`, `work`, `access`, `account`, `tenant` | Catalog, `A-1` response |
| `RecipientKind` | `user`, `address` | `notification_deliveries.recipient_kind` (D-9) |
| `LinkKind` | 16 values: `dashboard`, `task`, `tender`, `artefact`, `artefact_version`, `profile`, `notification_settings`, `delegation_settings`, `user_management`, `billing`, `billing_payment_method`, `billing_invoices`, `billing_reactivate`, `billing_addons`, `usage`, `sign_in` | `links.Builder` |
| `ContentClass` | `C0`, `C1`, `C2` | Dispatcher rendering |
| `ExternalContentLevel` | `standard`, `minimal` | `tenant_notification_settings` |

**`SubjectRef` allowed keys** (11 total, `pkg/domain.SubjectRef.Validate()`):
`tender_id`, `workflow_instance_id`, `task_id`, `artefact_id`, `artefact_version_id`, `generation_id`, `delegation_id`, `resource`, `period_end`, `provider`, `export_id` (rev 0.2). Unknown keys are rejected at construction time.

### 4.3 Tables (mirrored from `notification-common` for reference)

Each table entry follows a fixed two-part structure:
**4.3.x.1 Columns & Constraints** · **4.3.x.2 Invariants**

---

#### Table T.1 — `notifications`

The in-app inbox and system of record for every notification. Partitioned `BY RANGE (created_at)`, monthly. Partitions are created ahead of time by `notification-jobs` and dropped after 90 days.

##### 4.3.1.1 Columns, Constraints & Indexes

| # | Column | Type | Nullable | Default | Notes |
|---|---|---|---|---|---|
| 1 | `id` | uuid | NOT NULL | — | UUIDv5(`source_event_id`, `user_id`, `type_code`). Deterministic — never generated randomly; redelivery-safe |
| 2 | `tenant_id` | uuid | NOT NULL | — | RLS key |
| 3 | `user_id` | uuid | NOT NULL | — | Recipient (IAM subject UUID) |
| 4 | `type_code` | text | NOT NULL | — | Catalog code, e.g. `work.task_assigned` |
| 5 | `urgency` | notif_urgency | NOT NULL | — | `normal` / `high` / `critical` |
| 6 | `source_event_id` | uuid | NOT NULL | — | The domain event that triggered this row |
| 7 | `collapse_key` | text | NOT NULL | — | Type-defined collapse key (HLD §6.2) |
| 8 | `collapse_count` | int | NOT NULL | `1` | Incremented by router when an unread match is collapsed |
| 9 | `title` | text | NOT NULL | — | In-app rendered title (full content — never minimized) |
| 10 | `body` | text | NOT NULL | — | In-app rendered body |
| 11 | `deep_link` | text | NOT NULL | — | Built by `notification-common/pkg/links` |
| 12 | `subject_ref` | jsonb | NOT NULL | `'{}'` | `{tender_id?, instance_id?, task_id?, …}` for filtering |
| 13 | `created_at` | timestamptz | NOT NULL | — | The source event's CloudEvents `time` — **not** `now()` |
| 14 | `read_at` | timestamptz | NULL | `NULL` | Set when user marks read |
| 15 | `archived_at` | timestamptz | NULL | `NULL` | Set when user archives; hidden from default inbox view |

- **PRIMARY KEY** `pk_notifications`: `(id, created_at)` — partition key required in PK for partitioned tables.
- **UNIQUE** `uq_notifications_event`: `(source_event_id, user_id, type_code, created_at)` — prevents duplicate inbox rows from event redelivery or replay.
- **INDEX** `idx_notif_inbox`: `(tenant_id, user_id, created_at DESC) WHERE archived_at IS NULL` — drives U-1 keyset pagination (hot read path).
- **INDEX** `idx_notif_unread`: `(tenant_id, user_id) WHERE read_at IS NULL` — drives U-3 SQL fallback count when Valkey is unavailable.
- **INDEX** `idx_notif_collapse`: `(tenant_id, user_id, collapse_key, created_at DESC) WHERE read_at IS NULL` — router collapse check only.
- **INDEX** `idx_notif_user`: `(tenant_id, user_id, created_at)` — `store.CancelPendingForUser` (ST-4) used by router (user disabled/deleted) and API (future).

##### 4.3.1.2 Invariants

| # | Invariant |
|---|---|
| NT-1 | `id` is always derived by `notification-common/pkg/ids.NotificationID(source_event_id, user_id, type_code)`. The API never generates a random UUID for a notification. |
| NT-2 | `created_at` is the source event's CloudEvents `time`, not the DB insert time. The partition key must be included in every `WHERE` clause to avoid cross-partition fan-out. |
| NT-3 | The API never modifies `title`, `body`, `deep_link`, or `collapse_count`. These are written once by the router and are immutable from the API's perspective. |

---

#### Table T.2 — `notification_deliveries`

When the router decides a notification should be sent over email, push, Slack, or Teams, it creates one delivery row per channel. This table **tracks the full lifecycle of each send attempt** — from `pending` through to `sent`, `delivered`, `failed`, or `cancelled`. The dispatcher picks up `pending` rows, calls the provider, and updates the status. The API uses this table when an admin uninstalls Slack/Teams (cancels pending rows) or an operator resends a failed delivery. It is partitioned on the same monthly boundaries as `notifications` and always dropped first so the foreign-key constraint is never violated.

##### 4.3.2.1 Columns, Constraints & Indexes

| # | Column | Type | Nullable | Default | Notes |
|---|---|---|---|---|---|
| 1 | `id` | uuid | NOT NULL | — | **PK component.** Random UUID |
| 2 | `tenant_id` | uuid | NOT NULL | — | RLS key |
| 3 | `notification_id` | uuid | NOT NULL | — | **FK** → `notifications(id, notification_created_at)` ON DELETE CASCADE |
| 4 | `notification_created_at` | timestamptz | NOT NULL | — | **PK component.** Partition key; must equal the parent notification's `created_at` |
| 5 | `channel` | notif_channel | NOT NULL | — | CHECK `channel <> 'in_app'` — in-app is the notification row itself |
| 6 | `target_ref` | text | NOT NULL | — | Email address hash / FCM device ID / chat link ID |
| 7 | `target_address_enc` | bytea | NULL | `NULL` | KMS-encrypted billing-contact address; cleared by dispatcher once delivery is final |
| 8 | `status` | delivery_status | NOT NULL | `'pending'` | Current delivery state |
| 9 | `hold_until` | timestamptz | NULL | `NULL` | Only set while `status = 'held'` (cascade-revoke hold window) |
| 10 | `attempt_count` | int | NOT NULL | `0` | Incremented by dispatcher on each send attempt |
| 11 | `provider_message_id` | text | NULL | `NULL` | Set by dispatcher after the provider accepts the message |
| 12 | `last_error_code` | text | NULL | `NULL` | Last permanent or retryable provider error code |
| 13 | `recipient_kind` | text | NOT NULL | `'user'` | **(rev 0.2, D-9)** CHECK `IN ('user', 'address')`. `user` = `user_id`-based delivery; `address` = raw email address (billing contact only). `address`-kind deliveries may only use `channel = 'email'`. |
| 14 | `credential_link_hash` | bytea | NULL | `NULL` | **(rev 0.2, LC-D19)** SHA-256 of credential links stored in this delivery (RL-1 reactivation URL for `tenant.trial_expired`; Tender export link for `tenant.export_ready`). Used for support lookup (90-day retention). Never logged. Set by dispatcher; never by the API. |
| 15 | `created_at` | timestamptz | NOT NULL | `now()` | |
| 16 | `updated_at` | timestamptz | NOT NULL | `now()` | Trigger-managed; never set directly |

- **PRIMARY KEY** `pk_delivery`: `(id, notification_created_at)` — partition key required in PK.
- **UNIQUE** `uq_delivery`: `(notification_id, channel, target_ref, notification_created_at)` — prevents duplicate external deliveries from dispatch redelivery.
- **FOREIGN KEY** `fk_delivery_notification`: `(notification_id, notification_created_at)` → `notifications(id, created_at)` ON DELETE CASCADE — delivery cannot exist without its notification row.
- **CHECK** `chk_address_recipient`: `recipient_kind = 'user' OR channel = 'email'` — `address`-kind deliveries are email-only.
- **INDEX** `idx_delivery_status`: `(status, updated_at) WHERE status IN ('pending', 'failed', 'held')` — dispatcher claim loop and `stuck-delivery-sweep` job.
- **INDEX** `idx_delivery_held`: `(hold_until) WHERE status = 'held'` — `held-release` job sweep.
- **INDEX** `idx_delivery_pending_age`: `(created_at) WHERE status = 'pending'` — stuck-delivery-sweep age check.
- **INDEX** `idx_delivery_chat_target`: `(target_ref) WHERE channel IN ('slack', 'teams') AND status IN ('pending', 'held', 'failed')` — `store.CancelPendingForIntegration` (ST-5) used by T-7, T-11, CB-1, CB-2.

##### 4.3.2.2 Invariants

| # | Invariant |
|---|---|
| DL-1 | The API may only transition `status` to `cancelled` (uninstall) or `pending` (resend). All other status values — `sent`, `delivered`, `failed`, `held`, `suppressed` — are set exclusively by the dispatcher. |
| DL-2 | A resend (O-2) is only valid when `status IN ('failed', 'cancelled')`. Any other state returns `409 delivery_not_resendable` before any DB write. |
| DL-3 | `notification_created_at` must equal the parent notification's `created_at` in every query to hit the correct partition and satisfy the FK. |

---

#### Table T.3 — `push_devices`

Stores the Firebase Cloud Messaging (FCM) tokens that the mobile and web apps register after a user signs in. Each row represents one device belonging to one user in one tenant. When the user signs out or the token expires, the row is **deactivated** (never deleted) so the dispatcher can record `last_success_at` on any in-flight delivery. The API is the only writer for this table — it registers tokens on login (U-7) and deactivates them on logout (U-8).

##### 4.3.3.1 Columns, Constraints & Indexes

| # | Column | Type | Nullable | Default | Notes |
|---|---|---|---|---|---|
| 1 | `id` | uuid | NOT NULL | — | PK |
| 2 | `tenant_id` | uuid | NOT NULL | — | RLS key |
| 3 | `user_id` | uuid | NOT NULL | — | Owner of the device token |
| 4 | `platform` | text | NOT NULL | — | CHECK `IN ('android', 'ios', 'web')` |
| 5 | `fcm_token` | text | NOT NULL | — | Firebase registration token |
| 6 | `device_label` | text | NULL | `NULL` | User-supplied label (e.g. "My iPhone") |
| 7 | `app_version` | text | NULL | `NULL` | App version string at registration time |
| 8 | `last_success_at` | timestamptz | NULL | `NULL` | Set by dispatcher after a successful FCM send |
| 9 | `deactivated_at` | timestamptz | NULL | `NULL` | Set by API (U-8) or `push-device-expiry` job after 60 days inactive |
| 10 | `created_at` | timestamptz | NOT NULL | `now()` | |

- **PRIMARY KEY** `pk_push_devices`: `(id)`.
- **UNIQUE INDEX** `uq_push_token_active`: `(fcm_token) WHERE deactivated_at IS NULL` — one active registration per token; enforces the shared-device transfer rule.
- **INDEX** `idx_push_user`: `(tenant_id, user_id) WHERE deactivated_at IS NULL` — U-9 channel status and dispatcher target lookup.
- **INDEX** `idx_push_last_success`: `(last_success_at) WHERE deactivated_at IS NULL` — `push-device-expiry` job (60-day inactive sweep).

##### 4.3.3.2 Invariants

| # | Invariant |
|---|---|
| PD-1 | The same `fcm_token` re-registered by a different user transfers ownership — the existing active row is updated, not duplicated. This ensures a shared/transferred device never shows the previous user's notifications. |
| PD-2 | `DELETE /api/v1/push-devices/:id` only sets `deactivated_at`; it never hard-deletes the row. The row is kept for auditing and because the dispatcher may still be processing deliveries against it. |

---

#### Table T.4 — `chat_integrations`

One row per Slack or Teams integration per tenant.

##### 4.3.4.1 Columns, Constraints & Indexes

| # | Column | Type | Nullable | Default | Notes |
|---|---|---|---|---|---|
| 1 | `id` | uuid | NOT NULL | — | PK |
| 2 | `tenant_id` | uuid | NOT NULL | — | RLS key |
| 3 | `provider` | text | NOT NULL | — | CHECK `IN ('slack', 'teams')` |
| 4 | `external_tenant_id` | text | NOT NULL | — | Slack `team_id` / Microsoft Entra tenant ID |
| 5 | `secret_path` | text | NULL | `NULL` | OpenBao KV path for the Slack bot token. NULL for Teams (no per-tenant secret) |
| 6 | `default_channel_ref` | text | NULL | `NULL` | Channel ID/reference for tenant-level announcement posts |
| 7 | `state` | integration_state | NOT NULL | `'active'` | `active` / `revoked` / `error` |
| 8 | `installed_by` | uuid | NOT NULL | — | The tenant admin who initiated the install |
| 9 | `installed_at` | timestamptz | NOT NULL | `now()` | |
| 10 | `revoked_at` | timestamptz | NULL | `NULL` | Set when the integration is revoked |

- **PRIMARY KEY** `pk_chat_integrations`: `(id)`.
- **UNIQUE** `uq_chat_integration`: `(tenant_id, provider)` — one integration per provider per tenant.
- **UNIQUE INDEX** `uq_chat_external`: `(provider, external_tenant_id) WHERE state = 'active'` — prevents two platform tenants linking to the same Slack workspace.

##### 4.3.4.2 Invariants

| # | Invariant |
|---|---|
| CI-1 | `external_tenant_id` is set at insert from the OAuth callback payload and never updated. Tenant identity is looked up from this field by callback handlers — never from request headers. |
| CI-2 | `secret_path` is written once at Slack install (T-5) pointing to the OpenBao KV key. The API deletes the OpenBao secret on uninstall (T-7) but leaves `secret_path` as-is in the DB row (the row is already marked `revoked`). |

---

#### Table T.5 — `chat_user_links`

Per-user Slack / Teams account linking, one row per `(user, integration)`.

##### 4.3.5.1 Columns, Constraints & Indexes

| # | Column | Type | Nullable | Default | Notes |
|---|---|---|---|---|---|
| 1 | `id` | uuid | NOT NULL | — | PK |
| 2 | `tenant_id` | uuid | NOT NULL | — | RLS key |
| 3 | `user_id` | uuid | NOT NULL | — | Platform user ID |
| 4 | `integration_id` | uuid | NOT NULL | — | FK → `chat_integrations(id)` ON DELETE CASCADE |
| 5 | `external_user_id` | text | NOT NULL | — | Slack user ID (`U…`) / Entra object ID |
| 6 | `conversation_ref` | jsonb | NULL | `NULL` | Teams proactive-message conversation reference (from CB-2 `conversationUpdate`); Slack DM channel ID. For Teams, stored as a Bot Framework `ConversationReference` object — see schema below. |
| 7 | `status` | text | NOT NULL | — | CHECK `IN ('matched', 'confirmed', 'unlinked', 'unavailable')` |
| 8 | `updated_at` | timestamptz | NOT NULL | `now()` | Trigger-managed |

- **PRIMARY KEY** `pk_chat_user_links`: `(id)`.
- **UNIQUE** `uq_chat_user`: `(integration_id, user_id)` — one link row per user per integration.
- **FOREIGN KEY** `fk_link_integration`: `integration_id` → `chat_integrations(id)` ON DELETE CASCADE — link is removed when the integration is deleted.
- **INDEX** `idx_chat_link_user`: `(tenant_id, user_id)` — recipient channel lookup by router and U-9.

**`conversation_ref` JSON schema (Teams only, resolved NA-OQ-2):**

```json
{
  "activityId":  "string",
  "channelId":   "msteams",
  "serviceUrl":  "https://smba.trafficmanager.net/<region>/",
  "bot": {
    "id":   "28:<TEAMS_BOT_APP_ID>",
    "name": "XpertPMS Notifications"
  },
  "user": {
    "id":          "29:<teams-user-id>",
    "name":        "Display Name",
    "aadObjectId": "<entra-object-id>"
  },
  "conversation": {
    "id":               "<conversation-id>",
    "isGroup":          false,
    "conversationType": "personal",
    "tenantId":         "<entra-tenant-id>"
  }
}
```

Fields required by the dispatcher to send a proactive message: `serviceUrl`, `bot.id`, `conversation.id`, `channelId`. `user.aadObjectId` is stored for correlation with `external_user_id`. All fields from the Bot Framework `conversationUpdate` activity are stored verbatim — do not reduce. For Slack, `conversation_ref` is `null`; the Slack DM channel ID is stored in `external_user_id`.

**Link `status` lifecycle:**

```
(dispatcher matches by email)
            ↓
        matched  ──── user confirms (U-11) ────▶  confirmed
            ↑                                          │
            └── relink (U-10) ◀────────────────── unlinked (U-12 / T-7 / T-11)
                                                       ▲
                              Entra policy blocks ──▶ unavailable
```

A `confirmed` link receives `C0` and `C1` content (including tender titles on unrestricted tenders). A `matched` link receives `C0` only.

##### 4.3.5.2 Invariants

| # | Invariant |
|---|---|
| CL-1 | Only a `matched` link may be confirmed (U-11). Any other `status` returns `409 link_not_matched` before any DB write. |
| CL-2 | `external_user_id` is set by the dispatcher (user-matching job). The API never writes to this column. |

---

#### Table T.6 — `tenant_notification_settings`

Per-tenant channel policy. One row per tenant; upserted, never deleted.

##### 4.3.6.1 Columns, Constraints & Indexes

| # | Column | Type | Nullable | Default | Notes |
|---|---|---|---|---|---|
| 1 | `tenant_id` | uuid | NOT NULL | — | PK and RLS key |
| 2 | `allowed_channels` | notif_channel[] | NOT NULL | **(no DB default, rev 0.3)** | CHECK `allowed_channels @> '{in_app}'` — `in_app` cannot be removed. The API supplies defaults from `channel.Descriptor.DefaultForNewTenants` on row creation (D-78). |
| 3 | `external_content_level` | text | NULL | `NULL` | `NULL` = follow tenant `residency_mode`; `'standard'` or `'minimal'` when admin overrides |
| 4 | `record_version` | bigint | NOT NULL | `1` | Optimistic concurrency counter; incremented on every update |
| 5 | `updated_by` | uuid | NULL | `NULL` | User ID of the last admin who changed settings |
| 6 | `updated_at` | timestamptz | NOT NULL | `now()` | Last update time |

- **PRIMARY KEY** `pk_tenant_notification_settings`: `(tenant_id)`.
- **CHECK** `chk_in_app_required`: `allowed_channels @> '{in_app}'` — `in_app` is mandatory and cannot be removed by any tenant admin.
- **CHECK** `chk_content_level`: `external_content_level IN ('standard', 'minimal')` or NULL — enforces the two valid override values.

##### 4.3.6.2 Invariants

| # | Invariant |
|---|---|
| TS-1 | `record_version` is managed entirely by the application — the upsert increments it via `record_version + 1` in the `ON CONFLICT DO UPDATE` clause. A body `record_version` that does not match the current row returns `409 version_conflict` with 0 rows updated. |
| TS-2 | `external_content_level = NULL` means the tenant is following `residency_mode` dynamically. A PUT with `null` returns the row to this follow-mode; the router computes the effective level from the tenant summary at routing time. |

---

#### Table T.7 — `email_suppressions` *(no RLS; API has no direct grant)*

Platform-wide bounce and complaint list. No `tenant_id` column, no RLS policy. The API reaches this table **only** through two `SECURITY DEFINER` functions defined in `notification-common` migration `000004`.

##### 4.3.7.1 Columns, Constraints & DEFINER Functions

| # | Column | Type | Nullable | Notes |
|---|---|---|---|---|
| 1 | `address_hash` | bytea | NOT NULL | PK — `HMAC-SHA256(key=ADDR_HMAC_KEY, data=normalize(address))`. Plaintext addresses never stored. |
| 2 | `reason` | text | NOT NULL | CHECK `IN ('hard_bounce', 'complaint', 'operator')` |
| 3 | `created_at` | timestamptz | NOT NULL | |

- **PRIMARY KEY**: `(address_hash)`.
- **FUNCTION** `email_suppression_find(address_hash bytea)` → `TABLE(reason text, created_at timestamptz)`: returns one row if suppressed; zero rows if not. `SECURITY DEFINER`, owned by `notification_migrator`.
- **FUNCTION** `email_suppression_remove(address_hash bytea)` → `void`: deletes the row; no-op if not found. `SECURITY DEFINER`, owned by `notification_migrator`.

##### 4.3.7.2 Invariants

| # | Invariant |
|---|---|
| ES-1 | No handler may enumerate or bulk-operate on `email_suppressions`. Every call operates on exactly one `HMAC-SHA256` address hash via the DEFINER functions. |
| ES-2 | The hash is always computed by `notification-common/pkg/addr.Hasher` with the `ADDR_HMAC_KEY` env var. Plaintext email addresses never reach the database layer. |

---

#### Table T.8 — `outbox_events` *(no RLS; INSERT only)*

Platform-wide event relay queue. The router's `platform-events/v2` outbox runner reads this table and publishes rows to SNS. The API only writes to it.

##### 4.3.8.1 Columns, Constraints & Indexes

| # | Column | Type | Nullable | Notes |
|---|---|---|---|---|
| 1 | `id` | uuid | NOT NULL | PK |
| 2 | `aggregate_id` | text | NOT NULL | Logical aggregate, e.g. `notification:<id>` |
| 3 | `event_type` | text | NOT NULL | CloudEvents `type` field |
| 4 | `payload` | jsonb | NOT NULL | CloudEvents envelope |
| 5 | `created_at` | timestamptz | NOT NULL | |
| 6 | `published_at` | timestamptz | NULL | Set by the router relay once published to SNS |

- **PRIMARY KEY**: `(id)`.

##### 4.3.8.2 Invariants

| # | Invariant |
|---|---|
| OB-1 | The `INSERT` is always inside the same `RunInTx` as the business DB mutation. An outbox row exists if and only if the state change committed. |
| OB-2 | The API never calls `outbox.Enqueue` outside a transaction. All calls go through `internal/repo/outbox.go`. |

---

#### Table T.9 — `processed_events` *(no RLS; API has no grant)*

Event dedup ledger. Used by the router (inbound domain events) and dispatcher (SES feedback consumer). The API has no SQS consumer and never touches this table.

| # | Column | Type | Notes |
|---|---|---|---|
| 1 | `event_id` | uuid | PK component |
| 2 | `consumer` | text | PK component — identifies which consumer claimed the event |
| 3 | `processed_at` | timestamptz | |

**`notification_api` grant: None.** Referenced here for completeness only.

### 4.4 Row-Level Security

RLS (`FORCE ROW LEVEL SECURITY`) is enforced on every table that has a `tenant_id` column, using `notification-common`'s `rls_check_tenant()` function. The function reads `current_setting('app.tenant_id', true)` and denies any row whose `tenant_id` does not match.

**RLS invariants:**

| # | Invariant |
|---|---|
| RLS-1 | Every transaction touching a tenant-scoped table calls `pgcommon.SetTenantGUC(ctx, tx, tenantID)` before any query. This sets `app.tenant_id`. Fail-closed: a missing or malformed value denies all access. |
| RLS-2 | `email_suppressions`, `outbox_events`, and `processed_events` have no `tenant_id` and no RLS policy. They are protected by grant alone — the API reaches `email_suppressions` only through DEFINER functions, and `outbox_events` only via `outbox.Enqueue`. |
| RLS-3 | The system-send handler (`I-1`) sets `app.tenant_id` from the validated `tenant_id` body field. The mesh-layer Istio `AuthorizationPolicy` ensures only `notification-jobs` SA can call this route; the body field is trusted on that basis. |

### 4.5 Schema version gate

On startup the API calls `schema.Check(NOTIFICATION_SCHEMA_MIN_VERSION)` from `notification-common/pkg/schema`. If the applied schema version is below the value compiled into the binary, the service refuses to start with a fatal log. `NOTIFICATION_SCHEMA_MIN_VERSION` is set at build time from the pinned `notification-common` module version. See §19 for the migrate hook that keeps the schema current.

---

## 5. API Contract

**Endpoint-count summary.**

| Group | Count |
|---|---|
| User routes (`U-*`) | 11 |
| All-user (catalog) (`A-*`) | 1 |
| Tenant-admin routes (`T-*`) | 12 |
| Provider callbacks (`CB-*`) | 2 |
| Operator routes (`O-*`) | 3 |
| Internal / mesh-only (`I-*`) | 1 |
| **Total** | **30** |

### 5.1 Conventions

- All routes under `/api/v1`. Internal routes under `/internal/v1`. Breaking changes would ship under `/api/v2`.
- Every route in the `/api/v1` group runs behind `platform-gincommon/v2`'s `ObservabilityMiddlewares` (panic recovery → request ID → tracing → metrics → logging → 30 s request deadline), `NormalizeAuthErrors`, `RequireAuth`, `ContextMiddleware`, `GUCBridgeMiddleware`, and `RequireJSONContentType` (415 `unsupported_media_type`).
- Provider callback routes (`CB-*`) run only `ObservabilityMiddlewares` and their own signature-verification middleware. No `RequireAuth`.
- Internal route (`I-1`) runs `ObservabilityMiddlewares` and no JWT validation; admission is by Istio `AuthorizationPolicy` (SA check).
- **The service trusts gateway-injected headers** `x-user-id`, `x-tenant-id`, `x-tenant-roles`, `x-residency-mode` under mesh mTLS. No JWT parsing in handlers.
- Errors: RFC 9457 `application/problem+json` via `platform-gincommon/v2/problem`, with a stable `code` field.
- Timestamps: RFC 3339 UTC. UUIDs: lowercase canonical.
- Request bodies capped at 1 MB.

**Three route groups with distinct auth models:**

| Group | Callers | Auth mechanism |
|---|---|---|
| `/api/v1/*` | Authenticated users | Gateway injects `x-user-id`, `x-tenant-id`, `x-tenant-roles` from validated JWT via `jwt_authn` + `ext_authz` |
| `/hooks/*`, `/integrations/*/callback` | Slack / Teams | No JWT; signature-verified inside the handler (§5.2, §13) |
| `/internal/v1/*` | `notification-jobs` only | Istio `AuthorizationPolicy` by ServiceAccount and pod label; no JWT |

**API invariants:**

| # | Invariant |
|---|---|
| API-1 | The service **never trusts identity or tenant information from the request body**. Authorization and RLS scoping come exclusively from `x-tenant-id`, `x-user-id`, `x-tenant-roles` injected by the gateway under mTLS. |
| API-2 | For tenant-admin routes, the middleware verifies `x-tenant-roles` contains `tenant_admin` or `tenant_owner` before the handler runs. No DB access is attempted on an unauthorized call. |
| API-3 | Mutations that require optimistic concurrency (`T-2` settings update) check `record_version` from the body against the current DB row; a mismatch returns `409 version_conflict` with no DB change. |
| API-4 | The five routes marked `†` in §5.3 (self-writes: mark read, mark-all-read, archive, register device, remove device) are exempt from `DENY_TENANT_READ_ONLY` by AuthZ Enrichment AE-54 (C-IAM-11). They change only the caller's own state, not tenant-wide configuration. |

### 5.2 Authorization rules per route

**User routes** (`U-*`): any authenticated, active member of the tenant (AuthZ Enrichment enforces active membership, AE-47). These routes operate exclusively on the caller's own data (`WHERE user_id = x-user-id`).

**Catalog route** (`A-1`): any authenticated user; no tenant-role check needed.

**Tenant-admin routes** (`T-*`): `tenant_admin` or `tenant_owner` in `x-tenant-roles`. Checked in `RequireTenantAdmin` middleware before any handler or DB access.

**Callback routes** (`CB-*`): no JWT; signature verification is the only gate. Neither callback trusts any payload field for tenant identity — the tenant is looked up from `chat_integrations.external_tenant_id`.

**Operator routes** (`O-*`): `platform_operator` in `x-tenant-roles`, re-checked by `RequireOperatorRole` middleware before any DB access. No DB-level privilege escalation.

**Internal route** (`I-1`): Istio `AuthorizationPolicy` admits only `cluster.local/ns/notification/sa/notification-jobs` and pod label `app.kubernetes.io/name: notification-jobs`. All other callers receive `403` at the mesh layer.

### 5.3 Endpoint catalogue

#### User routes

| # | Method & path | Purpose | AuthZ | Cached |
|---|---|---|---|---|
| U-1 | `GET /api/v1/notifications?unread=&category=&cursor=&limit=` | Inbox list, keyset-paginated, newest first. `limit` 1–100, default 20. SLO 100 ms p99 | active member | no |
| U-3 | `GET /api/v1/notifications/unread-count` | Unread badge; Valkey primary, SQL fallback. SLO 30 ms p99 | active member | Valkey (`notif:unread:<t>:<u>`) |
| U-4 | `POST /api/v1/notifications/:id/read` † | Mark one notification read; writes `NotificationRead` outbox row | active member | invalidates Valkey |
| U-5 | `POST /api/v1/notifications/read-all` † | Mark all unread notifications read; writes `NotificationRead` outbox row with `all_before` | active member | sets Valkey to 0 |
| U-6 | `POST /api/v1/notifications/:id/archive` † | Archive (hide from default view); no outbox write | active member | no |
| U-7 | `POST /api/v1/push-devices` † | Register FCM token; upsert by token; shared-device transfer (§5.4) | active member | no |
| U-8 | `DELETE /api/v1/push-devices/:id` † | Deactivate device; sets `deactivated_at` | active member | no |
| U-9 | `GET /api/v1/me/channels` | Per-user connection state across all channels; calls User Profile for email | active member | no |
| U-10 | `POST /api/v1/me/chat-links/:provider/relink` | Re-run matching; sets link status to `matched` | active member | no |
| U-11 | `POST /api/v1/me/chat-links/:provider/confirm` | Confirm `matched` → `confirmed`; enables C1 content | active member | no |
| U-12 | `DELETE /api/v1/me/chat-links/:provider` | Unlink (`status = 'unlinked'`); idempotent | active member | no |

#### All-user (catalog) route

| # | Method & path | Purpose | AuthZ | Cached |
|---|---|---|---|---|
| A-1 | `GET /api/v1/notification-types` | Public catalog for the preference UI; served from `notification-common` in-memory; no DB call. Locale from `Accept-Language` or tenant default | any authenticated user | no (in-process) |

#### Tenant-admin routes

| # | Method & path | Purpose | AuthZ |
|---|---|---|---|
| T-1 | `GET /api/v1/tenant/notification-settings` | Tenant allowed channels + content level; defaults if no row | tenant_admin or tenant_owner |
| T-2 | `PUT /api/v1/tenant/notification-settings` | Update settings; optimistic concurrency on `record_version`; audit-logged via Audit Log AL-5 | tenant_admin or tenant_owner |
| T-3 | `GET /api/v1/tenant/integrations` | Slack and Teams integration state | tenant_admin or tenant_owner |
| T-4 | `POST /api/v1/tenant/integrations/slack/install` | Mint `state`, redirect to Slack OAuth v2 | tenant_admin or tenant_owner |
| T-5 | `GET /integrations/slack/callback` | Validate `state`; exchange code; write token to OpenBao; insert `chat_integrations` | `state` HMAC validates identity |
| T-6 | `PUT /api/v1/tenant/integrations/slack/default-channel` | Set `default_channel_ref` on the Slack integration | tenant_admin or tenant_owner |
| T-7 | `DELETE /api/v1/tenant/integrations/slack` | Revoke token at Slack, delete OpenBao secret, cancel pending Slack deliveries | tenant_admin or tenant_owner |
| T-8 | `POST /api/v1/tenant/integrations/teams/install` | Mint `state`, redirect to Entra admin-consent URL | tenant_admin or tenant_owner |
| T-9 | `GET /integrations/teams/callback` | Validate `state`; store Entra tenant ID; insert `chat_integrations` | `state` HMAC validates identity |
| T-10 | `PUT /api/v1/tenant/integrations/teams/default-channel` | Set `default_channel_ref` on the Teams integration | tenant_admin or tenant_owner |
| T-11 | `DELETE /api/v1/tenant/integrations/teams` | Cancel pending Teams deliveries; mark integration revoked | tenant_admin or tenant_owner |
| T-12 | `GET /api/v1/tenant/users/:id/delivery-status` | Email suppression status and channel link state for one user (admin-only view; no message content) | tenant_admin or tenant_owner |

#### Provider callback routes

| # | Method & path | Purpose | Admission |
|---|---|---|---|
| CB-1 | `POST /hooks/slack/events` | Slack Events API (revocation); HMAC-SHA256 + 5-minute timestamp window | No JWT; Slack signing secret |
| CB-2 | `POST /hooks/teams/messages` | Teams Bot Framework (conversation references); JWT from Microsoft Bot Framework | No JWT; Bot Framework JWT |

#### Operator routes

| # | Method & path | Purpose | AuthZ |
|---|---|---|---|
| O-1 | `GET /api/v1/operator/tenants/:tenant_id/notifications/preview?type=&channel=&locale=` | Render template with fixture view model; no DB or provider call | platform_operator |
| O-2 | `POST /api/v1/operator/tenants/:tenant_id/deliveries/:delivery_id/resend` | Reset a `failed`/`cancelled` delivery to `pending` and write a dispatch outbox row | platform_operator |
| O-3 | `GET/DELETE /api/v1/operator/email-suppressions?address=` | Read or remove a suppression by address (single-hash DEFINER function) | platform_operator |

#### Internal route

| # | Method & path | Purpose | Admission |
|---|---|---|---|
| I-1 | `POST /internal/v1/notifications/system` | System send (`tenant.integration_broken`; in-app only); writes `notifications` row + outbox | `notification-jobs` SA only (Istio) |

### 5.4 Key endpoint specifications

---

#### (U-1) `GET /api/v1/notifications` — inbox list

**Auth:** Active tenant member. AuthZ Enrichment enforces active membership (AE-47). `x-tenant-id` and `x-user-id` are injected by the gateway; `RequireAuth` rejects a missing header.

**Query:** `unread` (bool; `true` = only `read_at IS NULL` rows), `category` (`security|billing|work|access|account|tenant`; `400 invalid_category` if unknown), `cursor` (opaque base64url `(created_at, id)` pair from the previous page; `400 invalid_cursor` if tampered), `limit` (1..100, default 20; `400 invalid_limit` outside range).

**Behaviour:** Queries `notifications` using index `idx_notif_inbox (tenant_id, user_id, created_at DESC) WHERE archived_at IS NULL`, scoped to `WHERE tenant_id = $x_tenant_id AND user_id = $x_user_id AND archived_at IS NULL`. All filter parameters are bound — never interpolated. Fetches `limit + 1` rows; if the extra row exists, it is dropped from the response and its `(created_at, id)` pair is encoded as `next_cursor`. `mandatory` is derived at response-build time from `notification-common/pkg/catalog.Lookup(type_code).Mandatory` — it is never stored in the database.

**Response:** `200 {items:[{id, type_code, category, urgency, mandatory, title, body, deep_link, collapse_count, created_at, read_at (null if unread), archived_at (null if visible)}], next_cursor?}`. **Errors:** `400 invalid_category | invalid_limit | invalid_cursor` · `401 missing_identity_headers`. Read-only: no event, no outbox write, no Valkey write.

---

#### (U-3) `GET /api/v1/notifications/unread-count` — unread badge

**Auth:** Active tenant member. `x-tenant-id` and `x-user-id` injected by the gateway. SLO: 30 ms p99.

**No query parameters. No request body.**

**Behaviour — primary path (Valkey):** reads key `notif:unread:<x-tenant-id>:<x-user-id>` from Valkey (50 ms timeout). On a hit, returns the integer value directly. The key is maintained by the router (INCR after every new notification commit), by U-4 (floor-decrement Lua after mark-read), and by U-5 (SET 0 after mark-all-read). The floor-decrement Lua script ensures the value is never negative: `if GET > 0 then DECR else SET 0 end`.

**Behaviour — fallback (SQL):** executed when the Valkey key is absent or Valkey returns an error. Runs `SELECT COUNT(*) FROM notifications WHERE tenant_id = $x_tenant_id AND user_id = $x_user_id AND read_at IS NULL` using index `idx_notif_unread`. The fallback result is **not** written back to Valkey — writing back would race with concurrent router INCR calls and could overwrite a more-recent count. Drift is corrected by the `unread-reconcile` CronJob (`*/30 * * * *` in `notification-jobs`).

**Response:** `200 {count: <non-negative integer>}`. **Errors:** `401 missing_identity_headers` · `500 internal_error` (both Valkey and Postgres unavailable). Read-only: no event, no DB write, no Valkey write on the primary path.

---

#### (U-4) `POST /api/v1/notifications/:id/read` — mark notification read †

**Auth:** Active tenant member; operates on the caller's own rows only (`WHERE user_id = $x_user_id`). Exempt from `DENY_TENANT_READ_ONLY` (AE-54, C-IAM-11). Path param `id` must be a valid UUID (`400 invalid_uuid`). No request body.

**Behaviour:** Loads the notification `FOR UPDATE` — `404 notification_not_found` if the row does not exist under RLS (which also protects against accessing another user's row). If `read_at IS NOT NULL` already, returns `204` immediately without touching the database again (idempotent). Otherwise, in one `RunInTx`: (1) `UPDATE notifications SET read_at = now()` for `(id, tenant_id, user_id)`; (2) `outbox.Enqueue(notifevents.NewNotificationRead(tenantID, userID, notifIDs=[id], allBefore=nil))` — the outbox row is relayed by the router to `notification-events` SNS, consumed by the Workflow Stream Gateway to push a real-time badge update. After commit: decrements Valkey key `notif:unread:<tenant>:<user>` using the floor-to-zero Lua script (best-effort — on Valkey error, logs and continues; drift corrected by `unread-reconcile` job).

**Response:** `204 No Content`. **Errors:** `400 invalid_uuid` · `401 missing_identity_headers` · `404 notification_not_found`. Writes: outbox `NotificationRead` · Valkey floor-decrement.

---

#### (U-5) `POST /api/v1/notifications/read-all` — mark all notifications read †

**Auth:** Active tenant member; operates on the caller's own rows only. Exempt from `DENY_TENANT_READ_ONLY` (AE-54, C-IAM-11). No request body.

**Behaviour:** In one `RunInTx`: (1) `UPDATE notifications SET read_at = now() WHERE tenant_id = $x_tenant_id AND user_id = $x_user_id AND read_at IS NULL RETURNING id` — if 0 rows updated, commits and returns `204` immediately (idempotent); (2) `outbox.Enqueue(notifevents.NewNotificationRead(tenantID, userID, notifIDs=nil, allBefore=now()))` — the `all_before` timestamp tells the Workflow Stream Gateway to clear all unread entries before that point across all the user's browser tabs and devices. After commit: sets Valkey key `notif:unread:<tenant>:<user>` to `0` with `SET` (not DECR — the update cleared all unread rows; a hard reset is correct). On Valkey error: logs and continues; drift corrected by the `unread-reconcile` job.

**Response:** `204 No Content`. **Errors:** `401 missing_identity_headers`. Writes: outbox `NotificationRead` with `all_before` · Valkey SET 0.

---

#### (U-6) `POST /api/v1/notifications/:id/archive` — archive notification †

**Auth:** Active tenant member; operates on the caller's own rows only. Exempt from `DENY_TENANT_READ_ONLY` (AE-54, C-IAM-11). Path param `id` must be a valid UUID (`400 invalid_uuid`). No request body.

**Behaviour:** `UPDATE notifications SET archived_at = now() WHERE id = $id AND tenant_id = $x_tenant_id AND user_id = $x_user_id AND archived_at IS NULL`. Zero rows updated means either the row is not found under RLS or already archived — both are `204` (idempotent). Archiving does not publish `NotificationRead` and does not change the unread count — the notification is hidden, not marked read. The unread count is unaffected until the user separately marks it read.

**Response:** `204 No Content`. **Errors:** `400 invalid_uuid` · `401 missing_identity_headers`. Read-only: no outbox write, no Valkey write.

---

#### (U-7) `POST /api/v1/push-devices` — register FCM device †

**Auth:** Active tenant member. Exempt from `DENY_TENANT_READ_ONLY` (AE-54, C-IAM-11).

**Request body:** `{platform: "android"|"ios"|"web", fcm_token: string, app_version?: string, device_label?: string}`. `platform` must be one of the three values (`400 invalid_platform`); `fcm_token` must be non-empty and ≤ 4096 chars (`400 missing_field` if absent).

**Behaviour:** Upserts on the partial unique index `uq_push_token_active (fcm_token) WHERE deactivated_at IS NULL`. On conflict: sets `tenant_id`, `user_id`, `platform`, `device_label`, `app_version`, `deactivated_at = NULL` — this single upsert covers three cases: (a) the same user re-registers the same token (updates metadata only); (b) a different user registers a previously used token (transfers ownership — the previous user's notifications can no longer reach this device); (c) a previously deactivated token is re-activated. `RETURNING id, (xmax = 0) AS inserted` distinguishes `201 Created` from `200 OK` on the same upsert path.

**Response:** `201 Created {id}` (new row) or `200 OK {id}` (updated existing). **Errors:** `400 missing_field | invalid_platform` · `401 missing_identity_headers`. No event, no outbox write, no Valkey write.

---

#### (U-8) `DELETE /api/v1/push-devices/:id` — remove FCM device †

**Auth:** Active tenant member; operates on the caller's own devices only. Exempt from `DENY_TENANT_READ_ONLY` (AE-54, C-IAM-11). Path param `id` must be a valid UUID (`400 invalid_uuid`). No request body.

**Behaviour:** `UPDATE push_devices SET deactivated_at = now() WHERE id = $id AND tenant_id = $x_tenant_id AND user_id = $x_user_id AND deactivated_at IS NULL`. Zero rows updated — either the device does not exist under RLS or is already deactivated — both return `204` (idempotent). Never hard-deletes the row; the row is retained so the dispatcher can record `last_success_at` on any in-flight delivery and so the `push-device-expiry` job has an audit trail.

**Response:** `204 No Content`. **Errors:** `400 invalid_uuid` · `401 missing_identity_headers`. No event, no outbox write, no Valkey write.

---

#### (T-2) `PUT /api/v1/tenant/notification-settings` — update notification settings

**Auth:** `tenant_admin` or `tenant_owner` (AUTH-2). Re-checked by `RequireTenantAdmin` middleware before any handler or DB access.

**Request body:** `{allowed_channels: notif_channel[], external_content_level: "standard"|"minimal"|null, record_version: int}`. `allowed_channels` must include `in_app` (`400 in_app_required`); `external_content_level` must be `"standard"`, `"minimal"`, or `null` (`400 invalid_content_level`); `record_version` is required for optimistic concurrency (`400 record_version_required` if absent). `null` for `external_content_level` returns the row to follow `residency_mode` dynamically — the router computes the effective level from the tenant summary at routing time.

**Behaviour:** Upserts with optimistic concurrency: `INSERT … ON CONFLICT (tenant_id) DO UPDATE SET … WHERE tenant_notification_settings.record_version = $record_version`. Zero rows updated means the `record_version` is stale — `409 version_conflict`. After commit, calls Audit Log AL-5 `config.tenant_setting.changed` as `notification-system` (C-IAM-12); on AL-5 failure, logs a warning and returns `200` to the caller — audit log unavailability must never block the settings change.

**Response:** `200 {allowed_channels, external_content_level (null if following residency_mode), record_version, updated_at}`. **Errors:** `400 in_app_required | invalid_content_level | record_version_required` · `403 insufficient_role` · `409 version_conflict`. Writes: DB upsert · Audit Log AL-5 (best-effort). No outbox write, no Valkey write.

---

#### (T-4) `POST /api/v1/tenant/integrations/slack/install` — initiate Slack OAuth install

**Auth:** `tenant_admin` or `tenant_owner` (AUTH-2). No request body.

**Behaviour:** Guards that no active Slack integration already exists for the tenant (`409 already_installed`). Mints a single-use HMAC-SHA256 state token: `base64url(HMAC(key=SLACK_STATE_SECRET, data=tenant_id+":"+user_id+":"+expiry_unix))`, stores it in Valkey under `slack:state:<token>` with TTL 600 s, then returns a `302` redirect to the Slack OAuth v2 authorization URL with `client_id`, `scope` (`chat:write im:write users:read users:read.email channels:read groups:read`), `redirect_uri` (`https://api.bcbpsolutions.com/integrations/slack/callback`), and `state`.

**Response:** `302 Found` with `Location` pointing to Slack. **Errors:** `403 insufficient_role` · `409 already_installed`. No DB write at this step — the integration row is written only on the callback (T-5).

---

#### (T-5) `GET /integrations/slack/callback` — Slack OAuth callback

**Auth:** No JWT — the `state` HMAC token from T-4 proves origin. The route is registered outside the `RequireAuth` group.

**Query:** `code` (Slack authorization code), `state` (the HMAC token from T-4), `error` (present when the user denied consent).

**Behaviour:** If `error` is present, redirects to the integrations page with `?slack=consent_denied`. Otherwise: (1) Looks up and DELetes `slack:state:<state>` from Valkey (`400 invalid_state` if absent — expired, forged, or already used; single-use enforced by the DEL). (2) Exchanges `code` for a bot token via `POST https://slack.com/api/oauth.v2.access` (`502 slack_oauth_failed` on any Slack API error). (3) Writes the bot token to OpenBao KV v2 at `notification/tenants/<tenant_id>/slack` (`502 openbao_unavailable` on failure — no DB write; admin retries by re-initiating T-4). (4) `INSERT INTO chat_integrations` with `external_tenant_id = slack_team_id`, `secret_path`, `state = 'active'` (`409 already_installed` on unique-constraint conflict from a concurrent install). (5) Redirects to `https://app.bcbpsolutions.com/t/<slug>/settings/integrations?slack=installed`. The user-matching background job (`users.lookupByEmail`) is run asynchronously by the **dispatcher** — not by this callback.

**Response:** `302 Found` to the integrations page. **Errors:** `400 invalid_state` · `409 already_installed` · `502 slack_oauth_failed | openbao_unavailable`. Writes: OpenBao KV · `chat_integrations` INSERT.

---

#### (CB-1) `POST /hooks/slack/events` — Slack Events API callback

**Auth:** No JWT. The route is registered outside `jwt_authn` and has its own Envoy rate limit. Identity comes from the Slack HMAC-SHA256 signature.

**Request headers:** `X-Slack-Request-Timestamp` (Unix seconds), `X-Slack-Signature` (`v0=<hex-HMAC>`).

**Behaviour:** (1) Rejects requests where `|now() − X-Slack-Request-Timestamp| > 300 s` (`400 request_too_old` — prevents replay attacks). (2) Recomputes `v0=hex(HMAC-SHA256(key=SLACK_SIGNING_SECRET, data="v0:"+timestamp+":"+raw_body))` and constant-time-compares with the header (`403 invalid_signature` on mismatch). (3) `type == "url_verification"` → returns `200 {challenge}` immediately (Slack URL-verification handshake at install time). (4) For `app_uninstalled` / `tokens_revoked`: looks up the integration by `external_tenant_id = body.team_id` — if no active row, returns `200 {}` (already revoked). Otherwise, in one `RunInTx`, marks the integration `revoked` and cancels all `pending` and `held` Slack deliveries for the tenant, then commits; deletes the OpenBao secret best-effort; calls `I-1` to send `tenant.integration_broken` to tenant admins. All other event types: returns `200 {}` (acknowledged, no action). Slack requires a `200` within 3 seconds for every event type.

**Response:** `200 {}` for all events including unhandled types. **Errors:** `400 request_too_old` · `403 invalid_signature`. Writes (on revocation): `chat_integrations` UPDATE · `notification_deliveries` UPDATE · OpenBao DELETE (best-effort) · I-1 system send.

---

#### (I-1) `POST /internal/v1/notifications/system` — system send *(mesh-only)*

**Auth:** Istio `AuthorizationPolicy` — admits only `cluster.local/ns/notification/sa/notification-jobs` with pod label `app.kubernetes.io/name: notification-jobs`. All other callers receive `403` at the mesh layer. No JWT, no `x-*` header role check at the application layer.

**Request body:** `{type_code: string, tenant_id: uuid, recipients: [{user_id: uuid}], data: {…}}`. `type_code` must exist in `notification-common/pkg/catalog` with `system_send: true` (at MVP, only `tenant.integration_broken`; `400 invalid_type_code` otherwise). `tenant_id` must be a non-nil UUID (`400 invalid_uuid`). `recipients` must be non-empty; each `user_id` must be a valid UUID. `data` carries type-specific fields used to build the in-app view model.

**Behaviour:** Sets `app.tenant_id` GUC to the body `tenant_id`. For each recipient, derives `notification_id = ids.NotificationID(uuid.NewV5(systemNamespace, type_code+":"+tenant_id), user_id, type_code)` — deterministic so retries are idempotent. Builds the in-app view model via `render.BuildInAppView(entry, data, locale)`. In one `RunInTx` per recipient: `INSERT INTO notifications … ON CONFLICT (source_event_id, user_id, type_code, created_at) DO NOTHING` (idempotent on retry), plus `outbox.Enqueue(notifevents.NewNotificationCreated(…))`. After each commit: best-effort `INCR notif:unread:<tenant>:<user>` in Valkey; on Valkey error, logs and continues — drift corrected by `unread-reconcile`.

**Response:** `202 Accepted {accepted: <count>}` where `accepted` is the number of recipients for which a row was written or already existed. **Errors:** `400 invalid_type_code | invalid_uuid` · `403` (mesh-layer). Writes: `notifications` INSERT · outbox `NotificationCreated` · Valkey INCR (best-effort).

---

#### (U-9) `GET /api/v1/me/channels` — per-user channel connection status

**Auth:** Active tenant member. `x-tenant-id` and `x-user-id` injected by the gateway. No query parameters. No request body.

**Behaviour:** Returns the caller's channel connection state across all four external channels, used by the notification preference page to show what is connected. (1) **Email**: calls `email_suppression_find(addr.Hash(user_email))` via the DEFINER function to check suppression status. The user's email address is fetched via a single-user call to User Profile `POST /api/v1/internal/users:notification-context` (C-IAM-12, NA-OQ-1 open — this admission may require a separate entry for `notification-api`); on User Profile failure, returns `503 dependency_unavailable`. If the user has no email on record (User Profile `email = null`), status is `none`. If the address hash is found in `email_suppressions`, status is `suppressed`. Otherwise, status is `verified`. (2) **Push**: queries `push_devices WHERE tenant_id = $x_tenant_id AND user_id = $x_user_id AND deactivated_at IS NULL`; returns device list (id, platform, label). (3) **Slack / Teams**: queries `chat_integrations LEFT JOIN chat_user_links` for each provider. If no active integration for the tenant, status is `not_installed`. If the integration is active but the user has no link or `status = 'unlinked'`, status is `unlinked`. If `status = 'matched'`, returns `matched`. If `status = 'confirmed'`, returns `confirmed`. If the user's Teams policy blocks installation, status is `unavailable`.

**Response:** `200 {email: {status: "verified"|"suppressed"|"none"}, push: {devices: [{id, platform, label}]}, slack: {status: "confirmed"|"matched"|"unlinked"|"unavailable"|"not_installed"}, teams: {status: "confirmed"|"matched"|"unlinked"|"unavailable"|"not_installed"}}`. **Errors:** `401 missing_identity_headers` · `503 dependency_unavailable` (User Profile unreachable). Read-only: no DB write, no Valkey write, no outbox write.

---

#### (U-10) `POST /api/v1/me/chat-links/:provider/relink` — re-run user matching

**Auth:** Active tenant member. Path param `provider` must be `slack` or `teams` (`400 invalid_provider`). No request body.

**Behaviour:** Checks the tenant has an active integration for the provider (`409 integration_not_installed` if not). Upserts `chat_user_links` to `status = 'matched'` for `(integration_id, user_id)`. The actual email-to-external-account lookup is run asynchronously by the dispatcher; this route only marks the link as needing a re-match.

**Response:** `202 Accepted`. **Errors:** `400 invalid_provider` · `401 missing_identity_headers` · `409 integration_not_installed`. Writes: `chat_user_links` UPSERT `status = 'matched'`.

---

#### (U-11) `POST /api/v1/me/chat-links/:provider/confirm` — confirm matched chat link

**Auth:** Active tenant member. Path param `provider` must be `slack` or `teams` (`400 invalid_provider`). No request body.

**Behaviour:** Loads `chat_user_links` for `(integration_id, user_id)` where the integration is active for the caller's tenant. If no row exists or `status != 'matched'`, returns `409 link_not_matched`. Otherwise updates `status = 'confirmed'`. A `confirmed` link unlocks C1 content (tender titles on unrestricted tenders) for Slack and Teams delivery — this is the user explicitly acknowledging that the platform-side match to their Slack/Teams account is correct.

**Response:** `200 OK`. **Errors:** `400 invalid_provider` · `401 missing_identity_headers` · `409 link_not_matched`. Writes: `chat_user_links` UPDATE `status = 'confirmed'`.

---

#### (U-12) `DELETE /api/v1/me/chat-links/:provider` — unlink chat account

**Auth:** Active tenant member. Path param `provider` must be `slack` or `teams` (`400 invalid_provider`). No request body. Idempotent.

**Behaviour:** Updates `chat_user_links` to `status = 'unlinked'` for `(integration_id, user_id)` where the integration is active for the caller's tenant. Zero rows updated (no link, or already unlinked) returns `204` (idempotent). An unlinked user no longer receives Slack or Teams delivery; existing pending deliveries are not cancelled (they were already dispatched or will be skipped by the dispatcher on status check).

**Response:** `204 No Content`. **Errors:** `400 invalid_provider` · `401 missing_identity_headers`. Writes: `chat_user_links` UPDATE `status = 'unlinked'`.

---

#### (A-1) `GET /api/v1/notification-types` — notification-type catalog

**Auth:** Any authenticated user. No tenant-role check needed. No query parameters.

**Behaviour:** Calls `catalog.PublicCatalog(locale)` from `notification-common/pkg/catalog` — a pure in-process, in-memory function. No database call, no Valkey call. Locale is determined from the `Accept-Language` request header; falls back to the tenant's `default_locale` from the tenant context, then to `en`. Returns all 65 user-facing catalog types (excludes `tenant.created` and `tenant.integration_broken` which are internal). The 65 include 16 Tender types with `Status = "awaiting_source"` — they appear in the catalog response with that status so the preference UI can display them, but no source event publishes them yet (Tender phase 1). The catalog is embedded in the binary at build time; it changes only on a new `notification-common` release.

**Response:** `200 [{code, category, urgency, mandatory, default_channels: [], label, description}]`. **Errors:** `401 missing_identity_headers`. Read-only: in-process only, no event, no DB, no Valkey write.

---

#### (T-1) `GET /api/v1/tenant/notification-settings` — read notification settings

**Auth:** `tenant_admin` or `tenant_owner` (AUTH-2).

**Behaviour:** Reads `tenant_notification_settings WHERE tenant_id = $x_tenant_id`. If no row exists (the tenant has never changed settings), returns the defaults: `allowed_channels = {email, in_app, push, slack, teams}`, `external_content_level = null` (follows `residency_mode`). The effective `external_content_level` when `null` is computed by the router from the tenant's `residency_mode`; the API returns `null` as-is so the frontend can distinguish "explicitly set" from "following mode".

**Response:** `200 {allowed_channels: [], external_content_level: "standard"|"minimal"|null, record_version: int, updated_at}`. **Errors:** `403 insufficient_role`. Read-only: no event, no DB write, no Valkey write.

---

#### (T-3) `GET /api/v1/tenant/integrations` — list integration state

**Auth:** `tenant_admin` or `tenant_owner` (AUTH-2).

**Behaviour:** Queries `chat_integrations WHERE tenant_id = $x_tenant_id` for both providers (`slack` and `teams`). Returns one entry per provider. If no row exists for a provider, returns `state: "not_installed"`. If a row exists with `state = 'revoked'`, returns that state plus `revoked_at`. Used by the Integrations page to show current connection status and the installed-by admin.

**Response:** `200 {slack: {state: "active"|"revoked"|"not_installed", installed_by?, installed_at?, revoked_at?, default_channel_ref?}, teams: {state: "active"|"revoked"|"not_installed", ...}}`. **Errors:** `403 insufficient_role`. Read-only: no event, no DB write, no Valkey write.

---

#### (T-6) `PUT /api/v1/tenant/integrations/slack/default-channel` — set Slack default channel

**Auth:** `tenant_admin` or `tenant_owner` (AUTH-2).

**Request body:** `{channel_ref: string}`. `channel_ref` is the Slack channel ID or name used for tenant-level announcement posts.

**Behaviour:** `UPDATE chat_integrations SET default_channel_ref = $channel_ref WHERE tenant_id = $x_tenant_id AND provider = 'slack' AND state = 'active'`. Zero rows updated means no active Slack integration (`409 integration_not_installed`).

**Response:** `200 OK`. **Errors:** `400 missing_field` (channel_ref absent) · `403 insufficient_role` · `409 integration_not_installed`. No event, no outbox write, no Valkey write.

---

#### (T-7) `DELETE /api/v1/tenant/integrations/slack` — uninstall Slack

**Auth:** `tenant_admin` or `tenant_owner` (AUTH-2). No request body.

**Behaviour:** (1) Fetches the bot token path from `chat_integrations` (`409 integration_not_installed` if no active row). (2) Calls `POST https://slack.com/api/auth.revoke` with the bot token from OpenBao — log but do not fail if Slack returns an error (workspace may already have uninstalled the app). (3) Deletes the OpenBao secret at `notification/tenants/<tenant_id>/slack` — best-effort; log on failure. (4) In one `RunInTx`: marks `chat_integrations` as `state = 'revoked', revoked_at = now()`; calls `store.CancelPendingForIntegration(ctx, tx, integrationID)` (ST-5) to cancel all `pending`, `held`, and retryable `failed` Slack/Teams deliveries for this integration via `idx_delivery_chat_target`; updates all active Slack user links to `status = 'unlinked'`. (5) Calls `I-1` to send `tenant.integration_broken` (in-app) to tenant admins.

**Response:** `204 No Content`. **Errors:** `403 insufficient_role` · `409 integration_not_installed`. Writes: `chat_integrations` UPDATE · `notification_deliveries` UPDATE · `chat_user_links` UPDATE · OpenBao DELETE (best-effort) · I-1 system send.

---

#### (T-8) `POST /api/v1/tenant/integrations/teams/install` — initiate Teams admin consent

**Auth:** `tenant_admin` or `tenant_owner` (AUTH-2). No request body.

**Behaviour:** Guards that no active Teams integration already exists (`409 already_installed`). Mints a single-use HMAC-SHA256 state token using the same mechanism as T-4 (Slack): `base64url(HMAC(key=SLACK_STATE_SECRET, data=tenant_id+":"+user_id+":"+expiry_unix))`, stores it in Valkey under `teams:state:<token>` with TTL 600 s. Returns a `302` redirect to the Microsoft Entra admin-consent URL: `https://login.microsoftonline.com/common/adminconsent?client_id=<TEAMS_BOT_APP_ID>&redirect_uri=https://api.bcbpsolutions.com/integrations/teams/callback&state=<token>`. The admin must have permissions to grant consent for the whole Entra tenant.

**Response:** `302 Found` to the Entra admin-consent page. **Errors:** `403 insufficient_role` · `409 already_installed`. No DB write at this step — the integration row is written only on T-9 callback.

---

#### (T-9) `GET /integrations/teams/callback` — Teams admin-consent callback

**Auth:** No JWT — `state` HMAC token from T-8 proves origin. Registered outside `RequireAuth`.

**Query:** `tenant` (the customer's Entra tenant ID), `state` (the HMAC token from T-8), `admin_consent` (`True` if consent was granted; absent or `False` if denied).

**Behaviour:** (1) Validates `state` from Valkey (`400 invalid_state` if absent; single-use DEL regardless of consent outcome — prevents replay even on denial). (2) If `admin_consent != "True"` (absent or `"False"`): redirects to `https://app.bcbpsolutions.com/t/<slug>/settings/integrations?teams=consent_denied`. The frontend displays a dismissible error banner: "Microsoft Teams admin consent was denied. Please contact your Microsoft 365 administrator and try again." No DB write occurs. (Resolved NA-OQ-5.) (3) `INSERT INTO chat_integrations (id, tenant_id, provider, external_tenant_id, state='active', installed_by, installed_at)` using the Entra tenant ID from the `tenant` query param — `409 already_installed` on unique constraint. (4) Redirects to `https://app.bcbpsolutions.com/t/<slug>/settings/integrations?teams=installed`. Per-user app installation (via Microsoft Graph `POST /users/{id}/teamwork/installedApps`) is run asynchronously by the **dispatcher** — not by this callback.

**Response:** `302 Found` to integrations page. **Errors:** `400 invalid_state` · `409 already_installed`. Writes: `chat_integrations` INSERT.

---

#### (T-10) `PUT /api/v1/tenant/integrations/teams/default-channel` — set Teams default channel

**Auth:** `tenant_admin` or `tenant_owner` (AUTH-2).

**Request body:** `{channel_ref: string}`. Stores the Teams channel reference (conversation ID or reference) for tenant-level posts.

**Behaviour:** Same pattern as T-6 (Slack): `UPDATE chat_integrations SET default_channel_ref = $channel_ref WHERE tenant_id = $x_tenant_id AND provider = 'teams' AND state = 'active'`. Zero rows updated → `409 integration_not_installed`.

**Response:** `200 OK`. **Errors:** `400 missing_field` · `403 insufficient_role` · `409 integration_not_installed`. No event, no outbox write, no Valkey write.

---

#### (T-11) `DELETE /api/v1/tenant/integrations/teams` — uninstall Teams

**Auth:** `tenant_admin` or `tenant_owner` (AUTH-2). No request body.

**Behaviour:** Same pattern as T-7 (Slack uninstall), adapted for Teams: (1) Checks active Teams integration exists (`409 integration_not_installed` if not). (2) Microsoft Graph bot uninstallation (`DELETE /users/{id}/teamwork/installedApps/{id}`) is handled asynchronously by the **dispatcher** — not by this handler. (3) In one `RunInTx`: marks `chat_integrations` as `state = 'revoked', revoked_at = now()`; cancels all `pending` and `held` Teams deliveries; sets all active Teams user links to `status = 'unlinked'`. (4) Calls `I-1` to send `tenant.integration_broken` to tenant admins.

**Response:** `204 No Content`. **Errors:** `403 insufficient_role` · `409 integration_not_installed`. Writes: `chat_integrations` UPDATE · `notification_deliveries` UPDATE · `chat_user_links` UPDATE · I-1 system send.

---

#### (T-12) `GET /api/v1/tenant/users/:id/delivery-status` — admin delivery status view

**Auth:** `tenant_admin` or `tenant_owner` (AUTH-2). Path param `id` is the user UUID (`400 invalid_uuid` if malformed). No request body.

**Behaviour:** Returns whether a specific user's delivery channels are healthy. No message content is returned. (1) **Email**: calls `email_suppression_find(hash)` to check suppression status; queries User Profile for the user's email (same `users:notification-context` call as U-9). (2) **Push**: counts `push_devices WHERE user_id = $id AND tenant_id = $x_tenant_id AND deactivated_at IS NULL`. (3) **Slack / Teams**: queries `chat_integrations JOIN chat_user_links` per provider. The `:id` user must belong to the caller's tenant — enforced by RLS on `push_devices` and `chat_user_links`, and by the single-hash DEFINER functions for `email_suppressions` (which cannot enumerate).

**Response:** `200 {user_id, email: {status: "ok"|"suppressed"|"none"}, push: {active_device_count: int}, slack: {status: "confirmed"|"matched"|"unlinked"|"unavailable"|"not_installed"}, teams: {status: "confirmed"|"matched"|"unlinked"|"unavailable"|"not_installed"}}`. **Errors:** `400 invalid_uuid` · `403 insufficient_role`. Read-only: no event, no DB write, no Valkey write.

---

#### (CB-2) `POST /hooks/teams/messages` — Teams Bot Framework callback

**Auth:** No JWT. The route is registered outside `jwt_authn`. Identity is validated by the Teams Bot Framework JWT standard.

**Request headers:** `Authorization: Bearer <token>` — a Bot Framework JWT from Microsoft.

**Behaviour:** (1) Fetches Microsoft's OpenID Connect metadata from `https://login.botframework.com/v1/.well-known/openid-configuration` (cached in-process for 1 hour) and validates the JWT: signature against JWKS, `aud = TEAMS_BOT_APP_ID`, `iss = https://api.botframework.com`; returns `401 invalid_token` on failure. (2) Parses the Bot Framework activity from the request body. For `conversationUpdate` activities (sent by Teams when the bot is installed for a user): extracts the full `ConversationReference` from the activity and upserts `chat_user_links.conversation_ref` for the matched user. The stored JSON structure is defined in §4.3.5 (resolved NA-OQ-2). The dispatcher uses `serviceUrl`, `bot.id`, `conversation.id`, and `channelId` from this blob to send proactive messages via the Bot Framework REST API. (3) Activity types `invoke` and `message` from users are not handled at MVP (the bot has no conversational commands); returns `200 {}` for all activity types. Teams requires a `200` response within 5 seconds.

**Response:** `200 {}` for all activity types. **Errors:** `401 invalid_token` (JWT validation failed). Writes (on `conversationUpdate`): `chat_user_links` UPDATE `conversation_ref`.

---

#### (O-1) `GET /api/v1/operator/tenants/:tenant_id/notifications/preview` — template preview

**Auth:** `platform_operator` (AUTH-3, AUTH-6). Re-checked by `RequireOperatorRole` before any handler. Path param `tenant_id` scopes the preview (uses tenant slug for the deep-link builder).

**Query:** `type` (notification type code, e.g. `work.task_assigned`; `400 invalid_type_code` if not in catalog), `channel` (`email`|`push`|`slack`|`teams`|`in_app`; `400 invalid_channel`), `locale` (`en`|`ar`; `400 invalid_locale`).

**Behaviour:** Calls `render.Renderer.RenderSample(typeCode, channel, locale)` from `notification-common/pkg/render` with fixture view-model data defined per type. No database call, no provider call, no Valkey. The rendered output depends entirely on `notification-common` templates; this endpoint is the operator's way to verify rendering before a release.

**Response:** `200 {type_code, channel, locale, rendered: {subject?, body, html?}}` — `subject` and `html` present for email only. **Errors:** `400 invalid_type_code | invalid_channel | invalid_locale` · `403 insufficient_role`. Read-only: no event, no DB write, no Valkey write.

---

#### (O-2) `POST /api/v1/operator/tenants/:tenant_id/deliveries/:delivery_id/resend` — resend delivery

**Auth:** `platform_operator` (AUTH-3, AUTH-6). Path params `tenant_id` and `delivery_id` must be valid UUIDs (`400 invalid_uuid`).

**Behaviour:** Loads `notification_deliveries WHERE id = $delivery_id AND tenant_id = $tenant_id`. `404 delivery_not_found` if absent. `409 delivery_not_resendable` if `status NOT IN ('failed', 'cancelled')` — only terminal or cancelled deliveries may be resent; in-flight (`pending`, `held`) or successful (`sent`, `delivered`) deliveries are not resendable. In one `RunInTx`: (1) calls `store.SetDeliveryStatus(ctx, tx, id, createdAt, from=['failed','cancelled'], to='pending', fields={AttemptCount:0, LastErrorCode:""})` (ST-1) — returns false and aborts if no row matched (concurrent state change); (2) calls `store.EnqueueDispatch(ctx, tx, delivery)` (ST-2) to write the dispatch outbox row (`EmailDeliveryRequested` / `PushDeliveryRequested` / etc.). The router's outbox relay picks up the row and re-enqueues the delivery in the channel queue.

**Response:** `202 Accepted`. **Errors:** `400 invalid_uuid` · `403 insufficient_role` · `404 delivery_not_found` · `409 delivery_not_resendable`. Writes: `notification_deliveries` UPDATE · outbox dispatch event.

---

#### (O-3) `GET /api/v1/operator/email-suppressions` and `DELETE /api/v1/operator/email-suppressions` — read or remove suppression

**Auth:** `platform_operator` (AUTH-3, AUTH-6).

**Query (GET and DELETE):** `address` (required — the plaintext email address to look up or remove; `400 missing_field` if absent).

**Behaviour (GET):** Computes `address_hash = addr.Hash(normalize(address))` using `notification-common/pkg/addr.Hasher` with `ADDR_HMAC_KEY`. Calls `email_suppression_find(address_hash)`. Returns suppression status and reason. The plaintext address never reaches the database layer.

**Behaviour (DELETE):** Computes the same hash. First calls `email_suppression_find(address_hash)` to capture the suppression reason (required for the AL-5 audit payload), then calls `email_suppression_remove(address_hash)` in the same `RunInTx` — no-op if the address is not suppressed. Also removes the address from the SES account-level suppression list via the SES v2 SDK (`DeleteSuppressedDestination`) — log but do not fail if SES returns an error (the DB row is the authoritative record). After a successful commit and only when a suppression row was actually found: posts a best-effort AL-5 entry (`email.suppression_removed`, tier `security_3y`) to `AUDIT_LOG_BASE_URL/api/v1/internal/audit-entries` using the `notification-system` caller role and an idempotency key derived from `(actor_id, address_hash, 1-minute bucket)`; audit failure is logged at WARN and does not affect the 204 response. The actor is the authenticated platform operator's `x-user-id`. Increments `notification_api_suppression_removes_total` on the same success path. No AL-5 write for idempotent no-op removes (address not suppressed).

**Response (GET):** `200 {suppressed: true|false, reason: "hard_bounce"|"complaint"|"operator"|null, created_at: null when not suppressed}`. **Response (DELETE):** `204 No Content` (idempotent — removing a non-suppressed address is a no-op). **Errors:** `400 missing_field` · `403 insufficient_role`. Writes (DELETE only): `email_suppression_remove` DEFINER · SES account list (best-effort).

### 5.5 Status codes

The complete error taxonomy is in §17. Summary:

| HTTP | Codes most likely per route group |
|---|---|
| 400 | `missing_field`, `invalid_uuid`, `invalid_limit`, `invalid_cursor`, `invalid_channel`, `in_app_required`, `record_version_required`, `invalid_state`, `invalid_provider` |
| 403 | `insufficient_role`, `invalid_signature` (CB) |
| 404 | `notification_not_found`, `delivery_not_found`, `integration_not_found` |
| 409 | `version_conflict`, `already_installed`, `integration_not_installed`, `delivery_not_resendable`, `link_not_matched` |
| 415 | `unsupported_media_type` |
| 502 | `slack_oauth_failed`, `openbao_unavailable` |
| 500 | `internal_error` |

---

## 6. Caching Design

Valkey (AWS ElastiCache) via `go-redis/v9`. The API uses Valkey for a single purpose: **the unread notification count per user per tenant**. No other API-side data is cached in Valkey.

### 6.1 Keys, values, TTLs

| Key | Value | TTL | Set by | Invalidated by |
|---|---|---|---|---|
| `notif:unread:<tenant_id>:<user_id>` | String (integer) | No expiry (persistent) | `notification-router` after commit of a new notification; API after mark-all-read (SET 0); system send after I-1 commit (INCR) | `DEL` on GDPR user delete (via system send); `DEL` on tenant purge |

**No other Valkey keys are managed by this service.** The router manages the read-through caches for recipients and preferences (`notif:prefs:*`, `notif:tenant:*`) — the API never reads those keys.

### 6.2 Unread count algorithm

```
key := "notif:unread:<tenant>:<user>"

// Read (U-3)
val, err := valkey.GET(key)
if err == redis.Nil or err != nil:
    // fallback: SQL count
    count = pg.QueryRow("SELECT COUNT(*) FROM notifications WHERE tenant_id=$1 AND user_id=$2 AND read_at IS NULL")
    return count
return int(val)

// Decrement after mark-read (U-4) — Lua, atomic, floor 0
EVAL """
  local k = KEYS[1]
  local cur = redis.call('GET', k)
  if cur and tonumber(cur) > 0 then
    return redis.call('DECR', k)
  end
  redis.call('SET', k, '0')
  return 0
""" 1 key

// Set to zero after mark-all-read (U-5)
valkey.SET(key, "0")

// Increment after system send (I-1) — after DB commit
valkey.INCR(key)
```

### 6.3 Invalidation

| Trigger | Action |
|---|---|
| User deleted (§15.2) — cascade across all tenants | `DEL notif:unread:<tenant>:<user>` for all tenant_ids the user belonged to |
| Tenant purged (`TenantMembershipsPurged` handled by router) | The router's purge handler deletes all notification rows; the `unread-reconcile` job resets counts |
| Valkey miss on read (U-3) | Fall through to SQL — count is not written back |

### 6.4 Cache failure mode

Valkey unavailable → U-3 falls through to SQL (degraded latency, not an outage). `/readyz` reports cache degraded; pod stays in service. Valkey `Decrement` and `SET` failures on U-4/U-5 are **logged and ignored** — count drift is reconciled by the `unread-reconcile` job (`*/30 * * * *`). Dial timeout: 100 ms; read/write timeout: 50 ms (hardcoded in `valkey.New`; no env var).

### 6.5 Cache invariants

| # | Invariant |
|---|---|
| CACHE-1 | All Valkey keys are tenant-scoped (`notif:unread:<tenant>:<user>`). No cross-tenant data sharing. |
| CACHE-2 | The Valkey count is advisory. The source of truth is `SELECT COUNT(*) … WHERE read_at IS NULL` in Postgres. A cache miss or Valkey outage produces correct results at degraded latency. |
| CACHE-3 | The floor-to-zero Lua decrement ensures the count never goes negative regardless of concurrent reads and writes. |
| CACHE-4 | The count is never written back to Valkey on a SQL fallback read (U-3). Writing back would race with router increments. |

---

## 7. Event Architecture

### 7.1 Inbound — SQS consumers

**None.** The notification-api service has no SQS consumer. All domain event consumption is handled by `notification-router`.

### 7.2 Serialization format

**JSON** (same rationale as IAM services). The service writes outbox rows as JSON CloudEvents envelopes via `platform-events/v2`'s `outbox.Enqueue`. The router's outbox relay publishes them to SNS.

### 7.3 Outbound — events written to `outbox_events`

The API never publishes to SNS directly. It writes outbox rows with `INSERT` on `outbox_events`; the **router's outbox relay** (`platform-events/v2` outbox runner) publishes them.

| Event | Trigger | Outbox topic | Payload |
|---|---|---|---|
| `NotificationRead` | U-4 mark-read, U-5 mark-all-read | `notification-events` | `{ tenant_id, user_id, notification_ids[]? , all_before? }` |
| `NotificationCreated` | I-1 system send | `notification-events` | `{ notification_id, tenant_id, user_id, type_code, urgency, title, deep_link, created_at, collapse_count }` |

Both events are consumed by the Workflow Stream Gateway (via `notification-workflow-q`) to push real-time badge and read-state updates to the user's browser (HLD §10.2, C-WF-2).

**Envelope `source`**: always `notification-svc` (required by the Stream Gateway, HLD §10.2).

**`user_id` required**: both events must carry a valid, lowercase canonical UUID for `user_id`. An event without it would be refused and dead-lettered by the Workflow-Events Consumer (HLD §10.2).

### 7.4 Event invariants

| # | Invariant |
|---|---|
| EVT-1 | Outbox rows are written **in the same `RunInTx`** as the DB mutation (mark-read write, system-send insert). An event exists if and only if the state change committed. |
| EVT-2 | The API has `INSERT` only on `outbox_events`. It never reads, updates, or deletes outbox rows. The router relay owns the full publish lifecycle. |
| EVT-3 | `NotificationRead` with `all_before` is published only once per mark-all-read call. The browser badge handler uses it to clear all unread entries before `all_before` timestamp. |

---

## 8. Key Request Flows

### 8.1 Mark notification read

```mermaid
sequenceDiagram
    participant Browser
    participant API as notification-api
    participant DB as RDS notification
    participant Valkey
    participant Outbox as outbox_events (router relay)
    participant WEC as Workflow-Events Consumer

    Browser->>API: POST /api/v1/notifications/:id/read (x-user-id, x-tenant-id)
    API->>DB: SELECT … FOR UPDATE (notification row)
    alt already read
        API-->>Browser: 204 (idempotent)
    else not yet read
        API->>DB: BEGIN RunInTx
        API->>DB: UPDATE notifications SET read_at = now()
        API->>DB: INSERT outbox_events (NotificationRead envelope)
        API->>DB: COMMIT
        API->>Valkey: EVAL floor-decrement Lua
        API-->>Browser: 204
        Note over Outbox,WEC: router outbox relay (async)
        Outbox->>WEC: NotificationRead on notification-events SNS
        WEC->>Browser: SSE badge update
    end
```

### 8.2 Tenant admin updates notification settings

```mermaid
sequenceDiagram
    participant Admin
    participant API as notification-api
    participant DB as RDS notification
    participant AL as Audit Log AL-5

    Admin->>API: PUT /api/v1/tenant/notification-settings (record_version: N)
    API->>DB: BEGIN RunInTx
    API->>DB: INSERT … ON CONFLICT DO UPDATE WHERE record_version = N
    alt record_version mismatch (0 rows updated)
        API-->>Admin: 409 version_conflict
    else update applied
        API->>DB: COMMIT
        API->>AL: POST /api/v1/internal/audit-log (config.tenant_setting.changed) — best-effort
        API-->>Admin: 200 { allowed_channels, external_content_level, record_version: N+1 }
    end
```

### 8.3 Tenant admin installs Slack

```mermaid
sequenceDiagram
    participant Admin
    participant API as notification-api
    participant Valkey
    participant Slack
    participant OpenBao
    participant DB as RDS notification

    Admin->>API: POST /api/v1/tenant/integrations/slack/install
    API->>Valkey: SET slack:state:<hash> (TTL 600 s)
    API-->>Admin: 302 → Slack OAuth URL

    Admin->>Slack: OAuth consent
    Slack-->>Admin: 302 → GET /integrations/slack/callback?code=…&state=…

    Admin->>API: GET /integrations/slack/callback
    API->>Valkey: GET + DEL slack:state:<hash> (single-use)
    API->>Slack: POST oauth.v2.access (code exchange)
    Slack-->>API: { bot_token, team_id }
    API->>OpenBao: KV write notification/tenants/<id>/slack
    API->>DB: INSERT chat_integrations
    API-->>Admin: 302 → integrations page
```

### 8.4 Slack revocation callback

```mermaid
sequenceDiagram
    participant Slack
    participant API as notification-api
    participant DB as RDS notification
    participant OpenBao

    Slack->>API: POST /hooks/slack/events (app_uninstalled)
    API->>API: Verify HMAC-SHA256 + timestamp window
    API->>DB: SELECT chat_integrations WHERE external_tenant_id = $slack_team_id
    API->>DB: BEGIN RunInTx
    API->>DB: UPDATE chat_integrations SET state='revoked', revoked_at=now()
    API->>DB: UPDATE notification_deliveries SET status='cancelled' WHERE channel='slack' AND status IN ('pending','held')
    API->>DB: COMMIT
    API->>OpenBao: DELETE notification/tenants/<id>/slack (best-effort)
    API->>API: Trigger I-1 system send tenant.integration_broken (to notification-jobs via outbox)
    API-->>Slack: 200 {}
```

---

## 9. Concurrency, Consistency, and Failure Handling

### 9.1 Optimistic concurrency

| Endpoint | Mechanism |
|---|---|
| T-2 (settings update) | `WHERE record_version = $n` in the upsert; 0 rows → `409 version_conflict` |
| U-4 (mark-read) | `SELECT … FOR UPDATE` before update; second concurrent mark-read on the same ID hits the already-set `read_at` and returns `204` immediately |

No endpoint in the API uses `SELECT FOR UPDATE SKIP LOCKED` — that is the dispatcher's pattern for delivery claiming.

### 9.2 Idempotency strategy

| Operation | Guard |
|---|---|
| Mark read (U-4) | If `read_at IS NOT NULL`, return `204` immediately. The outbox row is not written again. |
| Mark all read (U-5) | `UPDATE WHERE read_at IS NULL RETURNING id` — only unread rows are touched; re-call with no unread rows is a safe no-op. |
| Archive (U-6) | `WHERE archived_at IS NULL` — a re-archive is a no-op returning `204`. |
| Push device register (U-7) | `ON CONFLICT (fcm_token) WHERE deactivated_at IS NULL DO UPDATE` — registration is idempotent. |
| Slack install callback (T-5) | `INSERT chat_integrations ON CONFLICT → 409 already_installed`. State token is single-use (Valkey DEL). |
| System send (I-1) | Notification ID is `ids.NotificationID(synthesized_event_id, user_id, type_code)` — idempotent if the same system-send is retried. |

### 9.3 Failure scenarios

| Scenario | Behavior |
|---|---|
| **Valkey down during mark-read** | DB write and outbox enqueue still commit. Valkey decrement is best-effort; count drifts until `unread-reconcile` job. |
| **Audit Log AL-5 unreachable after settings update** | Settings update already committed. Audit log call is best-effort (logged, not retried, not surfaced to caller). |
| **OpenBao write fails during Slack install** | Handler returns `502 openbao_unavailable`. No `chat_integrations` row is inserted. Admin can retry. |
| **Slack `oauth.v2.access` fails** | Handler returns `502 slack_oauth_failed`. No DB write. Retry by re-initiating install. |
| **DB transaction fails mid-way (mark-read)** | `RunInTx` rolls back atomically; no outbox row exists; Valkey is not decremented. No partial state. |
| **System send fails (DB)** | `RunInTx` rolls back; `notification-jobs` retries the call. `notification_id` derivation is deterministic so a retry is idempotent. |

### 9.4 Consistency guarantees

| Guarantee | How |
|---|---|
| **Outbox atomicity** | Outbox rows are written in the same `RunInTx` as the DB mutation. An event exists iff the state change committed. |
| **RLS isolation** | Every transaction sets `app.tenant_id` from the gateway header before any query. Cross-tenant reads/writes are impossible. |
| **Unread count eventual consistency** | The authoritative count is in Postgres. Valkey is advisory. The `unread-reconcile` job (`*/30 * * * *`) closes any drift. |

### 9.5 Operational invariants

| # | Invariant |
|---|---|
| OI-1 | The API never produces an SNS or SQS message directly. All asynchronous signals go through `outbox_events` and are relayed by the router. |
| OI-2 | The API never reads `outbox_events` or `processed_events`. These are write-only surfaces for the API. |
| OI-3 | The `notification_api` DB role has no `BYPASSRLS`. Every query is RLS-enforced. |

---

## 10. Security

### 10.1 Tenant isolation — three layers

| Layer | Mechanism |
|---|---|
| **L1 — Network** | Istio `PeerAuthentication STRICT`; mTLS between all pods. `notification-api` only accepts connections from the `gateway` namespace (Envoy) for public routes, and from `notification` namespace SA `notification-jobs` for `I-1`. |
| **L2 — Gateway** | Envoy `jwt_authn` validates the Keycloak JWT; `ext_authz` calls AuthZ Enrichment; both inject `x-*` headers. Provider callback paths are routed without `jwt_authn` but have their own Envoy rate limit. |
| **L3 — Application (RLS)** | Every transaction sets `app.tenant_id` from `x-tenant-id`. `rls_check_tenant()` (`FORCE ROW LEVEL SECURITY`) denies any mismatched row access. The application role has no `BYPASSRLS`. |

### 10.2 Network isolation

```
NetworkPolicy (ingress):
  - from: { namespaceSelector: { name: gateway } }     # Envoy → public routes
  - from: { namespaceSelector: { name: notification },  # notification-jobs → I-1
             podSelector: { app.kubernetes.io/name: notification-jobs } }

Istio AuthorizationPolicy:
  - source principal: cluster.local/ns/gateway/sa/envoy
    paths: [/api/v1/*, /hooks/*, /integrations/*]
  - source principal: cluster.local/ns/notification/sa/notification-jobs
    pod label: notification-jobs
    paths: [/internal/v1/notifications/system]
```

Egress from `notification-api` pods only:
- Slack OAuth endpoints (`slack.com`) — through NAT allowlist.
- Microsoft OpenID metadata (`login.botframework.com`) — through NAT allowlist.
- OpenBao (write Slack token; delete on uninstall).
- Audit Log AL-5 (intra-mesh, no egress).
- User Profile `users:notification-context` (intra-mesh, for U-9 channel status).

### 10.3 Input validation

| Field | Validation |
|---|---|
| `limit` (U-1) | 1–100; `400 invalid_limit` |
| `cursor` (U-1) | Base64url-decoded `(timestamptz, uuid)`; `400 invalid_cursor` on tamper |
| `category` (U-1) | One of `security/billing/work/access/account/tenant`; `400 invalid_category` |
| `platform` (U-7) | `{android, ios, web}`; `400 invalid_platform` |
| `fcm_token` (U-7) | Non-empty, ≤ 4096 chars; `400 missing_field` |
| `provider` (U-10..U-12, T-6..T-11) | `{slack, teams}`; `400 invalid_provider` |
| `type_code` (I-1) | Must exist in `notification-common` catalog with `system_send: true`; `400 invalid_type_code` |
| `tenant_id` (I-1) | Valid UUID; `400 invalid_uuid` |
| `allowed_channels` (T-2) | Must include `in_app`; `400 in_app_required` |
| `external_content_level` (T-2) | `null`, `standard`, or `minimal`; `400 invalid_content_level` |
| Slack `state` (T-5, CB-1) | HMAC-SHA256 verified; `400 invalid_state` or `403 invalid_signature` |
| Teams JWT (CB-2) | Bot Framework JWT; `401 invalid_token` |
| Request bodies | Capped at 1 MB by Gin |

All UUIDs in path parameters are validated as valid v4/v7 before hitting the DB.

### 10.4 Authorization rules

Detailed in §5.2. Summary of invariants:

| # | Invariant |
|---|---|
| AUTH-1 | User routes (`U-*`) operate exclusively on `WHERE user_id = x-user-id`. A caller cannot read or modify another user's inbox or devices. |
| AUTH-2 | Tenant-admin routes check `tenant_admin OR tenant_owner` from `x-tenant-roles` before any handler or DB access. |
| AUTH-3 | The `platform_operator` role is re-checked in the handler (`RequireOperatorRole`) before any DB access. The DB role is `notification_api` — no DB-level privilege escalation. |
| AUTH-4 | Callback routes trust no payload field for tenant identity. Tenant is always looked up from `chat_integrations.external_tenant_id` (Slack `team_id` / Entra tenant ID). |
| AUTH-5 | The system-send route (`I-1`) is admitted only by the Istio `AuthorizationPolicy` for `notification-jobs` SA. No `x-*` header role check is performed — mesh admission is the gate. |

---

## 11. Observability

Same stack as IAM §12: OTel Go SDK, Tempo, Prometheus, Loki, Grafana Alerting / OnCall.

### 11.1 SLOs (HLD §3.4)

| SLO | Target | Metric |
|---|---|---|
| Inbox list `GET /api/v1/notifications` | 100 ms p99 | `platform_http_request_duration_seconds{path="/api/v1/notifications"}` |
| Unread count `GET /api/v1/notifications/unread-count` | 30 ms p99 | `platform_http_request_duration_seconds{path="/api/v1/notifications/unread-count"}` |
| Availability (inbox API) | 99.9 % monthly | `1 − platform_http_requests_total{status=~"5.."} / platform_http_requests_total` |

### 11.2 Prometheus metrics

Metrics are registered on `platform-gincommon/v2`'s registerer and served by its handler. Metric names follow IAM's three tiers (HLD §15, IAM v1.59 §12.2).

**Tier 1** (from `platform-gincommon/v2/obsregistry`; on every service):

| Metric | Labels |
|---|---|
| `platform_http_request_duration_seconds` | `method, path, status` |
| `platform_http_requests_total` | `method, path, status` |
| `platform_outbox_pending_events` | — |

**Tier 2** (defined in `notification-common/pkg/notifmetrics`; not registered here):

| Metric | Labels |
|---|---|
| `notifications_deliveries_total` | `channel, type_code, status` |
| `notifications_rls_violations_total` | `table` |

**Tier 3** (`notification_api_*`; registered here):

| Metric | Labels | Notes |
|---|---|---|
| `notification_api_unread_cache_lookups_total` | — | Total calls to Valkey for unread count |
| `notification_api_unread_cache_hits_total` | — | Valkey hits; cache-hit rate = hits / lookups |
| `notification_api_slack_install_total` | `outcome: success\|failed` | — |
| `notification_api_teams_install_total` | `outcome: success\|failed` | — |
| `notification_api_callback_total` | `provider, event_type, outcome` | Slack/Teams callback events processed |
| `notification_api_suppression_removes_total` | — | Operator suppression removes |
| `notification_api_audit_log_failures_total` | — | AL-5 call failures (best-effort, so non-paging) |

CI runs `metricslint` and generates `docs/observability/metric-registry.md`.

### 11.3 OpenTelemetry tracing

Every request gets a root span. The outbox write propagates the trace context in the `outbox_events` row (via `platform-events/v2`'s outbox envelope) so the router's relay can continue the same trace through to the dispatcher and provider call. Trace context uses `traceparent` W3C header.

### 11.4 Structured logs

Structured JSON logs via `platform-gincommon/v2`'s logger (Loki). Fields on every log line: `request_id`, `tenant_id`, `user_id` (from headers), log level, message.

**Never logged**: email addresses, FCM tokens, Slack bot tokens, Teams conversation references, Entra tenant IDs, the trial reactivation link URL.

Additional fields where relevant: `notification_id`, `type_code`, `channel`, `integration_id`, `provider`.

---

## 12. Configuration

All configuration is read from environment variables by `internal/config/config.go`. No runtime config file. Secrets are injected via External Secrets from OpenBao.

| Variable | Required | Default | Description |
|---|---|---|---|
| `DB_URL` | yes | — | PostgreSQL connection string (PgBouncer); from OpenBao |
| `VALKEY_ADDR` | yes | — | Valkey address (`host:port`) |
| `VALKEY_PASSWORD` | no | `""` | Valkey auth password; from OpenBao |
| `SLACK_CLIENT_ID` | yes | — | Slack app OAuth client ID |
| `SLACK_CLIENT_SECRET` | yes | — | Slack app OAuth client secret; from OpenBao |
| `SLACK_SIGNING_SECRET` | yes | — | Slack Events API signing secret; from OpenBao |
| `SLACK_STATE_SECRET` | yes | — | HMAC key for Slack/Teams OAuth `state` token; from OpenBao |
| `TEAMS_BOT_APP_ID` | yes | — | Azure Bot registration app ID |
| `OPENBAO_ADDR` | yes | — | OpenBao server address |
| `OPENBAO_TOKEN` | yes | — | OpenBao service-account token (from mounted file) |
| `ADDR_HMAC_KEY` | yes | — | HMAC key for email address hashing (`pkg/addr`); from OpenBao |
| `NOTIFICATION_SCHEMA_MIN_VERSION` | yes | set at build | Minimum acceptable schema version |
| `AUDIT_LOG_BASE_URL` | yes | — | Audit Log AL-5 internal base URL |
| `USER_PROFILE_BASE_URL` | yes | — | User Profile `users:notification-context` base URL |
| `PORT` | no | `8080` | HTTP listen port |
| `METRICS_PORT` | no | `9090` | Prometheus metrics listener port |
| `BRANDING_S3_BUCKET` | no | — | Not used directly; referenced for future logo-URL construction |

---

## 13. Deployment and Scaling

### 13.1 Kubernetes resources

| Resource | Value |
|---|---|
| `Deployment` replicas | 2 (floor), 6 (HPA ceiling) |
| HPA trigger | CPU 70 % |
| `PodDisruptionBudget` | `minAvailable: 1` |
| `ServiceAccount` | `notification-api` |
| Pod label | `app.kubernetes.io/name: notification-api` |
| Namespace | `notification` |
| `NetworkPolicy` | Ingress from `gateway` namespace; egress to Valkey, RDS, OpenBao, intra-mesh (User Profile, Audit Log) |
| `AuthorizationPolicy` | Source principal `cluster.local/ns/gateway/sa/envoy` for public routes; `cluster.local/ns/notification/sa/notification-jobs` for I-1 |
| Instance type | `t3.small` (2 replicas; HPA to 6 on CPU) |
| Internet egress | Slack and Microsoft OAuth endpoints; OpenID metadata — through NAT allowlist; **API pods only** |

### 13.2 Release order (HLD §5.7)

```
notification-common (library) → notification-api (chart runs migrate hook) →
notification-router → notification-dispatcher → notification-jobs
```

A release that changes the schema ships the library first, then the API (which applies migrations via the hook), then the other three services.

### 13.3 Migration safety

Migrations in `notification-common` are **additive** within a release train (expand first, contract in a later release). The API's migrate hook runs `notification-migrate` as a Kubernetes Job pre-upgrade, so migrations are applied before any new pod starts.

---

## 14. Testing Strategy

### 14.1 Unit tests

- **Handler tests** (`httptest.NewRecorder`): mock `repo.*`, mock `valkey.UnreadStore`. Cover happy path, pagination edge cases, `404`, `409` (version conflict, already installed), `400` (invalid input), role-check rejection, idempotent re-calls.
- **Service tests**: mock repos, verify correct order of DB write then Valkey call in `service/inbox.go`. Verify `NotificationRead` outbox row shape.
- **Middleware tests**: missing `x-tenant-id` → `400`; missing `tenant_admin` role → `403`.
- **Callback verification**: replay recorded Slack and Teams webhook bytes; verify HMAC/JWT acceptance and rejection.

### 14.2 Integration tests (testcontainers-go)

- **Postgres**: apply all migrations via `notification-migrate`; verify RLS blocks cross-tenant reads; verify `email_suppression_find`/`email_suppression_remove` DEFINER functions work; verify `ON CONFLICT` upsert for push device.
- **Valkey**: verify increment/decrement/floor Lua script; verify GET fallback when key absent.
- **Full handler → DB → Valkey**: mark-read flow, verify outbox row is written and Valkey is decremented.

### 14.3 Contract tests

- Outbox row: verify `NotificationRead` outbox row is decodable by `platform-events/v2`'s SQS consumer.
- Callback handlers: replay signed and unsigned Slack Events API payloads; verify correct responses.

### 14.4 E2E / smoke tests

- Register a device, then DELETE it; verify `deactivated_at` is set.
- Install Slack (mock OAuth server in staging): verify `chat_integrations` row is created with `state = 'active'`.

### 14.5 RLS test cases (canonical)

| Scenario | Expected |
|---|---|
| Read `notifications` with correct `x-tenant-id` | Returns rows |
| Read `notifications` with wrong `x-tenant-id` | 0 rows (RLS denies) |
| Update `notifications.read_at` for another user's row | 0 rows updated |
| Call `email_suppression_find` with correct hash | Returns `suppressed: true` or `suppressed: false` |
| Attempt direct `SELECT * FROM email_suppressions` | `permission denied` |

### 14.6 Coverage and test targets

| Layer | Target |
|---|---|
| Handler unit tests | ≥ 80 % line coverage |
| Service unit tests | ≥ 90 % line coverage |
| Integration (Postgres + Valkey) | All canonical RLS cases; all idempotency scenarios |
| CI | `go test ./...`, `golangci-lint`, `metricslint`, `helm-access-check` (renders AuthorizationPolicy and verifies admitted principals) |

---

## 15. GDPR, Data Lifecycle, and Compliance

### 15.1 Scenario → workflow reference

| Event | Handler | API involvement |
|---|---|---|
| User deleted (`UserDeleted` on `user-notification-q`) | `notification-router` | API: none during the event. The router hard-deletes `notifications` (cascade to `notification_deliveries`), deletes `push_devices` and `chat_user_links`. |
| User disabled (`UserStatusChanged new_status=disabled`) | `notification-router` | API: none during event. Devices deactivated by router; inbox rows kept. |
| Tenant purged (`TenantMembershipsPurged`) | `notification-router` | API: uninstalls Slack/Teams (revoke tokens, delete OpenBao secrets) via outbox-triggered dispatcher action. API itself only manages the OAuth side on explicit admin uninstall. |
| Admin removes email suppression | `O-3 DELETE` | API calls `email_suppression_remove(hash)`; removes from SES account list. |

### 15.2 Data retained by the API's tables

| Table | Retention | PII present |
|---|---|---|
| `notifications` | 90 days (partition drop) | `title`, `body` may reference a user's name or task description — rendered content from the event, stored as the inbox record |
| `notification_deliveries` | 90 days (partition drop) | `target_ref` is an email hash (never the plaintext address); `target_address_enc` is KMS-encrypted billing contact address, cleared once delivery is final |
| `push_devices` | Until deactivated or 60 days without a successful send | `fcm_token` is not PII; `device_label` may contain a user-supplied label |
| `chat_integrations` | While integration is active + until row is deleted | `installed_by` is a user UUID |
| `chat_user_links` | While linked + until row is deleted | `external_user_id` is a Slack/Entra identifier |
| `tenant_notification_settings` | Until tenant is offboarded | No PII |
| `email_suppressions` | Indefinitely | `address_hash` is HMAC-SHA256 — not plaintext PII; needed to keep honouring a complaint |

### 15.3 PII and data-ownership boundary

The API never logs email addresses, FCM tokens, Slack/Teams tokens, or the trial reactivation link URL (§10.4). The API never stores plaintext email addresses — only the HMAC hash is used for suppression lookups. The only plaintext PII in the API's reach is `notifications.title` / `notifications.body` (rendered inbox content), which are served only to the owner user under RLS.

### 15.4 Data export (GDPR)

The tenant export script (IAM HLD §13.3) gains the `notification` database, filtered by `tenant_id`. The API has no special export endpoint; data export is a cross-service platform concern.

---

## 16. Open Questions and Sign-off Register

| ID | Question | Status | Owner |
|---|---|---|---|
| NA-OQ-1 | Does the API need admission on User Profile `users:notification-context` for `U-9` (`GET /api/v1/me/channels`) email-suppression check? C-IAM-12 currently admits only router and dispatcher. | **Closed** — added `notification-api` to `networkPolicy.internalCallers` in `iam-user-profile/deploy/helm/values.yaml`; updated principal comment in `pkg/requestctx/principals.go` and middleware comment. No application-layer change needed — route already in `notificationSystemAllowedRoutes`. | IAM / Notification |
| NA-OQ-2 | What is the exact JSON structure of `chat_user_links.conversation_ref` that the Teams dispatcher expects? This must be agreed before CB-2 stores it. | **Resolved** — full Bot Framework `ConversationReference` schema defined in §4.3.5; CB-2 stores verbatim. Dispatcher uses `serviceUrl`, `bot.id`, `conversation.id`, `channelId`. | Notification dispatcher team |
| NA-OQ-3 | Should `O-3 DELETE` (operator suppression remove) write an Audit Log event? If yes, the outbox row type needs defining in `notification-common` and AL-5 must admit `notification-api` for it (C-IAM-12). | **Resolved (rev 0.4.0)** — Option A selected. Best-effort AL-5 write (`email.suppression_removed`, `security_3y`) after each successful removal. Find-before-Remove captures reason for audit payload. IAM team must add entry type to `iam-audit-log` taxonomy (audit item 5) and extend the `notification-system` role gate (audit item 6) before the AL-5 call will be accepted. `notification-api` SA is already in `internalCallerPrincipals` (audit item 7 — no Helm change needed). `notification_api_suppression_removes_total` incremented on success. | Security / IAM |
| DISC-1 | Do we need to build the U-2 compatibility inbox route (`GET /notifications?user_id=:id&unread=true`) for C-IAM-13? Service is pre-release; IAM HLD v1.60 §10.5 already references U-1 (`GET /api/v1/notifications`). | **Resolved (rev 0.4.0)** — Option A: U-2 not built. IAM HLD v1.60 already points to U-1. Frontend team to confirm call site matches before first deploy. U-2 removed from §5.3 route table. | TL / C-IAM-13 team |
| NA-OQ-4 | Confirm the NAT allowlist in EKS includes `slack.com`, `login.microsoftonline.com`, `login.botframework.com` for `notification-api` egress. | Open | SRE |
| NA-OQ-5 | The Teams `GET /integrations/teams/callback` receives `admin_consent=True` from Microsoft. What error page does the admin see if they deny consent (`admin_consent` absent or `False`)? Needs frontend confirmation. | **Resolved** — T-9 redirects to `?teams=consent_denied`; state token consumed (DEL) on denial to prevent replay; frontend shows dismissible error banner: "Microsoft Teams admin consent was denied. Please contact your Microsoft 365 administrator and try again." Defined in §5.4 T-9. | Product / Frontend |
| NA-OQ-6 | **Stale push device cleanup (web-shell handoff 2026-12-17).** When notification-router sends a push and receives `404` or `410` from FCM / Web Push (subscription expired or unregistered), it must deactivate the device record. Currently `PushRepository.Deactivate()` takes `deviceID UUID`; notification-router knows the token, not the UUID. Need: (1) `DeactivateByToken(ctx, fcmToken string)` on `PushRepository` + postgres impl, (2) a new internal route `DELETE /internal/v1/push-devices/by-token` (Istio-gated, same `RequireInternalCaller` middleware as I-1). Do in the same sprint as notification-router push dispatch. The shell cannot clean up stale records without a token; without this, `push_devices` will accumulate expired entries. | **Open** — blocked on notification-router push dispatch sprint | Notification / notification-router team |
| NA-OQ-7 | **SSE stream endpoint for real-time notifications (web-shell handoff 2026-12-17, Option B).** The web-shell currently polls `GET /api/v1/notifications/unread-count` every 60 s (Option A, implemented). Real-time (Option B) requires a `GET /api/v1/notifications/stream` SSE endpoint in this service that pushes `unread_count_changed` events. Prerequisite: notification-router must publish a Valkey pub/sub signal after inserting a notification; this service subscribes and fans out to open SSE connections. The web-shell SDK already has an `EventStream` interface ready to consume it. Not blocking — polling is active. Do when notification-router Valkey pub/sub is wired. | **Open** — not blocking; pending notification-router pub/sub | Notification / notification-router team |

---

## 17. Appendix — Error Taxonomy

All errors returned as RFC 9457 `application/problem+json` via `platform-gincommon/v2/problem`:

```json
{
  "type": "https://api.bcbpsolutions.com/problems/version_conflict",
  "title": "Version conflict",
  "status": 409,
  "code": "version_conflict",
  "request_id": "4bf92f3577b34da6a3ce929d0e0e4736"
}
```

| HTTP | Code | Description |
|---|---|---|
| 400 | `missing_field` | Required body field absent |
| 400 | `invalid_uuid` | Malformed UUID in path or body |
| 400 | `invalid_limit` | `limit` outside `[1, 100]` on U-1 |
| 400 | `invalid_cursor` | Cursor malformed or tampered |
| 400 | `invalid_category` | Category not one of `security/billing/work/access/account/tenant` |
| 400 | `invalid_platform` | Push device platform not `android/ios/web` |
| 400 | `invalid_provider` | Provider not `slack/teams` |
| 400 | `in_app_required` | `allowed_channels` on T-2 does not include `in_app` |
| 400 | `invalid_content_level` | `external_content_level` not `standard`, `minimal`, or `null` |
| 400 | `record_version_required` | T-2 body missing `record_version` |
| 400 | `invalid_state` | OAuth `state` not found in Valkey (expired or forged) |
| 400 | `invalid_type_code` | I-1 `type_code` not in catalog or not system-sendable |
| 400 | `request_too_old` | Slack callback timestamp outside the ±5 minute window |
| 400 | `invalid_request_context` | `platform-gincommon/v2` rejected the identity context |
| 401 | `missing_identity_headers` | `x-user-id` or `x-tenant-id` absent or malformed |
| 401 | `invalid_token` | Teams Bot Framework JWT validation failed |
| 403 | `insufficient_role` | Caller role insufficient for the action |
| 403 | `invalid_signature` | Slack HMAC-SHA256 mismatch |
| 404 | `notification_not_found` | No notification for given ID under RLS |
| 404 | `delivery_not_found` | No delivery for given ID under RLS (O-2) |
| 404 | `integration_not_found` | No active integration for the tenant/provider |
| 415 | `unsupported_media_type` | `Content-Type` is not `application/json` on a mutation |
| 409 | `version_conflict` | `record_version` mismatch on T-2 |
| 409 | `already_installed` | Integration for the provider already exists and is active |
| 409 | `integration_not_installed` | No active integration; cannot set default channel or uninstall |
| 409 | `delivery_not_resendable` | Delivery status is not `failed` or `cancelled` (O-2) |
| 409 | `link_not_matched` | Chat link is not in `matched` state; cannot confirm (U-11) |
| 502 | `slack_oauth_failed` | Slack `oauth.v2.access` returned an error |
| 502 | `openbao_unavailable` | Could not write token to OpenBao during Slack install |
| 500 | `internal_error` | Unhandled panic or DB error (no detail exposed to callers) |

---

## 18. Integration Details

### 18.1 Integration with User Profile

- **Route**: `POST /api/v1/internal/users:notification-context` (single-user form).
- **Called by**: `U-9` (`GET /api/v1/me/channels`) to retrieve the caller's email for the suppression check.
- **Headers**: `x-tenant-roles: notification-system`, `x-user-id: notification-system`, `x-tenant-id: <tenant>`.
- **Admission**: C-IAM-12 currently admits only `notification-router` and `notification-dispatcher`; the API may need a separate entry (NA-OQ-1).
- **Failure**: 300 ms timeout, one retry. If User Profile is unreachable, `U-9` returns `503 dependency_unavailable`.

### 18.2 Integration with Audit Log AL-5

- **Route**: `POST /api/v1/internal/audit-log` (AL-5 direct-write, IAM v1.59 §12.2).
- **Called by**: T-2 (settings update) after commit.
- **Event type**: `config.tenant_setting.changed`.
- **Headers**: `x-service: notification-api`, `x-caller-domain: notification`.
- **Admission**: C-IAM-12 (Audit Log PR #45 merged, not deployed; admits `notification-api` on AL-5).
- **Failure**: logged and ignored (audit log unavailability must not block the settings update — AUDIT-CALLER-1 pattern from IAM).

### 18.3 Integration with OpenBao

- **Purpose**: Write Slack bot token at install; delete at uninstall.
- **Path**: `notification/tenants/<tenant_id>/slack` (KV v2).
- **Client**: Vault Go SDK (`github.com/hashicorp/vault/api`) with the service-account token from the pod's mounted file (IAM v1.59 §11.2).
- **Failure on write**: return `502 openbao_unavailable`; no `chat_integrations` row is inserted.
- **Failure on delete**: logged, non-blocking (the integration row is marked revoked regardless).

### 18.4 Integration with Slack API

- **Endpoints**: `oauth.v2.access` (install callback), `auth.revoke` (uninstall).
- **Egress**: `notification-api` pods only, through NAT allowlist.
- **Timeout**: 5 s, no retry (both are user-facing interactive flows).
- **Admission**: The Slack app's redirect URI is `https://api.bcbpsolutions.com/integrations/slack/callback`.

### 18.5 Integration with Microsoft Bot Framework

- **Endpoint**: `https://login.botframework.com/v1/.well-known/openid-configuration` (fetched for CB-2 JWT validation; cached 1 hour in-process).
- **Egress**: `notification-api` pods only, through NAT allowlist.
- **Teams conversation references**: stored in `chat_user_links.conversation_ref` by CB-2; consumed by `notification-dispatcher` for proactive messages.

### 18.6 Integration with notification-router (outbox relay)

The API writes `NotificationRead` and system-send `NotificationCreated` events to `outbox_events`. The router's outbox runner reads these rows and publishes them to `notification-events` SNS. The API has no direct dependency on the router being available — the outbox is durable.

### 18.7 Cross-service dependency table

| Service | Route / mechanism | Used by | Failure posture |
|---|---|---|---|
| User Profile | `POST /users:notification-context` | U-9 | 503 `dependency_unavailable` to caller |
| Audit Log AL-5 | `POST /api/v1/internal/audit-log` | T-2 | Best-effort; logged on failure |
| OpenBao | KV v2 write/delete | T-5 (write), T-7 (delete) | 502 on write failure; non-blocking on delete |
| Slack API | `oauth.v2.access`, `auth.revoke` | T-5, T-7 | 502 to admin caller; retry by re-initiating |
| Bot Framework metadata | OIDC metadata endpoint | CB-2 JWT validation | In-process cache; 503 if cache stale and fetch fails |
| notification-router (outbox) | `outbox_events` table (INSERT) | U-4, U-5, I-1 | Atomic with DB mutation; never fails independently |

---

## 19. Migration Strategy

### 19.1 Helm migrate hook

The `notification-api` Helm chart runs a Kubernetes `Job` as a **pre-install and pre-upgrade hook**:

```yaml
# helm/templates/pre-upgrade-migrate-job.yaml
apiVersion: batch/v1
kind: Job
metadata:
  name: notification-migrate-{{ .Release.Revision }}
  annotations:
    "helm.sh/hook": pre-install,pre-upgrade
    "helm.sh/hook-weight": "-1"
    "helm.sh/hook-delete-policy": hook-succeeded
spec:
  template:
    spec:
      serviceAccountName: notification-api
      containers:
        - name: migrate
          image: "{{ .Values.migrate.image }}:{{ .Values.migrate.tag }}"
          env:
            - name: DB_URL
              valueFrom:
                secretKeyRef:
                  name: notification-migrate-db-url
                  key: url
      restartPolicy: Never
  backoffLimit: 3
```

The `notification-migrate` image is built from `notification-common/cmd/migrate/main.go`. It connects as the `notification_migrator` role (a migration-only role with DDL rights, held in OpenBao), applies embedded migrations from `notification-common/pkg/schema/migrations/`, then exits. The hook is `helm.sh/hook-delete-policy: hook-succeeded` — the Job is cleaned up only on success; a failed migration leaves the Job for operator inspection.

### 19.2 Schema version gate

Every Notification service calls `schema.Check(minVersion)` on startup and panics if the schema is below the version the binary was compiled against. This prevents a new binary from starting against an old schema (e.g. during a partial rollout). `NOTIFICATION_SCHEMA_MIN_VERSION` is set at build time from the `notification-common` version.

### 19.3 Release order

```
1. notification-common  (library version bump — catalog/template/schema changes)
2. notification-api     (Helm chart upgrade — applies migrations via hook)
3. notification-router
4. notification-dispatcher
5. notification-jobs
```

Steps 3–5 may deploy in parallel after step 2. Migrations are additive (expand-only) within a release train; contracting changes go in a later release after all services have adopted the expanded schema.

### 19.4 Rollback

If migrations are additive (no column drops, no destructive changes), rolling back the API binary is safe — the new schema is a superset of what the old binary expects. Destructive schema changes require a two-phase approach: deprecate in release N, remove in release N+1.

---

## 20. Operational Considerations

### 20.1 Outbox health

The router's outbox relay publishes `NotificationRead` and system-send `NotificationCreated` events. If the relay is behind, `platform_outbox_pending_events` rises. Alert: `platform_outbox_pending_events > 100` for `> 5 m` → page (Notification domain on-call).

### 20.2 Unread count drift

If Valkey write fails after a mark-read commit, the displayed count drifts until the `unread-reconcile` CronJob (`*/30 * * * *` in `notification-jobs`) corrects it. This is by design — the count is advisory. If drift exceeds 1 % of active users (from `unread-reconcile` metrics), alert (non-paging).

### 20.3 Audit Log failures

`notification_api_audit_log_failures_total > 0` alerts (non-paging). A sustained failure means settings changes are not audit-logged. Operator should check Audit Log availability. The settings update itself succeeds — no blocking dependency.

### 20.4 Slack/Teams integration entering error state

If a provider revocation callback (`CB-1`/`CB-2`) fails to reach the API (e.g. Slack retries exhausted), the integration row stays `active` while the token is revoked. The dispatcher will record `invalid_auth` / `account_inactive` errors on subsequent send attempts and eventually mark it `revoked`. Monitor `notification_dispatcher_provider_errors_total{channel=slack,error_code=invalid_auth}` — alert (non-paging) if > 5 % of Slack-enabled tenants.

### 20.5 Cross-service dependency and degradation matrix

| Dependency | Degraded | Fallback |
|---|---|---|
| Valkey (Elasticache) | Unread count served from SQL; Valkey writes on mark-read are best-effort | `unread-reconcile` job corrects drift |
| User Profile | U-9 returns `503`; all other routes unaffected | None; U-9 is non-critical |
| Audit Log AL-5 | Settings change succeeds; not audit-logged | Alert (non-paging) |
| OpenBao (Slack token write) | Slack install returns `502`; admin retries | None for install; delete is best-effort |
| Slack API | Slack install callback returns `502`; admin retries | None |
| RDS Postgres | All routes fail `500`; `/readyz` → `503` | None; Postgres is the system of record |

---

## 21. Performance Considerations

### 21.1 Hot path — unread count (U-3)

`GET /api/v1/notifications/unread-count` is called on every page load by the frontend badge. The 30 ms p99 SLO is met by Valkey (`notif:unread:<t>:<u>` GET). The SQL fallback (partial index `idx_notif_unread`) must be fast enough for sustained Valkey outages; at MVP load (5,000 users) this is a simple indexed COUNT, well under 30 ms.

### 21.2 Inbox list (U-1)

`idx_notif_inbox ON notifications (tenant_id, user_id, created_at DESC) WHERE archived_at IS NULL` drives keyset pagination. The partial index on `archived_at IS NULL` keeps the index small. At 90-day retention (3 monthly partitions active), each partition scan touches at most one month's rows per user.

### 21.3 Callback throughput

Provider callbacks (`CB-1`, `CB-2`) are low-volume (one per revocation event). The only performance constraint is the HMAC/JWT verification, which is in-process (< 1 ms) with no DB call.

### 21.4 Slack OAuth state token

The state token is stored in Valkey (not the DB) with a 10-minute TTL. This avoids a DB round-trip on the install flow and limits state to memory. On Valkey failure during install, the state cannot be validated and the callback returns `400 invalid_state`; the admin must retry the install.
