# RLS violation detected

**Alert:** `NotificationAPIRLSViolations` (SEV-1). A query returned rows from a different tenant — tenant isolation may be broken. **Raise SEV-1 immediately.**

RLS violations are counted by `notifications_rls_violations_total{table}` (Tier 2, registered by `notification-common/pkg/notifmetrics`). A non-zero reading means the `rls_check_tenant()` trigger found a row whose `tenant_id` does not match `current_setting('app.tenant_id', true)`.

1. **Immediately page the security team** — a cross-tenant data leak is a security incident.

2. Find which table triggered the violation:
   ```
   sum by (table) (increase(notifications_rls_violations_total{service="notification-api"}[5m]))
   ```

3. Find the trace:
   - Look for `rls_violation` in the structured logs within the alert window.
   - The `traceId` in the log links to the request that triggered it.

4. Identify the route that sent a cross-tenant query:
   - Correlate the trace with the request path and the `tenant_id` from `x-tenant-id`.
   - Check whether the GUC bridge middleware (`internal/middleware/tenant.go`) failed to set `app.tenant_id` before the query.

5. Potential root causes:
   - `pgcommon.GUCSetFromContext` not set on the pool (check `cmd/server/main.go` pool config).
   - A transaction leaked across requests (PgBouncer `transaction` mode is required; check `PG_BOUNCER_MODE=true`).
   - A new query missing the GUC setup (check `RLS-1`, `RLS-2` in `docs/invariants-coverage.md`).

6. Mitigations: if cross-tenant data was returned to a user, escalate to data-protection and legal per the incident response procedure.
