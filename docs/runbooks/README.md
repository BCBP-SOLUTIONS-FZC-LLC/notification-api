# notification-api runbooks

Operational runbooks for `notification-api` (LLD §20). Every alert in
`deploy/monitoring/app-alerts.yml` links to one of these pages (`runbook_url`).

| Alert / situation | Severity | Runbook |
|---|---|---|
| `NotificationAPIHighErrorRate` | SEV-2 | [high-error-rate.md](high-error-rate.md) |
| `NotificationAPIHighLatency` | SEV-3 | [high-latency.md](high-latency.md) |
| `NotificationAPISlackCallbackErrors` | SEV-3 | [slack-callback-errors.md](slack-callback-errors.md) |
| `NotificationAPITeamsCallbackErrors` | SEV-3 | [teams-callback-errors.md](teams-callback-errors.md) |
| `NotificationAPIRLSViolations` | SEV-1 | [rls-violations.md](rls-violations.md) |
| `NotificationAPIAuditLogFailures` | SEV-3 | [audit-log-failures.md](audit-log-failures.md) |
| `NotificationAPISlackInstallFailed` | SEV-3 | [slack-install-failures.md](slack-install-failures.md) |
| `NotificationAPITeamsInstallFailed` | SEV-3 | [teams-install-failures.md](teams-install-failures.md) |
| `NotificationAPIAvailabilityBurnRateFast` / `…Slow` | SEV-2 / SEV-3 | [slo-burn.md](slo-burn.md) |

Conventions:
- `O-*` routes require the caller to hold `platform_operator` in `x-tenant-roles` and answer `403` until `OPERATOR_PATH_LIVE=true` (IAM OP-G1–OP-G3; not yet enabled).
- Provider callbacks (`CB-1`, `CB-2`) are unauthenticated at the gateway — Slack HMAC and Teams Bot Framework JWT are the only admission gate.
- RLS violations (`NotificationAPIRLSViolations`) are SEV-1 and require immediate escalation; they indicate a potential tenant isolation breach.
