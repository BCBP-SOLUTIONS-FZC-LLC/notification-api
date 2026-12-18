# Teams admin-consent install failures

**Alert:** `NotificationAPITeamsInstallFailed` (SEV-3: > 3 failed installs in 30 m, T-9). The Teams admin-consent callback (`GET /integrations/teams/callback`) failed to complete the install flow.

The counter `notification_api_teams_install_total{outcome="failed"}` increments when T-9 returns any non-redirect error.

1. Find the failing step from the structured logs (look for `GET /integrations/teams/callback` with a non-302 status):
   - `400 invalid_state` → the state token expired (600 s TTL) or was already consumed. The admin should restart the install flow (T-8).
   - `409 already_installed` → a concurrent install completed first. No action needed.
   - Redirect to `?teams=consent_denied` → the Microsoft admin denied consent. This is not a system error; the admin must approve the Teams app in their Entra tenant.

2. For consent denials (not a system error):
   - Instruct the tenant admin to approve the app in Microsoft Entra admin center → Enterprise Applications → find "XpertPMS Notifications" → Grant admin consent.
   - The state token is consumed on denial; the admin must restart the install flow (T-8) after granting consent.

3. For `invalid_state` errors:
   - Verify Valkey connectivity and the `SLACK_STATE_SECRET` (shared between Slack and Teams state tokens).
   - If Valkey was restarted, in-flight state tokens are lost; the admin must restart the install flow.

4. For unexpected 5xx errors:
   - Check database connectivity — the Teams install commits a `chat_integrations` INSERT.
   - Verify `TEAMS_BOT_APP_ID` matches the Microsoft Azure Bot registration app ID.
