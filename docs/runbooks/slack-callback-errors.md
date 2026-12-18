# Slack Events API callback errors

**Alert:** `NotificationAPISlackCallbackErrors` (SEV-3: > 5 errors in 15 m, CB-1). The Slack Events API requires a `200` within 3 seconds for every event; persistent errors cause Slack to retry and eventually disable the event subscription.

1. Break down by `event_type` and `outcome`:
   ```
   sum by (event_type, outcome) (
     rate(notification_api_callback_total{service="notification-api",provider="slack"}[5m])
   )
   ```
   - `outcome="rejected"` → signature verification failed. Check `SLACK_SIGNING_SECRET` in the pod's Secret and the Slack platform status page.
   - `outcome="error"` → internal processing error. Check structured logs for the failing `event_type`.

2. For `app_uninstalled` / `tokens_revoked` errors:
   - Check OpenBao connectivity (the uninstall path deletes the Slack bot token from OpenBao KV).
   - Check database connectivity (the uninstall commits a `chat_integrations` update and delivery cancellations in one transaction).

3. For signature failures:
   - Verify `SLACK_SIGNING_SECRET` matches the value in the Slack app's Basic Information page.
   - Check the pod's clock drift: the timestamp guard is 300 s.

4. If errors are transient (< 5% rate), Slack will retry. If they persist, check whether the Slack API is publishing events to an IP/port blocked by the NetworkPolicy.
