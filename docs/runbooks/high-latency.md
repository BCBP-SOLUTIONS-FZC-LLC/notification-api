# HTTP latency high

**Alert:** `NotificationAPIHighLatency` (SEV-3: p99 > 500 ms over 5 m). SLO path: U-1 inbox list ≤ 100 ms p99, U-3 unread count ≤ 30 ms p99 (LLD §5.4).

1. Break down by route:
   ```
   histogram_quantile(0.99,
     sum by (path, le) (
       rate(platform_http_request_duration_seconds_bucket{service="notification-api"}[5m])
     )
   )
   ```

2. For U-3 (unread count):
   - Check Valkey cache hit rate: `job:notification_api_cache_hit_rate5m`. A low hit rate forces every request through SQL (index `idx_notif_unread`).
   - Check Valkey latency and connectivity from the pod.

3. For U-1 (inbox list):
   - Check index `idx_notif_inbox` utilisation. Slow scans indicate the partition key `created_at` is missing from the query or Postgres autovacuum is falling behind.
   - Check pool connection wait time: `platform_db_pool_pending_connections`.

4. For T-5 / T-9 (OAuth callbacks) or CB-1 / CB-2 (provider callbacks):
   - Latency on these routes is bounded by external calls to Slack/Teams. Check the provider status page.

5. If database latency is the root cause, check for lock contention and long-running transactions in `pg_stat_activity`.
