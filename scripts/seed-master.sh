#!/usr/bin/env bash
# seed-master.sh — Manual-testing seed for notification-api.
#
# Idempotent: re-running is safe (ON CONFLICT DO NOTHING / DO UPDATE).
# Connects as notification_migrator (BYPASSRLS) so RLS policies are
# bypassed and SET app.tenant_id is not required.
#
# Usage:
#   ./scripts/seed-master.sh                     # uses DB_URL from .env
#   NOTIF_DSN=postgres://... ./scripts/seed-master.sh
#
# Prerequisites:
#   make docker-up     (Postgres + Valkey + OpenBao running)
#   make migrate       (schema applied)
#   make run           (service on :8080 — only needed for section 7, push devices)
#
# After seeding, verify with:
#   psql "$NOTIF_DSN" -c "SELECT tenant_id, count(*) FROM notifications GROUP BY 1;"
set -euo pipefail

# ── DSN ──────────────────────────────────────────────────────────────────────
if [[ -f "$(dirname "$0")/../.env" ]]; then
  set -a && source "$(dirname "$0")/../.env" && set +a
fi

NOTIF_DSN="${NOTIF_DSN:-postgres://notification_migrator:devpassword@localhost:5535/notification?sslmode=disable}"
BASE="${BASE:-http://localhost:8080}"

psql() { command psql -v ON_ERROR_STOP=1 "$NOTIF_DSN" "$@"; }

echo "==> Seeding notification-api test data"
echo "    DSN : $NOTIF_DSN"
echo "    BASE: $BASE"
echo ""

# ── Fixed UUIDs ───────────────────────────────────────────────────────────────
# Tenants — one per feature group so tests never contaminate each other.
T_INBOX="aabb0001-0001-0001-0001-000000000001"   # inbox / unread / mark-read / archive
T_PUSH="aabb0002-0001-0001-0001-000000000002"    # push devices
T_CHAT="aabb0003-0001-0001-0001-000000000003"    # chat links (relink / confirm / unlink)
T_SET="aabb0004-0001-0001-0001-000000000004"     # tenant notification settings
T_SLACK="aabb0005-0001-0001-0001-000000000005"   # Slack integration
T_TEAMS="aabb0006-0001-0001-0001-000000000006"   # Teams integration
T_OP="aabb0007-0001-0001-0001-000000000007"      # operator (preview / resend / suppression)
T_SYS="aabb0008-0001-0001-0001-000000000008"     # system-send idempotency tests

# Users
OWNER="bbbb0001-0001-0001-0001-000000000001"     # tenant_owner  (all tenants)
ADMIN="bbbb0002-0001-0001-0001-000000000002"     # tenant_admin  (settings / integrations)
MEMBER="bbbb0003-0001-0001-0001-000000000003"    # plain member
SYS_USER="00000000-0000-0000-0000-000000000001"  # platform_operator / system caller
NIL_UUID="00000000-0000-0000-0000-000000000000"  # nil UUID (404 / security tests)

# Notification IDs
NOTIF_UNREAD_1="cccc0001-0001-0001-0001-000000000001"  # unread — for mark-read / archive
NOTIF_UNREAD_2="cccc0002-0001-0001-0001-000000000002"  # unread — mark-all-read target
NOTIF_UNREAD_3="cccc0003-0001-0001-0001-000000000003"  # unread — mark-all-read target
NOTIF_READ_1="cccc0004-0001-0001-0001-000000000004"    # already read   — idempotency test
NOTIF_ARCHIVED_1="cccc0005-0001-0001-0001-000000000005" # already archived — idempotency
NOTIF_OTHER_USER="cccc0006-0001-0001-0001-000000000006" # belongs to MEMBER — cross-user 404
NOTIF_OP_1="cccc0007-0001-0001-0001-000000000007"      # operator preview / resend target
NOTIF_SYS_1="cccc0008-0001-0001-0001-000000000008"     # idempotency key target (system-send)

