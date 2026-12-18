# notification-api — Error Catalog

All error responses use `Content-Type: application/problem+json` (RFC 9457). Every response includes `type`, `title`, `status`, `detail`, `instance`, `code`, and `traceId`; tenant-scoped routes also include `tenantId`. Error codes are frozen once published (LLD §17). Errors are produced by **`platform-gincommon/v2`** (`AbortWithProblem`) — handlers must never construct problem bodies directly.

---

## 400 Bad Request

| Code | Meaning |
|---|---|
| `missing_field` | A required body field is absent (e.g. `fcm_token` on U-7, `record_version` on T-2). |
| `invalid_uuid` | A UUID in the path or body is malformed. |
| `invalid_limit` | `limit` is outside `[1, 100]` on U-1. |
| `invalid_cursor` | The pagination cursor is malformed or tampered. |
| `invalid_category` | `category` on U-1 is not one of `security \| billing \| usage \| work \| access \| account \| tenant`. |
| `invalid_platform` | Push device platform is not `android \| ios \| web` (U-7). |
| `invalid_provider` | `:provider` path param is not `slack \| teams` (U-10, U-11, U-12). |
| `in_app_required` | `allowed_channels` on T-2 does not include `in_app`; in-app notifications are mandatory. |
| `invalid_content_level` | `external_content_level` is not `standard`, `minimal`, or `null` (T-2). |
| `record_version_required` | T-2 body is missing `record_version` (required for optimistic concurrency). |
| `invalid_state` | OAuth `state` token not found in Valkey — expired, forged, or already used (T-5, T-9). |
| `invalid_type_code` | I-1 `type_code` is not in the catalog or not flagged `system_send: true`. |
| `request_too_old` | Slack Events API timestamp is more than 300 s old (CB-1 replay guard). |

---

## 401 Unauthorized

| Code | Meaning |
|---|---|
| `missing_identity_headers` | `x-tenant-id` or `x-user-id` is absent; the gateway failed to inject identity headers. |

---

## 403 Forbidden

| Code | Meaning |
|---|---|
| `insufficient_role` | The caller is authenticated but lacks the required tenant role (`tenant_admin` or `tenant_owner` on T-*, `platform_operator` on O-*). |
| `invalid_signature` | Slack HMAC-SHA256 signature verification failed (CB-1). |

---

## 404 Not Found

| Code | Meaning |
|---|---|
| `notification_not_found` | The notification row does not exist under RLS for this `(tenant_id, user_id)` (U-4, U-5). |
| `delivery_not_found` | The delivery row does not exist for this operator resend (O-2). |

---

## 409 Conflict

| Code | Meaning |
|---|---|
| `already_installed` | The tenant already has an active Slack or Teams integration (T-5, T-9). |
| `version_conflict` | The `record_version` in T-2 is stale — another update committed first. Re-read and retry. |
| `link_not_matched` | U-11 (`confirm`) requires the link to be in `matched` status; current status is not `matched`. |
| `delivery_not_resendable` | O-2 (`resend`) requires delivery `status IN ('failed', 'cancelled')`; current status is not resendable. |
| `integration_not_installed` | U-10 (`relink`) requires an active integration for the provider; none exists for this tenant. |

---

## 415 Unsupported Media Type

| Code | Meaning |
|---|---|
| `unsupported_media_type` | Request `Content-Type` is not `application/json` on a mutating method. |

---

## 500 Internal Server Error

| Code | Meaning |
|---|---|
| `internal_error` | An unexpected error occurred. The `traceId` correlates the log entry. No internal detail is exposed. |

---

## 502 Bad Gateway

| Code | Meaning |
|---|---|
| `slack_oauth_failed` | Slack OAuth token exchange returned an error (T-5). |
| `openbao_unavailable` | OpenBao KV write failed during Slack install (T-5). The admin should retry by restarting the OAuth flow. |

---

## 503 Service Unavailable

| Code | Meaning |
|---|---|
| `dependency_unavailable` | A required downstream service (User Profile on U-9) is unreachable. Apply exponential back-off and retry. |

---

## Response shape

```json
{
  "type":     "https://errors.bcbpsolutions.com/notification/notification-not-found",
  "title":    "Notification not found",
  "status":   404,
  "detail":   "Notification 550e8400-e29b-41d4-a716-446655440000 not found.",
  "instance": "/api/v1/notifications/550e8400-e29b-41d4-a716-446655440000/read",
  "code":     "notification_not_found",
  "traceId":  "4bf92f3577b34da6a3ce929d0e0e4736",
  "tenantId": "d290f1ee-6c54-4b01-90e6-d701748f0851"
}
```

---

## Implementation notes

- All error formatting, `Content-Type: application/problem+json`, `traceId`/`tenantId`/`instance` enrichment, structured error logging, and panic recovery are handled by **`platform-gincommon/v2`**. Handlers call `gincommon.AbortWithProblem` only via the port; they never construct a problem body directly (guard: `NOT-OPS-1`, `check-problem-details`).
- Error codes use `snake_case` (notification-api convention), not `SCREAMING_SNAKE_CASE` (billing convention) — consistent with LLD §17.
