# Slack OAuth install failures

**Alert:** `NotificationAPISlackInstallFailed` (SEV-3: > 3 failed installs in 30 m, T-5). The Slack OAuth callback (`GET /integrations/slack/callback`) failed to complete the install flow.

The counter `notification_api_slack_install_total{outcome="failed"}` increments when T-5 returns any non-redirect error.

1. Find the failing step from the structured logs (look for `GET /integrations/slack/callback` with a non-302 status):
   - `400 invalid_state` → the state token expired (600 s TTL) or was already consumed (single-use). The admin should restart the install flow (T-4).
   - `409 already_installed` → a concurrent install completed first. No action needed; the tenant is already connected.
   - `502 slack_oauth_failed` → Slack's token exchange endpoint returned an error. Check the Slack API status page and the error detail in the log.
   - `502 openbao_unavailable` → OpenBao KV write failed. Check OpenBao pod health and connectivity.

2. For `slack_oauth_failed`:
   - Verify `SLACK_CLIENT_ID` and `SLACK_CLIENT_SECRET` in the pod's Secret match the Slack app's OAuth credentials.
   - Check whether the `redirect_uri` in the Slack app console matches `https://api.bcbpsolutions.com/integrations/slack/callback`.

3. For `openbao_unavailable`:
   - Check OpenBao pod health in the `platform` namespace.
   - The Slack token was **not** stored; the `chat_integrations` row was **not** inserted. The admin can retry by restarting the install flow (T-4) — the OpenBao write will be retried on the next attempt.

4. If the alert is caused by a Slack API outage, it will resolve once Slack recovers. No data is in an inconsistent state since the install is transactional (OpenBao write before DB insert).