# Source event IDs (idempotency keys for notifications)
EVT_UNREAD_1="dddd0001-0001-0001-0001-000000000001"
EVT_UNREAD_2="dddd0002-0001-0001-0001-000000000002"
EVT_UNREAD_3="dddd0003-0001-0001-0001-000000000003"
EVT_READ_1="dddd0004-0001-0001-0001-000000000004"
EVT_ARCHIVED_1="dddd0005-0001-0001-0001-000000000005"
EVT_OTHER_USER="dddd0006-0001-0001-0001-000000000006"
EVT_OP_1="dddd0007-0001-0001-0001-000000000007"
EVT_SYS_1="dddd0008-0001-0001-0001-000000000008"

# Delivery IDs (for T12 / O02)
DELIVERY_1="eeee0001-0001-0001-0001-000000000001"  # email delivery — delivery status
DELIVERY_2="eeee0002-0001-0001-0001-000000000002"  # slack delivery — resend target

# Chat integration IDs
SLACK_INTEGRATION="ffff0001-0001-0001-0001-000000000001"
TEAMS_INTEGRATION="ffff0002-0001-0001-0001-000000000002"
CHAT_INTEGRATION_FOR_LINK="ffff0003-0001-0001-0001-000000000003" # T_CHAT tenant's Slack

# Chat user link IDs
LINK_CONFIRMED="cafe0001-0001-0001-0001-000000000001"  # confirmed → relink / unlink tests
LINK_PENDING="cafe0002-0001-0001-0001-000000000002"    # matched  → confirm tests
LINK_TEAMS="cafe0003-0001-0001-0001-000000000003"      # confirmed Teams link

# Push device IDs (seeded via API in section 7)
DEVICE_ANDROID="dada0001-0001-0001-0001-000000000001"
DEVICE_IOS="dada0002-0001-0001-0001-000000000002"

# ── 0. Partition ensure ───────────────────────────────────────────────────────
# notifications and notification_deliveries are monthly-partitioned.
# Ensure current month + next month exist so seed rows land in a valid partition.
echo "==> 0. Ensuring partitions for current and next month"
psql <<SQL
SELECT partition_ensure(date_trunc('month', now())::date);
SELECT partition_ensure((date_trunc('month', now()) + interval '1 month')::date);
SQL

# ── 1. Notifications (inbox tenant) ──────────────────────────────────────────
# Covers: U01-xx (list), U03-xx (unread count), U04-xx (mark read),
#         U05-xx (mark-all-read), U06-xx (archive), O01-xx (operator preview).
echo "==> 1. Seeding notifications (T_INBOX + T_OP tenants)"
psql <<SQL
INSERT INTO notifications
  (id, tenant_id, user_id, type_code, urgency, source_event_id, collapse_key,
   title, body, deep_link, created_at, read_at, archived_at)
