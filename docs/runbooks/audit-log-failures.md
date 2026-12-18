# Audit log write failures

**Alert:** `NotificationAPIAuditLogFailures` (SEV-3: > 10 failures in 15 m). Audit log writes (AL-5) are best-effort — a failure must never block the caller. The alert fires only when the IAM Audit Log service is persistently unreachable.

Affected paths:
- T-2 `PUT /api/v1/tenant/notification-settings` → `config.tenant_setting.changed`
- O-3 `DELETE /api/v1/operator/email-suppressions` → `email.suppression_removed`

1. Check the IAM Audit Log service health:
   ```
   # From the notification-api pod
   curl -s http://iam-audit-log.iam.svc.cluster.local:8080/healthz
   ```

2. Check network connectivity — the NetworkPolicy on `notification-api` admits egress to `iam-audit-log` on port 8080. If the audit log pod was restarted or moved, DNS may need a moment to converge.

3. Check the Kubernetes pod and service status of `iam-audit-log` in the `iam` namespace.

4. The business operation (settings update or suppression remove) **succeeded** — only the audit entry is missing. The IAM team should be informed so they can verify the missing entries or replay them from logs if their audit service has a catch-up path.

5. Once the Audit Log service is healthy, the alert will resolve automatically. Future calls will succeed; there is no retry for past failures.
