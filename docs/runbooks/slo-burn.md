# Availability error budget burning

**Alerts:**
- `NotificationAPIAvailabilityBurnRateFast` (SEV-2: 1-hour error ratio × 14.4 × SLO budget for 5 m — exhausts budget in ~2 h).
- `NotificationAPIAvailabilityBurnRateSlow` (SEV-3: 6-hour error ratio × 6 × SLO budget for 30 m — exhausts budget in ~5 days).

SLO: 99.9% of requests without a 5xx over 30 days (error budget: 43.8 min/month). Source: `deploy/monitoring/slo-rules.yml`.

1. Find the failing routes:
   ```
   sum by (path, method, status) (
     rate(platform_http_requests_total{service="notification-api",status=~"5.."}[5m])
   )
   ```

2. Read the error `code` from the structured logs for those routes. Common root causes:
   - `internal_error` → a defect; roll back the last deploy if the error started with it.
   - `dependency_unavailable` → User Profile (U-9) unreachable; check `iam-user-profile` pod health.
   - `openbao_unavailable` → OpenBao KV unreachable; affects Slack installs (T-5).
   - Database errors (`pgcommon.ErrDatabase`, pool exhaustion) → check `platform_db_pool_pending_connections{service="notification-api"}`.

3. Check dependency error rates:
   ```
   sum by (path) (
     rate(platform_http_requests_total{service="notification-api",status=~"5.."}[5m])
   )
   ```

4. Roll back procedure: if the error started with a recent deploy, roll back the image in the Helm release and re-run the migrate hook if schema changes were included.

5. The fast burn exhausts a month's budget in about two hours. Page until the error ratio is back below 0.1%.

See [high-error-rate.md](high-error-rate.md) for detailed per-route diagnosis.