VALUES
  -- Unread notification 1 — primary mark-read + archive target (U04-01, U06-01)
  ('$NOTIF_UNREAD_1', '$T_INBOX', '$OWNER',
   'tenant.integration_broken', 'high',
   '$EVT_UNREAD_1', 'tenant.integration_broken:$T_INBOX',
   'Integration alert', 'Your Slack integration needs attention.',
   'http://localhost:3000/settings/integrations',
   '2026-12-15 10:00:00+00', NULL, NULL),

  -- Unread notification 2 — mark-all-read target (U05-01)
  ('$NOTIF_UNREAD_2', '$T_INBOX', '$OWNER',
   'work.task_assigned', 'normal',
   '$EVT_UNREAD_2', 'work.task_assigned:task-001',
   'Task assigned to you', 'You have been assigned tender review.',
   'http://localhost:3000/work/tasks/task-001',
   '2026-12-15 10:05:00+00', NULL, NULL),

  -- Unread notification 3 — additional for list / unread-count (U01-01, U03-01)
  ('$NOTIF_UNREAD_3', '$T_INBOX', '$OWNER',
   'work.approval_needed', 'critical',
   '$EVT_UNREAD_3', 'work.approval_needed:task-002',
   'Approval needed', 'Tender #002 is waiting for your approval.',
   'http://localhost:3000/work/tasks/task-002',
   '2026-12-15 10:08:00+00', NULL, NULL),

  -- Already-read notification — idempotency test (U04-02)
  ('$NOTIF_READ_1', '$T_INBOX', '$OWNER',
   'access.role_granted', 'normal',
   '$EVT_READ_1', 'access.role_granted:$OWNER',
   'Role granted', 'You have been granted the tenant_admin role.',
   'http://localhost:3000/settings/team',
   '2026-12-15 09:00:00+00', '2026-12-15 09:30:00+00', NULL),

  -- Already-archived notification — idempotency test (U06-02)
  ('$NOTIF_ARCHIVED_1', '$T_INBOX', '$OWNER',
   'tenant.created', 'normal',
   '$EVT_ARCHIVED_1', 'tenant.created:$T_INBOX',
   'Tenant created', 'Welcome to XpertPMS.',
   'http://localhost:3000/dashboard',
   '2026-12-15 08:00:00+00', '2026-12-15 08:30:00+00', '2026-12-15 08:45:00+00'),

  -- Cross-user notification (belongs to MEMBER, not OWNER) — 404 test (U04-04, U06-04)
  ('$NOTIF_OTHER_USER', '$T_INBOX', '$MEMBER',
   'work.task_assigned', 'normal',
   '$EVT_OTHER_USER', 'work.task_assigned:task-003',
   'Task assigned', 'A task was assigned to another user.',
   'http://localhost:3000/work/tasks/task-003',
   '2026-12-15 10:03:00+00', NULL, NULL),

  -- Operator tenant notification — preview + resend target (O01-01, O02-01)
  ('$NOTIF_OP_1', '$T_OP', '$OWNER',
   'tenant.integration_broken', 'high',
   '$EVT_OP_1', 'tenant.integration_broken:$T_OP',
   'Integration broken', 'Teams bot was uninstalled.',
   'http://localhost:3000/settings/integrations',
   '2026-12-15 10:00:00+00', NULL, NULL)
ON CONFLICT (source_event_id, user_id, type_code, created_at) DO NOTHING;
SQL

# ── 2. Notification deliveries ────────────────────────────────────────────────
# Covers: T12-xx (delivery status), O02-xx (operator resend).
echo "==> 2. Seeding notification_deliveries (T_OP tenant)"
psql <<SQL
INSERT INTO notification_deliveries
  (id, tenant_id, notification_id, notification_created_at,
   channel, target_ref, status, attempt_count, created_at, updated_at)
VALUES
  -- Email delivery in 'sent' state — T12-01 happy path
  ('$DELIVERY_1', '$T_OP', '$NOTIF_OP_1',
   '2026-12-15 10:00:00+00',
   'email', 'user:$OWNER', 'sent', 1, '2026-12-15 10:00:05+00', '2026-12-15 10:00:10+00'),

  -- Slack delivery in 'failed' state — O02-01 resend target
  ('$DELIVERY_2', '$T_OP', '$NOTIF_OP_1',
   '2026-12-15 10:00:00+00',
   'slack', 'chan:$SLACK_INTEGRATION', 'failed', 3, '2026-12-15 10:00:05+00', '2026-12-15 10:05:00+00')
ON CONFLICT DO NOTHING;
SQL

# ── 3. Tenant notification settings ──────────────────────────────────────────
# Covers: T01-xx (GET), T02-xx (PUT).
# allowed_channels must include 'in_app' (schema CHECK constraint).
echo "==> 3. Seeding tenant_notification_settings"
psql <<SQL
INSERT INTO tenant_notification_settings (tenant_id, allowed_channels, external_content_level, record_version, updated_by)
VALUES
  -- T_SET: all channels enabled — T01-01 happy path, T02-xx mutation tests
  ('$T_SET',   ARRAY['in_app','email','slack','teams']::notif_channel[], 'standard', 1, '$ADMIN'),
  -- T_INBOX: in_app + email — needed for delivery-status tenant (T12)
  ('$T_INBOX', ARRAY['in_app','email']::notif_channel[], 'standard', 1, '$ADMIN'),
  -- T_OP: all channels — operator tests
  ('$T_OP',   ARRAY['in_app','email','slack','teams']::notif_channel[], 'standard', 1, '$SYS_USER'),
  -- T_SLACK: in_app + slack — Slack integration tenant
  ('$T_SLACK', ARRAY['in_app','email','slack']::notif_channel[], 'standard', 1, '$ADMIN'),
  -- T_TEAMS: in_app + teams — Teams integration tenant
  ('$T_TEAMS', ARRAY['in_app','email','teams']::notif_channel[], 'standard', 1, '$ADMIN'),
  -- T_CHAT: in_app + slack — chat link tenant (Slack relink / confirm / unlink)
  ('$T_CHAT',  ARRAY['in_app','slack']::notif_channel[], 'standard', 1, '$OWNER'),
  -- T_SYS: in_app — system-send idempotency tenant
  ('$T_SYS',  ARRAY['in_app','email']::notif_channel[], 'standard', 1, '$SYS_USER')
