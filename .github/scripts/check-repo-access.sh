#!/usr/bin/env bash
# NOT-OPS-2 (LLD §3.2): the notification data model (notifications,
# notification_deliveries, push_devices, chat_integrations, chat_user_links,
# tenant_notification_settings) belongs to internal/repo. No hand-written SQL
# may read or write these tables outside the repo layer, migrations, or tests
# (which assert on them directly).
set -euo pipefail
cd "$(dirname "$0")/../.."

tables='(notifications|notification_deliveries|push_devices|chat_integrations|chat_user_links|tenant_notification_settings)'

# Any statement form, optionally schema-qualified or quoted:
# INSERT INTO / UPDATE / DELETE FROM / FROM / JOIN / TRUNCATE [TABLE] /
# COPY / ALTER TABLE / LOCK [TABLE] / MERGE INTO / REFERENCES.
verbs='(insert[[:space:]]+into|update|delete[[:space:]]+from|from|join|truncate([[:space:]]+table)?|copy|alter[[:space:]]+table|lock([[:space:]]+table)?|merge[[:space:]]+into|references)'

bad=$(grep -rniE --include='*.go' \
  "${verbs}[[:space:]]+(only[[:space:]]+)?(\"?[a-z_]+\"?\.)?\"?${tables}\b" . \
  | grep -v '/migrations/' \
  | grep -v '^\./test/' \
  | grep -v '_test\.go:' \
  | grep -v '^\./internal/adapter/outbound/postgres/' \
  | grep -v '^\./internal/core/domain/' \
  | grep -v ':[[:space:]]*//' \
  || true)

if [ -n "$bad" ]; then
  echo "NOT-OPS-2 violation: direct SQL on a notification data model table outside internal/adapter/outbound/postgres:"
  echo "$bad"
  exit 1
fi
echo "NOT-OPS-2: notifications, deliveries, push_devices, chat_integrations and settings only through internal/adapter/outbound/postgres"
