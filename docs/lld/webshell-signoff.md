# Notification Inbox Route Change — Web-shell / Frontend Team

| Field | Value |
|---|---|
| Date | 2026-12-10 |
| Raised by | Sharmila Dayalan — Notification domain |
| Addressed to | Web-shell / Frontend team (C-IAM-13 owner) |

---

## Background

The notification inbox route used by the web-shell has been updated to a versioned URL as part of the `notification-api` release. The old unversioned route is not available in the new service.

---

## What changed

| | Old (removed) | New (active) |
|---|---|---|
| URL | `GET /notifications` | `GET /api/v1/notifications` |
| User identity | `?user_id=:id` in query param | `x-user-id` from gateway header (JWT) |
| Unread filter | `?unread=true` | `?unread=true` (same) |
| Additional filters | none | `category`, `cursor`, `limit` available |

The old URL is not registered. Calling it will return `410 Gone`.

---

## What will be affected

The **unread notification badge** in the web-shell reads from this endpoint. If the call site still points to the old URL, the badge will fail after `notification-api` is first deployed.

---

## What the web-shell team needs to do

1. Check the call site in your codebase — confirm whether it is calling `GET /notifications` or `GET /api/v1/notifications`.
2. If still on the old URL, update it to `GET /api/v1/notifications?unread=true` before `notification-api` first deploys.
3. Remove the `user_id` query param — user identity comes from the JWT via the gateway, not from the query string.
4. Confirm to the notification team once verified.