ON CONFLICT (tenant_id) DO UPDATE
  SET allowed_channels       = EXCLUDED.allowed_channels,
      external_content_level = EXCLUDED.external_content_level;
SQL

# ── 4. Chat integrations ──────────────────────────────────────────────────────
# Covers: T03-xx (list integrations), T04-xx (Slack install),
#         T07-xx (Slack uninstall), T08-xx (Teams install), T11-xx (Teams uninstall),
#         U10-xx (relink), U11-xx (confirm), U12-xx (unlink).
echo "==> 4. Seeding chat_integrations (Slack + Teams)"
psql <<SQL
INSERT INTO chat_integrations
  (id, tenant_id, provider, external_tenant_id, secret_path, default_channel_ref, state, installed_by, installed_at)
VALUES
  -- Slack integration for T_SLACK tenant — T07 uninstall / T06 set-channel targets
  ('$SLACK_INTEGRATION', '$T_SLACK', 'slack',
   'T-SLACK-WORKSPACE-001', 'secret/notification/slack/$T_SLACK', 'C-GENERAL-001',
   'active', '$ADMIN', now() - interval '7 days'),

  -- Teams integration for T_TEAMS tenant — T11 uninstall / T10 set-channel targets
  ('$TEAMS_INTEGRATION', '$T_TEAMS', 'teams',
   'teams-tenant-001', 'secret/notification/teams/$T_TEAMS', NULL,
   'active', '$ADMIN', now() - interval '5 days'),

  -- Slack integration for T_CHAT tenant — chat link relink / confirm / unlink
  ('$CHAT_INTEGRATION_FOR_LINK', '$T_CHAT', 'slack',
   'T-CHAT-WORKSPACE-001', 'secret/notification/slack/$T_CHAT', NULL,
   'active', '$OWNER', now() - interval '3 days')
ON CONFLICT (tenant_id, provider) DO UPDATE
  SET external_tenant_id = EXCLUDED.external_tenant_id,
      state              = EXCLUDED.state;
SQL

# ── 5. Chat user links ────────────────────────────────────────────────────────
# Covers: U10-xx (relink), U11-xx (confirm), U12-xx (unlink).
echo "==> 5. Seeding chat_user_links"
psql <<SQL
INSERT INTO chat_user_links
  (id, tenant_id, user_id, integration_id, external_user_id, conversation_ref, status, updated_at)
VALUES
  -- Confirmed Slack link for OWNER in T_CHAT — relink (U10-01) + unlink (U12-01) targets
  ('$LINK_CONFIRMED', '$T_CHAT', '$OWNER',
   '$CHAT_INTEGRATION_FOR_LINK', 'U-SLACK-OWNER-001',
   '{"channel_id": "D-DIRECT-001", "team_id": "T-CHAT-WORKSPACE-001"}'::jsonb,
   'confirmed', now() - interval '2 days'),

  -- Matched (pending) Slack link for MEMBER in T_CHAT — confirm (U11-01) target
  ('$LINK_PENDING', '$T_CHAT', '$MEMBER',
   '$CHAT_INTEGRATION_FOR_LINK', 'U-SLACK-MEMBER-001',
   NULL, 'matched', now() - interval '1 hour'),

  -- Confirmed Teams link for OWNER in T_TEAMS — unlink (U12-02) target
  ('$LINK_TEAMS', '$T_TEAMS', '$OWNER',
   '$TEAMS_INTEGRATION', 'teams-user-owner-001',
   '{"conversation_id": "19:conv-001@thread.v2"}'::jsonb,
   'confirmed', now() - interval '4 days')
