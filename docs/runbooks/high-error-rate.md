# HTTP 5xx error rate high

**Alert:** `NotificationAPIHighErrorRate` (SEV-2: > 1% 5xx over 5 m). SLO: 99.9% of requests without a 5xx over 30 days (`deploy/monitoring/slo-rules.yml`).

1. Find the failing routes:
   ```
   sum by (path, method, status) (
     rate(platform_http_requests_total{service="notification-api",status=~"5.."}[5m])
   )
   ```

2. Read the error `code` from the structured logs (`problem response` lines) for those routes:
   - `internal_error` → a defect; roll back the last deploy if the error started with it.
   - `dependency_unavailable` → User Profile (U-9) is unreachable ([dependency runbook](#)).
   - `openbao_unavailable` → OpenBao KV is unreachable; affects Slack installs (T-5). Check OpenBao pod health.
   - Database errors → check pool saturation (`platform_db_pool_acquired_connections{service="notification-api"}`) and Postgres health.

3. Check for a recent deploy: compare the timestamp of the alert onset with the last deployment and roll back if correlated.

4. The fast burn exhausts a month's budget in about two hours; page until the error ratio is below 0.1%.
   See [slo-burn.md](slo-burn.md) for the full SLO burn procedure.
