# Teams Bot Framework callback errors

**Alert:** `NotificationAPITeamsCallbackErrors` (SEV-3: > 5 errors in 15 m, CB-2). The Teams Bot Framework callback (`POST /hooks/teams/messages`) receives `conversationUpdate` events and stores the conversation reference used by the dispatcher for proactive messages.

1. Break down by `event_type` and `outcome`:
   ```
   sum by (event_type, outcome) (
     rate(notification_api_callback_total{service="notification-api",provider="teams"}[5m])
   )
   ```
   - `outcome="rejected"` → Bot Framework JWT verification failed. Check `TEAMS_BOT_APP_ID` and the Microsoft Bot Framework JWT signing keys.
   - `outcome="error"` → internal processing error. Check structured logs for root cause.

2. For JWT rejection:
   - The validator fetches the Bot Framework JWKS from `https://login.botframework.com/v1/.well-known/openidconfiguration` on first use and caches the keys. A network failure at key refresh can cause transient rejections. Check the pod's HTTPS egress to `login.botframework.com` (NetworkPolicy egress: port 443, public CIDRs).
   - Verify `TEAMS_BOT_APP_ID` matches the Microsoft Azure Bot registration.

3. For `conversationUpdate` processing errors:
   - The handler writes `chat_user_links.conversation_ref` (Bot Framework `ConversationReference` JSON). Check database connectivity and the Postgres error log.
   - Verify the conversation reference schema matches LLD §4.3.5 — required fields: `serviceUrl`, `bot.id`, `conversation.id`, `channelId`.

4. If Teams keeps retrying, missing callbacks will be caught when the user's next Teams message triggers a new `conversationUpdate`.