ON CONFLICT (integration_id, user_id) DO UPDATE
  SET status     = EXCLUDED.status,
      updated_at = EXCLUDED.updated_at;
SQL

# ── 6. Email suppressions ─────────────────────────────────────────────────────
# Covers: O03-01 (lookup), O03-02 (not-found control), O03-03 (delete).
# address_hash is SHA-256 of HMAC(email, ADDR_HMAC_KEY). For local dev we
# insert a known raw SHA-256 so the lookup curl can pass the same hash.
# Format: \x<64 hex chars>
echo "==> 6. Seeding email_suppressions"
psql <<SQL
INSERT INTO email_suppressions (address_hash, reason, created_at)
VALUES
  -- test+suppressed@bcbpsolutions.com (sha256 placeholder — matches O03-01 curl)
  ('\x5468697320697320612073757070726573736564207465737420656d61696c20686173683132'::bytea, 'hard_bounce', now() - interval '5 days'),
  -- test+complaint@bcbpsolutions.com (sha256 placeholder — delete target O03-03)
  ('\x5468697320697320612073757070726573736564207465737420656d61696c20686173683234'::bytea, 'complaint', now() - interval '3 days')
ON CONFLICT (address_hash) DO NOTHING;
SQL

# ── 7. Push devices (seeded via API) ─────────────────────────────────────────
# Covers: U07-xx (register), U08-xx (delete).
# Uses the live service so the app generates IDs and validates inputs.
echo "==> 7. Seeding push devices via API (requires make run)"
if ! curl -sf "$BASE/healthz" > /dev/null 2>&1; then
  echo "    SKIP: service not reachable at $BASE — run 'make run' then re-seed section 7."
else
  # Android device — U07-01 happy path / U08-01 delete target
  DEVICE_ANDROID_RESP=$(curl -s -X POST "$BASE/api/v1/push-devices" \
    -H "Content-Type: application/json" \
    -H "x-user-id: $OWNER" \
    -H "x-tenant-id: $T_PUSH" \
    -H "x-tenant-roles: member" \
    -d '{"platform":"android","fcm_token":"seed-android-token-001","device_label":"Seed Android","app_version":"1.0.0"}')
  DEVICE_ANDROID_ID=$(echo "$DEVICE_ANDROID_RESP" | python3 -c "import sys,json; print(json.load(sys.stdin).get('id',''))" 2>/dev/null || true)
  echo "    Android device id: ${DEVICE_ANDROID_ID:-FAILED — $DEVICE_ANDROID_RESP}"

  # iOS device — U07-02 happy path
  DEVICE_IOS_RESP=$(curl -s -X POST "$BASE/api/v1/push-devices" \
    -H "Content-Type: application/json" \
    -H "x-user-id: $OWNER" \
    -H "x-tenant-id: $T_PUSH" \
    -H "x-tenant-roles: member" \
    -d '{"platform":"ios","fcm_token":"seed-ios-token-001","device_label":"Seed iPhone","app_version":"1.0.0"}')
  DEVICE_IOS_ID=$(echo "$DEVICE_IOS_RESP" | python3 -c "import sys,json; print(json.load(sys.stdin).get('id',''))" 2>/dev/null || true)
  echo "    iOS device id    : ${DEVICE_IOS_ID:-FAILED — $DEVICE_IOS_RESP}"

  # Web device — U07-03 happy path
  DEVICE_WEB_RESP=$(curl -s -X POST "$BASE/api/v1/push-devices" \
    -H "Content-Type: application/json" \
    -H "x-user-id: $OWNER" \
    -H "x-tenant-id: $T_PUSH" \
    -H "x-tenant-roles: member" \
    -d '{"platform":"web","fcm_token":"seed-web-token-001","device_label":"Chrome","app_version":"1.0.0"}')
  DEVICE_WEB_ID=$(echo "$DEVICE_WEB_RESP" | python3 -c "import sys,json; print(json.load(sys.stdin).get('id',''))" 2>/dev/null || true)
  echo "    Web device id    : ${DEVICE_WEB_ID:-FAILED — $DEVICE_WEB_RESP}"

  # Save IDs to .seed-ids so curl tests can reference them
  cat > "$(dirname "$0")/../.seed-ids" <<EOF
