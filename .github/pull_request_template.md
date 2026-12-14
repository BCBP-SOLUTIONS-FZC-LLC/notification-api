## Description

What changes and why. Name the LLD sections implemented or changed.

**LLD:** §… · **Revision:** rev … (or "no design change")
**Invariants touched:** `NOT-OPS-…` / `NT-…` / `DL-…` / `PD-…` / `CI-…`

---

## Type of change
- [ ] Bug fix
- [ ] New feature (in the LLD)
- [ ] Refactor (no behaviour change)
- [ ] Documentation / LLD only
- [ ] Tests only
- [ ] Provider adapter change (Slack HMAC, Teams JWT, OpenBao)
- [ ] Breaking change (route, error code, env var — VERSIONING.md)

---

## Testing
- [ ] `make ci` passes (fmt-check, vet, lint, guards, test-ci, build)
- [ ] `make test-ci` passes when Postgres, Valkey, or a provider adapter changed
- [ ] Coverage ≥ 87% over internal/ — run `make test-ci && make cover-func`
- [ ] Every touched invariant has a test whose name contains its ID

---

## Correctness and security
- [ ] Tenant identity comes only from `x-tenant-id` / `x-user-id` gateway headers — never from request body (`API-1`)
- [ ] RLS GUC (`app.tenant_id`) is set via `pgcommon.SetTenantGUC` before every query (`RLS-1`)
- [ ] DB write and outbox enqueue commit in the same `RunInTx` (`OB-1`)
- [ ] No SQLSTATE literal or hand-written session setting outside `platform-pgcommon` (`NOT-OPS-1`)
- [ ] No raw SQL on notification data-model tables outside `internal/repo/` (`NOT-OPS-2`)
- [ ] Provider callback: HMAC/JWT verified before any DB access; timestamp window enforced (`CB-1`, `CB-2`)
- [ ] OAuth state tokens are single-use (DEL before use, TTL 600 s) — no replay (`T-5`, `T-9`)

## Contracts
- [ ] Route changes: `routes.go` updated; error codes match LLD §17
- [ ] Outbox shape: `notifevents.NewNotification*()` constructor used; shape matches notification-common
- [ ] `notification_api_*` metrics: any new counter added to `internal/metrics/metrics.go` and `.metricslint.yaml`

## Database
- [ ] No migration in this PR — migrations are owned by `notification-common`
- [ ] New queries include the partition key (`created_at`) in every `WHERE` clause (`NT-2`, `DL-3`)

## Documentation
- [ ] `CHANGELOG.md` `[Unreleased]` — dated entry naming the LLD revision

---

## Deployment notes

## Related issue
Closes #
