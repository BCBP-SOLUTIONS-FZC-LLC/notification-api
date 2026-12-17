# Changelog

All notable changes to `notification-api` are documented here. Format follows [Keep a Changelog](https://keepachangelog.com/en/1.1.0/); versioning aligned with SemVer.

This service has never been deployed to any environment — there is no released version yet, so everything lives under `[Unreleased]`. This file tracks what is currently true and what is still outstanding, not a phase-by-phase build history; the full development diary is available via `git log`.

Add a dated entry under `[Unreleased]` in every PR that changes `internal/` or `cmd/`. Name the LLD revision implemented or changed. The `changelog-check.yml` CI workflow will fail the PR if `CHANGELOG.md` is unmodified.

---

## [Unreleased]

### Changed (2026-12-17 — dependency updates, security patch, platform-lib observability wiring, web-shell handoff)

- **Security: GO-2024-2947 patched.** `hashicorp/go-retryablehttp` v0.7.6 → v0.7.8 (log info leak in retry paths). Fixed transitively via `hashicorp/vault/api` v1.14.0 → v1.23.0. Re-scan with `govulncheck -mode=binary` confirms no vulnerabilities. Note: `govulncheck ./...` (source mode) requires `GOWORK=off` and fails under the go1.27.5 downloaded toolchain — use binary mode (`make vuln-check`).
- **Direct dependency updates** (all minor/patch, no breaking changes): `golang-jwt/jwt/v5` v5.3.1 → v5.4.0; `redis/go-redis/v9` v9.7.3 → v9.24.1; `golang.org/x/net` v0.64.0 → v0.65.0. Transitives pulled: `x/crypto` v0.60.0 → v0.61.0, `go-sockaddr` v1.0.2 → v1.0.7, `go-secure-stdlib/parseutil` v0.1.6 → v0.2.0.
- **Full platform-lib observability wiring** (LLD rev 0.5.0 → 0.6.0):
  - `pgmetrics.InitWithIdentity(pgmetrics.IdentityFromLabels(gincommon.MetricsConstLabels()), gincommon.MetricsRegisterer())` added after `ObservabilityMiddlewares` — enables Tier 1 `platform_db_*` metrics (pool connection gauges, query durations, acquire wait times, slow-query counters).
  - `pgcommon.NewPool` wired with `PoolName: "app"`, `Logger: logger.PGLogger{L: log}`, `Tracer: gincommon.NewSpanTracer("notification-api")` — slow-query logging (> 200 ms at WARN) and per-query OTel spans now flow through the same logger and TracerProvider as HTTP spans.
  - New `internal/adapter/outbound/logger/pg_bridge.go` — `PGLogger` adapter bridges `gincommon.Logger` (`map[string]interface{}` fields) to `pgcommon.domain.Logger` (variadic `domain.Field`).
  - Outbound clients wrapped with `gincommon.StartSpan` (kind `CLIENT`, `peer.service` attribute, named-return `defer end(err)`): `userprofile.GetNotificationContext` → span `user_profile.notification_context`; `auditlog.post` → span `audit_log.post_entry` with `audit.entry_type` attribute; `openbao.WriteSecret/ReadSecret/DeleteSecret` → spans `openbao.write/read/delete_secret`.
- **web-shell integration handoff reviewed** (2026-12-17). Web-shell team resolved GAPs 1, 2, 4, 6 (option A), 7. Response shapes confirmed: `GET /api/v1/notifications/unread-count` → `{"count": N}` ✓; `POST /api/v1/push-devices` → `{"id": "..."}` ✓. Two open items added to LLD §16: NA-OQ-6 (stale push device cleanup via 404/410 — blocked on notification-router push dispatch sprint); NA-OQ-7 (SSE stream endpoint — blocked on Valkey pub/sub wiring, polling is active).
- **LLD updated** to rev 0.6.0 (`docs/lld/lld-notification-api.md`).

### Changed (2026-12-14 — Go 1.27.5, platform library updates, OWASP CI hardening, IAM structure alignment)

- **Go version: 1.26.10 → 1.27.5** (`go.mod`). `toolchain go1.26.11` directive removed (1.27.5 supersedes it). `Dockerfile` builder stage updated from `golang:1.26.12-alpine` → `golang:1.27.5-alpine@sha256:8880bf9b77fb0f31eaf36b526f5a11eeaa808318e3d54468af6ec8771f2229fb` (matches billing service pinned digest). `.docker-digests` file created to track base-image digests alongside the Dockerfile.
- **Platform library upgrades** (matching billing service `go.mod`):
  - `platform-gincommon/v2`: v2.9.0 → **v2.11.1** (adds `PushMetrics`/`PushConfig` Pushgateway, `problem.SwaggerDefinitions()`, `StartSpan`/`SpanRef` consumer/producer span helpers, `SetSpanAttribute`, `NewSpanTracer`, `WithSpanKind`/`WithSpanAttribute` options, OTel v1.47.0, `StrictShouldBindJSON`, `FieldError.Code`; v2.11.0–v2.11.1 add observability-registry entries for platform-encryption/platform-sealing)
  - `platform-events/v2`: v2.4.0 → **v2.5.0** (adds `NewSQSBatchConsumer`, `NewGlueCodec`, `SentTimestamp`, `WithPollObserver`, `ProcessBatch`)
  - `platform-pgcommon/v2`: v2.2.0 → **v2.2.1** (adds `IsInsufficientPrivilege`, `IsRLSViolation` SQLSTATE 42501 helpers, Go toolchain → 1.27.5)
  - `jackc/pgx/v5`: v5.11.0 → **v5.13.0**
- **OWASP Dependency-Check script hardened** (`.github/scripts/dependency-check.sh`): upgraded DC CLI `10.0.4` → `12.1.3`; added SHA-256 binary verification before execution (supply-chain safety matching billing); switched URL from deprecated `jeremylong/DependencyCheck` to `dependency-check/DependencyCheck`; added `--nvdApiDelay 1000`, `--nvdMaxRetryCount 10`, `--disableOssIndex` flags (matches billing pattern); changed `--scan .` → `--scan go.mod` (less surface, faster); removed conditional suppression file (now always required).
- **`config/dependency-check-suppressions.xml`** created — required by the updated dependency-check.sh (suppression file is now mandatory, not optional). Contains template instructions for adding future suppressions with reason + expiry.
- **Structure alignment with iam-org-membership**:
  - **`.go-arch-lint.yml`** added — Clean Architecture dependency rules: `domain` ← `port` ← `service` ← `adapter` ← `cmd`. Same structure as IAM. `make arch-lint` runs it.
  - **`.env-example`** added — all 20 required + optional env vars with comments. `make setup` copies to `.env` if absent.
  - **`.docker-digests`** added — base-image digest tracking file for CI digest-pin verification.
  - **`VERSIONING.md`** added — SemVer policy, runtime contract scope, supported releases table, maintainer release process, compatibility matrix.
  - **`Makefile`**: added `arch-lint` target (`go-arch-lint check --project-path .`), `dependency-check` target (local OWASP scan); `ci` target now includes `arch-lint`; help text updated.

### Added (2026-12-14 — documentation: ARCHITECTURE.md, CONTRIBUTING.md, README.md cross-service dependencies)

- **`ARCHITECTURE.md`** — full layer model (Clean Architecture Mermaid diagram), all request flows (I-1 inbox list, I-4 mark read, CI-1 Slack OAuth, CB-1 Teams callback, SS-1 system-send), data-flow diagrams (outbox pattern, Valkey unread cache, OpenBao token storage), security model, observability, deployment layout.
- **`CONTRIBUTING.md`** — development setup, project layout, extension guide (entity, use case, HTTP endpoint, migration, event), code coverage targets and testing patterns (unit fakes, Postgres integration, handler stubs), guard scripts (NOT-OPS-1/2), PR process.
- **`README.md`** — comprehensive cross-service dependencies table (inbound callers, outbound dependencies, event consumers), full API overview (30 routes in 7 groups), events produced, quick start, environment variables, security, observability.

### Added (2026-12-14 — CI pipeline and git hooks)

- **CI pipeline** (`ci.yml`, `validate-quality.yml`, `validate-test.yml`, `validate-dependencies.yml`, `changelog-check.yml`) — mirrors commercial-billing pattern. Triggers on every push and pull-request.
  - `validate-quality.yml`: fmt-check, vet, lint (golangci-lint), guards (NOT-OPS-1/2), swagger freshness, Trivy CVE scan, Dockerfile digest check.
  - `validate-test.yml`: unit + postgres suites in parallel (`make test-ci`), merged coverage gate ≥ 87%.
  - `validate-dependencies.yml`: OWASP Dependency-Check (CRITICAL/HIGH only).
  - `changelog-check.yml`: fails PRs that modify `internal/` or `cmd/` without updating `CHANGELOG.md`.
- **`.githooks/pre-commit`** — env guard (`DATABASE_URL` check), `make tidy`, `make fmt-check`, `make lint`, `make guards`. Installed by `make setup`.
- **`.githooks/pre-push`** — `make trivy` (Trivy CRITICAL/HIGH scan). Skip with `SKIP_TRIVY=1`.
- **`dependabot.yml.disabled`** — Dependabot Go + GitHub Actions config (disabled pending production onboarding).

### Added (2026-12-14 — NOT-OPS-2 fix: InboxRepo.InsertIfNew)

- **`InboxRepository.InsertIfNew`** — moves raw `INSERT INTO notifications` SQL from `SystemSendService.writeRecipient` into `internal/adapter/outbound/postgres/inbox.go`. Service layer no longer issues direct SQL (NOT-OPS-2). The method uses `ON CONFLICT DO NOTHING` on `(tenant_id, type_code, user_id)` for idempotent system-send (NT-1 deterministic notification IDs via UUID v5).

### Added (2026-12-13 — data race fix: SlackConfig fields)

- **`SlackConfig.TokenURL` / `SlackConfig.RevokeURL`** — `service.SlackTokenURL` and `service.SlackRevokeURL` package-level variables mutated by parallel tests caused a data race detected by `-race`. Moved to `SlackConfig` struct fields; callers updated to `s.cfg.tokenURL()` / `s.cfg.revokeURL()`. All callers in `cmd/server/wiring.go` updated.

### Added (2026-12-13 — testcontainers flaky fix)

- **`wait.ForListeningPort("5432/tcp")`** added alongside `wait.ForLog()` in `test/postgres/harness_test.go`. Docker bound the port after the log line fired on some machines, causing "connection refused" on the first container start. The port-wait guard eliminates the race.

### Added (2026-12-12 — docs: deploy/, monitoring, scripts, AsyncAPI)

- **`deploy/helm/`** — full Helm chart (23 templates: Deployment, Service, HPA, PodDisruptionBudget, NetworkPolicy, Istio AuthorizationPolicy, ConfigMap, PrometheusRule, ServiceMonitor, ServiceAccount, ingress, RBAC, migration Job).
- **`deploy/monitoring/`** — `app-alerts.yml` (service alerts), `recording-rules.yml`, `slo-rules.yml` (inbox list p99 ≤ 50 ms, system-send p99 ≤ 200 ms), `dashboards/` (business health, latency, integrations).
- **`docs/runbooks/`** — 9 per-alert operational runbooks covering all Prometheus alerts.
- **`docs/errors.md`** — error code catalog (all RFC 9457 `code` strings with HTTP status and meaning).
- **`docs/invariants-coverage.md`** — 27 invariants (25 covered, 2 pending pgmock).
- **`docs/swagger/openapi.json`** — full OpenAPI 3.0 spec for all 30 routes.
- **`api/asyncapi.yaml`** — AsyncAPI 3.0 event contract (`NotificationCreated`, `NotificationRead`) with JSON Schema payload definitions.
- **`api/embed.go`** — `//go:embed asyncapi.yaml var AsyncAPI []byte`.
- **`scripts/init-db.sql`** — creates `notification_api` (NOBYPASSRLS) and `notification_migrator` (BYPASSRLS) Postgres roles with scoped grants.
- **`scripts/merge_coverage.py`** — max-count coverage merge across unit and postgres suites (matches iam-org-membership pattern).
- **`scripts/patch-swagger-extensions.py`** — patches swagger tag order after `make swag`.
- **`scripts/test_runner.py`** — full automated test runner against the live service on `:8080`; output to `Testing/notification-api-results.xlsx`.

### Added (2026-12-12 — cmd/server split into 4-file structure)

- **`cmd/server/main.go`** — thin `os.Exit(run())` shell only.
- **`cmd/server/wiring.go`** — `buildAdapters()`, `buildServices()`, `buildHandlers()`, `addrHasherWrapper`.
- **`cmd/server/lifecycle.go`** — shutdown budget (43 s), `gracefulStop`, `poolCloser`, lifecycle struct with `/healthz` + `/readyz`.
- **`cmd/server/identity.go`** — `loggerEnv()` helper.
- **`cmd/server/config.go`** — `Config` struct and `loadConfig()` (moved from `internal/config/`, package `main`).
- **`cmd/server/swagger_info.go`** — global swag annotations.

### Added (2026-12-11 — Clean Architecture: core/domain, core/port, core/service)

- **`internal/core/domain/`** — `notification.go`, `chat.go`, `push.go`, `delivery.go`, `settings.go`, `suppression.go`, `systemsend.go` — view types moved from postgres adapter, domain error catalogue, `DefaultAllowedChannels`.
- **`internal/core/port/`** — individual files per concern: `inbound.go` (InboxService, SlackService, TeamsService, SystemSendService interfaces), `outbound.go` (OpenBaoClient), `inbox_repository.go`, `chat_repository.go` (13 methods), `push_repository.go`, `settings_repository.go`, `suppression_repository.go`, `delivery_repository.go`, `outbox_repository.go`, `unread_cache.go`, `tx_runner.go`, `logger.go`.
- **`internal/core/service/inbox.go`** — uses `port.TxRunner`, `port.InboxRepository`, `port.UnreadCache`, `port.OutboxRepository`.
- **`internal/core/service/slack.go`** — full Slack OAuth flow with `SlackConfig` struct.
- **`internal/core/service/systemsend.go`** — `buildSystemView`, deterministic NT-1 UUIDs.
- **`internal/core/service/teams.go`** — Teams admin-consent OAuth flow.
- **`internal/adapter/outbound/postgres/tx_runner.go`** — concrete `TxRunner` implementation wrapping `pgcommon.RunInTx`.

### Added (2026-12-11 — adapter structure: inbound/http, inbound/botframework, outbound/postgres, outbound/valkey)

- **`internal/adapter/inbound/http/handler/`** — 30 Gin handlers moved from flat `internal/handler/`; DTOs, router setup, middleware.
- **`internal/adapter/inbound/botframework/`** — Bot Framework HMAC validator, activity dispatcher, test helper (`validator_testhelper.go`).
- **`internal/adapter/outbound/postgres/`** — all repository implementations (inbox, chat, push, delivery, settings, suppression, outbox); `package repo` retained to avoid import-churn; `migrations/` SQL files.
- **`internal/adapter/outbound/valkey/`** — `UnreadStore` implementing `port.UnreadCache`.

### Added (2026-12-10 — testing: 456 tests, IAM org-membership patterns, coverage ≥ 92.9%)

- **`test/unit/fakes_test.go`** — `passthroughTxRunner`, `errTxRunner`, `captureOutbox`, `fakeInboxRepo`, `fakeUnreadCache`, `fakeChatRepo`, `fakeOpenBao`, `fakeSystemSendSvc` — all implementing matching port interfaces (IAM org-membership pattern).
- **`test/unit/inbox_service_test.go`** — 35 catch-based event tests covering all `InboxService` branches.
- **`test/unit/systemsend_service_unit_test.go`** — 15 tests covering `Execute`, `writeRecipient`, `buildSystemView` all branches.
- **`test/unit/service_coverage_test.go`** — 27 service tests (tokenURL, revokeURL, Valkey error paths).
- **`test/unit/coverage_gaps_test.go`** — gap closers for Slack/Teams service branches, domain types, valkey adapter.
- **`test/unit/adapter_outbound_coverage_test.go`** — 14 outbound adapter tests.
- **`test/postgres/adapter_coverage_test.go`** — 20+ tests using REVOKE/GRANT permission revocation to trigger error branches.
- **`internal/adapter/inbound/http/handler/handler_gaps_test.go`** — 198 handler tests with stub services covering all HTTP error branches.
- **`internal/adapter/inbound/botframework/validator_coverage_test.go`** — 11 botframework tests.
- **Coverage:** 92.9% combined (unit + postgres, max-count merge). Target: 98%. Remaining gaps: scan errors in `for rows.Next()` loops (require pgmock), pool-dependent handler errors.

### Added (2026-12-09 — initial scaffold: 30 endpoints, observability, Makefile, Dockerfile)

- Initial service scaffold: Go module `github.com/BCBP-SOLUTIONS-FZC-LLC/notification-api`, 30 endpoints (LLD rev 0.3.0).
- `Makefile` — full target set mirroring iam-org-membership: setup, tidy, fmt, vet, lint, guards, swag, test-unit, test-postgres, test-ci, cover-func, build, run, docker-build, trivy, ci, clean.
- `Dockerfile` — multi-stage (golang:1.26.12-alpine builder → debian:bookworm-slim certs → distroless/static-debian12:nonroot runtime). Single binary `notification-api`. SHA-pinned base images.
- `docker-compose.yml` — Postgres 19-alpine + Valkey 9.2.1-alpine for local development.
- `.go-arch-lint.yml` — architecture lint configuration (domain ← port ← service ← adapter ← cmd rule).
- `.metricslint.yaml` — Enterprise Platform Observability Standard metric naming rules.
- `golangci.yml` — lint configuration (mirrors commercial-billing).
- `internal/metrics/metrics.go` — Prometheus metric registration.
- `internal/repo/` — initial flat repository layer (later restructured to `adapter/outbound/postgres/`).
- `internal/service/` — initial flat service layer (later restructured to `core/service/`).
- `internal/handler/` — initial flat handler layer (later restructured to `adapter/inbound/http/handler/`).

---

## Pending (not yet implemented)

- Push notification delivery integration (FCM/APNs adapters) — LLD §8
- Suppression list management endpoints — LLD §9
- Notification-jobs consumer for outbox polling (currently stub)
- Coverage from 92.9% → 98% (scan-loop error branches require pgmock)