# Generated by seed-master.sh — source this before running curl tests.
DEVICE_ANDROID_ID="${DEVICE_ANDROID_ID}"
DEVICE_IOS_ID="${DEVICE_IOS_ID}"
DEVICE_WEB_ID="${DEVICE_WEB_ID}"
EOF
  echo "    Device IDs saved to .seed-ids"
fi

# ── 8. System-send seed (via API) ─────────────────────────────────────────────
# Seeds T_SYS tenant's notifications through the internal route.
# Covers: I01-02 (idempotency — same key twice returns 200 not 201).
echo "==> 8. Seeding system-send notification (T_SYS tenant, via API)"
if ! curl -sf "$BASE/healthz" > /dev/null 2>&1; then
  echo "    SKIP: service not reachable at $BASE"
else
  SYS_RESP=$(curl -s -o /dev/null -w "%{http_code}" -X POST "$BASE/internal/v1/notifications/system" \
    -H "Content-Type: application/json" \
    -d "{
      \"idempotency_key\": \"$EVT_SYS_1\",
      \"tenant_id\":       \"$T_SYS\",
      \"user_id\":         \"$OWNER\",
      \"type_code\":       \"tenant.integration_broken\",
      \"title\":           \"Seeded via system-send\",
      \"body\":            \"Idempotency key: $EVT_SYS_1\",
      \"subject_ref\":     {}
    }")
  echo "    system-send status: $SYS_RESP (expected 201 on first run, 200 on re-run)"
fi

# ── Summary ───────────────────────────────────────────────────────────────────
echo ""
echo "✅  Seed complete. Quick verification:"
echo "    psql \"\$NOTIF_DSN\" -c \"SELECT tenant_id, count(*) FROM notifications GROUP BY 1 ORDER BY 1;\""
echo ""
echo "Fixed identity reference (paste in your terminal before curl tests):"
echo ""
echo "  BASE=\"$BASE\""
echo "  OWNER=\"$OWNER\""
echo "  ADMIN=\"$ADMIN\""
echo "  MEMBER=\"$MEMBER\""
echo "  SYS_USER=\"$SYS_USER\""
echo "  NIL_UUID=\"$NIL_UUID\""
echo "  T_INBOX=\"$T_INBOX\""
echo "  T_PUSH=\"$T_PUSH\""
echo "  T_CHAT=\"$T_CHAT\""
echo "  T_SET=\"$T_SET\""
echo "  T_SLACK=\"$T_SLACK\""
echo "  T_TEAMS=\"$T_TEAMS\""
echo "  T_OP=\"$T_OP\""
echo "  T_SYS=\"$T_SYS\""
echo "  NOTIF_UNREAD_1=\"$NOTIF_UNREAD_1\""
echo "  NOTIF_READ_1=\"$NOTIF_READ_1\""
echo "  NOTIF_ARCHIVED_1=\"$NOTIF_ARCHIVED_1\""
echo "  NOTIF_OTHER_USER=\"$NOTIF_OTHER_USER\""
echo "  NOTIF_OP_1=\"$NOTIF_OP_1\""
echo "  DELIVERY_1=\"$DELIVERY_1\""
echo "  DELIVERY_2=\"$DELIVERY_2\""
echo "  SLACK_INTEGRATION=\"$SLACK_INTEGRATION\""
echo "  TEAMS_INTEGRATION=\"$TEAMS_INTEGRATION\""
echo "  LINK_CONFIRMED=\"$LINK_CONFIRMED\""
echo "  LINK_PENDING=\"$LINK_PENDING\""
echo "  LINK_TEAMS=\"$LINK_TEAMS\""
