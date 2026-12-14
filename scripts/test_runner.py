#!/usr/bin/env python3
"""
notification-api automated test runner.

Exercises every route in LLD §5.3 against the running service and writes
results to an Excel workbook. Mirrors iam-org-membership/scripts/test_runner.py
in structure and style.

Usage:
    python3 scripts/test_runner.py

Prerequisites:
    make docker-up          (Postgres + Valkey running)
    make run                (service on :8080, schema migrated)

The script creates one tenant per top-level group so tests never contaminate
each other. All UUIDs are deterministic so re-runs overwrite previous rows.

Output:
    Testing/notification-api-results.xlsx   (created next to this repo)
"""

import json
import time
import uuid
import urllib.request
import urllib.error
from datetime import date
from pathlib import Path

try:
    import openpyxl
    from openpyxl.styles import PatternFill, Font, Alignment
    HAS_EXCEL = True
except ImportError:
    HAS_EXCEL = False
    print("openpyxl not installed — results printed to stdout only.")
    print("Install with: pip install openpyxl\n")

# ── Config ────────────────────────────────────────────────────────────────
BASE        = "http://localhost:8080"
EXCEL_PATH  = Path(__file__).parent.parent.parent / "Testing" / "notification-api-results.xlsx"
SHEET_NAME  = "Results"

# ── Fixed test identities ─────────────────────────────────────────────────
# These UUIDs are deterministic so results are stable across runs.
# A fresh tenant is provisioned per route group via the system-send path.
TENANT_INBOX  = "aabb0001-0001-0001-0001-000000000001"  # Group: inbox
TENANT_PUSH   = "aabb0002-0001-0001-0001-000000000002"  # Group: push devices
TENANT_CHAT   = "aabb0003-0001-0001-0001-000000000003"  # Group: chat links
TENANT_SET    = "aabb0004-0001-0001-0001-000000000004"  # Group: settings
TENANT_SLACK  = "aabb0005-0001-0001-0001-000000000005"  # Group: Slack install
TENANT_TEAMS  = "aabb0006-0001-0001-0001-000000000006"  # Group: Teams install
TENANT_OP     = "aabb0007-0001-0001-0001-000000000007"  # Group: operator
TENANT_SYS    = "aabb0008-0001-0001-0001-000000000008"  # Group: system-send

OWNER   = "bbbb0001-0001-0001-0001-000000000001"  # tenant_owner in every test tenant
ADMIN   = "bbbb0002-0001-0001-0001-000000000002"  # tenant_admin
MEMBER  = "bbbb0003-0001-0001-0001-000000000003"  # plain member
SYS_USER = "00000000-0000-0000-0000-000000000001"
NIL_UUID = "00000000-0000-0000-0000-000000000000"


# ── Auth header helpers ────────────────────────────────────────────────────
def H(user, tenant, roles):
    return {
        "Content-Type":    "application/json",
        "x-user-id":       user,
        "x-tenant-id":     tenant,
        "x-tenant-roles":  roles,
    }

def H_owner(tenant):   return H(OWNER,    tenant, "tenant_owner")
def H_admin(tenant):   return H(ADMIN,    tenant, "tenant_admin")
def H_member(tenant):  return H(MEMBER,   tenant, "member")
def H_op(tenant):      return H(SYS_USER, tenant, "platform_operator")
def H_noauth():        return {"Content-Type": "application/json"}
def H_noct(tenant):
    h = H_owner(tenant)
    del h["Content-Type"]
    return h


# ── HTTP helper ───────────────────────────────────────────────────────────
def call(method, path, body=None, hdrs=None, base=BASE):
    if hdrs is None:
        hdrs = H_owner(TENANT_INBOX)
    url  = base + path
    data = json.dumps(body).encode() if body is not None else None
    req  = urllib.request.Request(url, data=data, headers=hdrs, method=method)
    try:
        r = urllib.request.urlopen(req, timeout=8)
        try:
            b = json.loads(r.read() or b"{}")
        except Exception:
            b = {}
        return r.status, b
    except urllib.error.HTTPError as e:
        try:
            b = json.loads(e.read())
        except Exception:
            b = {}
        return e.code, b
    except Exception as ex:
        return 0, {"_error": str(ex)}


def GET(path, hdrs=None):    return call("GET",    path, None, hdrs)
def POST(path, body, hdrs=None): return call("POST", path, body, hdrs)
def PUT(path, body, hdrs=None):  return call("PUT",  path, body, hdrs)
def DELETE(path, hdrs=None): return call("DELETE", path, None, hdrs)


# ── Test result accumulator ───────────────────────────────────────────────
results = []  # list of (group, route_id, description, method, path, expected, actual, pass)

def record(group, route_id, description, method, path, expected, actual_status, body=None):
    passed = actual_status == expected
    icon   = "✅" if passed else "❌"
    extra  = ""
    if not passed and body:
        code = body.get("code") or body.get("error") or ""
        if code:
            extra = f" [{code}]"
    results.append({
        "group":       group,
        "route_id":    route_id,
        "description": description,
        "method":      method,
        "path":        path,
        "expected":    expected,
        "actual":      actual_status,
        "pass":        passed,
        "icon":        icon,
        "extra":       extra,
    })
    status = "PASS" if passed else "FAIL"
    print(f"  {icon} {status:4s}  {route_id:<6} {method:6} {path}  ({expected}→{actual_status}{extra})")
    return passed, body


def check(group, route_id, description, method, path_or_fn, body_or_hdrs=None, hdrs=None, expected=200):
    """Make one call and record the result. Returns (passed, response_body)."""
    if callable(path_or_fn):
        # Allow lazy paths (e.g. depend on seeded IDs)
        actual_path = path_or_fn()
    else:
        actual_path = path_or_fn

    if method == "GET":
        status, resp = GET(actual_path, body_or_hdrs)
    elif method == "DELETE":
        status, resp = DELETE(actual_path, body_or_hdrs)
    elif method == "POST":
        status, resp = POST(actual_path, body_or_hdrs, hdrs)
    elif method == "PUT":
        status, resp = PUT(actual_path, body_or_hdrs, hdrs)
    else:
        status, resp = call(method, actual_path, body_or_hdrs, hdrs)

    return record(group, route_id, description, method, actual_path, expected, status, resp)


# ── Seed helpers ──────────────────────────────────────────────────────────
def seed_notification(tenant_id, user_id, type_code="work.task_assigned"):
    """
    Insert a notification via I-1 (system-send) so inbox tests have data.
    type_code must exist in the catalog with system_send:true; at MVP only
    tenant.integration_broken qualifies — the seed uses that type code.
    """
    _, body = POST("/internal/v1/notifications/system", {
        "type_code":  "tenant.integration_broken",
        "tenant_id":  tenant_id,
        "recipients": [user_id],
        "data":       {"provider": "slack"},
    }, hdrs=H_noauth())
    return body.get("accepted", 0) > 0


# ── A-1: Catalog ──────────────────────────────────────────────────────────
def run_catalog():
    g = "Catalog"
    print(f"\n── {g} ──")
    check(g, "A-1", "Public notification type catalog", "GET",
          "/api/v1/notification-types",
          H_member(TENANT_INBOX))

    check(g, "A-1-401", "Missing identity headers → 401", "GET",
          "/api/v1/notification-types",
          H_noauth(), expected=401)


# ── U-*: Inbox ────────────────────────────────────────────────────────────
def run_inbox():
    g = "Inbox"
    tenant = TENANT_INBOX
    user   = MEMBER
    print(f"\n── {g} (tenant={tenant[:8]}…) ──")

    # Seed a notification so list / mark-read have data.
    seed_notification(tenant, user)
    time.sleep(0.3)

    # U-1: list
    ok, body = check(g, "U-1", "List inbox — first page", "GET",
                     "/api/v1/notifications",
                     H_member(tenant))
    notif_id = None
    if ok and body.get("items"):
        notif_id = body["items"][0]["id"]

    check(g, "U-1-cat", "List with category filter", "GET",
          "/api/v1/notifications?category=tenant",
          H_member(tenant))

    check(g, "U-1-unread", "List unread=true", "GET",
          "/api/v1/notifications?unread=true",
          H_member(tenant))

    check(g, "U-1-limit", "List with limit", "GET",
          "/api/v1/notifications?limit=5",
          H_member(tenant))

    check(g, "U-1-400", "Invalid category → 400", "GET",
          "/api/v1/notifications?category=invalid_xyz",
          H_member(tenant), expected=400)

    check(g, "U-1-401", "Missing headers → 401", "GET",
          "/api/v1/notifications", H_noauth(), expected=401)

    # U-3: unread count
    check(g, "U-3", "Unread count badge", "GET",
          "/api/v1/notifications/unread-count",
          H_member(tenant))

    check(g, "U-3-401", "Unread count missing headers → 401", "GET",
          "/api/v1/notifications/unread-count",
          H_noauth(), expected=401)

    # U-4: mark read
    if notif_id:
        check(g, "U-4", "Mark one notification read", "POST",
              f"/api/v1/notifications/{notif_id}/read",
              H_member(tenant))

        # Idempotent: second call should still be 204
        check(g, "U-4-idem", "Mark read again (idempotent → 204)", "POST",
              f"/api/v1/notifications/{notif_id}/read",
              H_member(tenant), expected=204)

    check(g, "U-4-404", "Mark read non-existent → 404", "POST",
          f"/api/v1/notifications/{NIL_UUID}/read",
          H_member(tenant), expected=404)

    # U-5: mark all read
    check(g, "U-5", "Mark all notifications read", "POST",
          "/api/v1/notifications/read-all",
          H_member(tenant))

    # U-6: archive
    # Seed a fresh one to archive
    seed_notification(tenant, user)
    time.sleep(0.2)
    _, lb = GET("/api/v1/notifications?unread=true", H_member(tenant))
    archive_id = lb.get("items", [{}])[0].get("id") if lb.get("items") else None

    if archive_id:
        check(g, "U-6", "Archive one notification", "POST",
              f"/api/v1/notifications/{archive_id}/archive",
              H_member(tenant))


# ── U-7, U-8: Push devices ────────────────────────────────────────────────
def run_push():
    g = "Push"
    tenant = TENANT_PUSH
    user   = MEMBER
    print(f"\n── {g} (tenant={tenant[:8]}…) ──")

    # U-7: register
    ok, body = check(g, "U-7", "Register Android FCM device", "POST",
                     "/api/v1/push-devices",
                     {"platform": "android", "fcm_token": f"tok-{uuid.uuid4()}",
                      "device_label": "Test Phone"},
                     H_member(tenant), expected=201)
    device_id = body.get("id") if ok else None

    check(g, "U-7-ios", "Register iOS FCM device", "POST",
          "/api/v1/push-devices",
          {"platform": "ios", "fcm_token": f"tok-{uuid.uuid4()}"},
          H_member(tenant), expected=201)

    check(g, "U-7-400", "Invalid platform → 400", "POST",
          "/api/v1/push-devices",
          {"platform": "windows", "fcm_token": f"tok-{uuid.uuid4()}"},
          H_member(tenant), expected=400)

    check(g, "U-7-400b", "Missing fcm_token → 400", "POST",
          "/api/v1/push-devices", {"platform": "android"},
          H_member(tenant), expected=400)

    # U-8: deactivate
    if device_id:
        check(g, "U-8", "Deactivate push device", "DELETE",
              f"/api/v1/push-devices/{device_id}",
              H_member(tenant))

        check(g, "U-8-idem", "Deactivate again (idempotent → 204)", "DELETE",
              f"/api/v1/push-devices/{device_id}",
              H_member(tenant), expected=204)

    check(g, "U-8-400", "Deactivate invalid UUID → 400", "DELETE",
          "/api/v1/push-devices/not-a-uuid",
          H_member(tenant), expected=400)


# ── U-9–U-12: Channels & chat links ──────────────────────────────────────
def run_channels():
    g = "Channels"
    tenant = TENANT_CHAT
    print(f"\n── {g} (tenant={tenant[:8]}…) ──")

    # U-9
    check(g, "U-9", "Per-user channel connection status", "GET",
          "/api/v1/me/channels", H_member(tenant))

    # U-10 — integration not installed → 409
    check(g, "U-10-409", "Relink without integration → 409", "POST",
          "/api/v1/me/chat-links/slack/relink",
          H_member(tenant), expected=409)

    check(g, "U-10-400", "Invalid provider → 400", "POST",
          "/api/v1/me/chat-links/whatsapp/relink",
          H_member(tenant), expected=400)

    # U-11 — no matched link → 409
    check(g, "U-11-409", "Confirm without matched link → 409", "POST",
          "/api/v1/me/chat-links/slack/confirm",
          H_member(tenant), expected=409)

    # U-12 — idempotent even without a link
    check(g, "U-12", "Unlink (idempotent)", "DELETE",
          "/api/v1/me/chat-links/teams",
          H_member(tenant))


# ── T-1, T-2: Settings ───────────────────────────────────────────────────
def run_settings():
    g = "Settings"
    tenant = TENANT_SET
    print(f"\n── {g} (tenant={tenant[:8]}…) ──")

    # T-1
    ok, body = check(g, "T-1", "Get tenant notification settings (defaults)", "GET",
                     "/api/v1/tenant/notification-settings",
                     H_admin(tenant))
    rv = body.get("record_version", 0) if ok else 0

    # T-2
    check(g, "T-2", "Update settings with optimistic concurrency", "PUT",
          "/api/v1/tenant/notification-settings",
          {"allowed_channels": ["in_app", "email", "push"],
           "external_content_level": "standard",
           "record_version": rv},
          H_admin(tenant))

    check(g, "T-2-409", "Stale record_version → 409", "PUT",
          "/api/v1/tenant/notification-settings",
          {"allowed_channels": ["in_app"], "record_version": -1},
          H_admin(tenant), expected=409)

    check(g, "T-2-400", "Remove in_app → 400", "PUT",
          "/api/v1/tenant/notification-settings",
          {"allowed_channels": ["email"], "record_version": rv + 1},
          H_admin(tenant), expected=400)

    check(g, "T-1-403", "Member cannot read settings → 403", "GET",
          "/api/v1/tenant/notification-settings",
          H_member(tenant), expected=403)

    # T-12: delivery status
    check(g, "T-12", "Admin delivery status for a user", "GET",
          f"/api/v1/tenant/users/{MEMBER}/delivery-status",
          H_admin(tenant))

    check(g, "T-12-403", "Member cannot read delivery status → 403", "GET",
          f"/api/v1/tenant/users/{MEMBER}/delivery-status",
          H_member(tenant), expected=403)


# ── T-3: Integrations list ────────────────────────────────────────────────
def run_integrations_list():
    g = "Integrations"
    tenant = TENANT_SLACK
    print(f"\n── {g} (tenant={tenant[:8]}…) ──")

    check(g, "T-3", "List Slack and Teams integration state", "GET",
          "/api/v1/tenant/integrations", H_admin(tenant))

    check(g, "T-3-403", "Member cannot list integrations → 403", "GET",
          "/api/v1/tenant/integrations", H_member(tenant), expected=403)


# ── T-4, T-8: OAuth install initiation ───────────────────────────────────
def run_oauth_install():
    g = "OAuth Install"
    tenant = TENANT_SLACK
    print(f"\n── {g} ──")

    # T-4: Slack install → 302 redirect
    check(g, "T-4", "Initiate Slack OAuth install → 302", "POST",
          "/api/v1/tenant/integrations/slack/install",
          H_admin(tenant), expected=302)

    # T-8: Teams install → 302 redirect
    check(g, "T-8", "Initiate Teams admin-consent → 302", "POST",
          "/api/v1/tenant/integrations/teams/install",
          H_admin(TENANT_TEAMS), expected=302)

    # 403 for member
    check(g, "T-4-403", "Member cannot install Slack → 403", "POST",
          "/api/v1/tenant/integrations/slack/install",
          H_member(tenant), expected=403)


# ── O-1–O-3: Operator routes ─────────────────────────────────────────────
def run_operator():
    g = "Operator"
    tenant = TENANT_OP
    print(f"\n── {g} (tenant={tenant[:8]}…) ──")

    # O-1: preview
    check(g, "O-1", "Template preview", "GET",
          f"/api/v1/operator/tenants/{tenant}/notifications/preview"
          f"?type=tenant.integration_broken&channel=in_app&locale=en",
          H_op(tenant))

    check(g, "O-1-403", "Non-operator cannot preview → 403", "GET",
          f"/api/v1/operator/tenants/{tenant}/notifications/preview"
          f"?type=tenant.integration_broken&channel=in_app",
          H_member(tenant), expected=403)

    # O-2: resend (non-existent delivery → 404)
    check(g, "O-2-404", "Resend non-existent delivery → 404", "POST",
          f"/api/v1/operator/tenants/{tenant}/deliveries/{NIL_UUID}/resend",
          H_op(tenant), expected=404)

    # O-3 GET: suppression check (address not suppressed → 200 suppressed:false)
    check(g, "O-3G", "Check email suppression status", "GET",
          "/api/v1/operator/email-suppressions?address=test@example.com",
          H_op(tenant))

    check(g, "O-3G-403", "Non-operator cannot read suppression → 403", "GET",
          "/api/v1/operator/email-suppressions?address=test@example.com",
          H_member(tenant), expected=403)

    # O-3 DELETE: remove suppression (not suppressed → 204 no-op)
    check(g, "O-3D", "Remove email suppression (no-op when not suppressed)", "DELETE",
          "/api/v1/operator/email-suppressions?address=test@example.com",
          H_op(tenant), expected=204)


# ── CB-1: Slack Events API callback ──────────────────────────────────────
def run_slack_callback():
    g = "Callbacks"
    print(f"\n── {g} ──")

    # url_verification challenge (no signing verification needed locally
    # when SLACK_SIGNING_SECRET is set to known value)
    check(g, "CB-1-challenge", "Slack url_verification challenge", "POST",
          "/hooks/slack/events",
          {"type": "url_verification", "challenge": "test-challenge-abc"},
          H_noauth())

    # Missing timestamp/sig → 400 request_too_old or 403 invalid_signature
    check(g, "CB-1-nosig", "Slack callback without signature → 403", "POST",
          "/hooks/slack/events",
          {"type": "event_callback", "team_id": "T0001", "event": {"type": "app_mention"}},
          H_noauth(), expected=403)


# ── I-1: System send (mesh-only) ─────────────────────────────────────────
def run_system_send():
    g = "System Send"
    tenant = TENANT_SYS
    print(f"\n── {g} ──")

    # I-1: valid request → 202
    ok, body = check(g, "I-1", "System send tenant.integration_broken", "POST",
                     "/internal/v1/notifications/system",
                     {"type_code": "tenant.integration_broken",
                      "tenant_id": tenant,
                      "recipients": [OWNER],
                      "data": {"provider": "slack"}},
                     H_noauth(), expected=202)

    if ok:
        accepted = body.get("accepted", -1)
        print(f"           accepted={accepted}")

    # Idempotent: same request → 202 accepted=0 (ON CONFLICT DO NOTHING)
    check(g, "I-1-idem", "System send idempotent (second call → 202, accepted≥0)", "POST",
          "/internal/v1/notifications/system",
          {"type_code": "tenant.integration_broken",
           "tenant_id": tenant,
           "recipients": [OWNER],
           "data": {"provider": "slack"}},
          H_noauth(), expected=202)

    # Invalid type code → 400
    check(g, "I-1-400", "Unknown type_code → 400", "POST",
          "/internal/v1/notifications/system",
          {"type_code": "admin.secret_send",
           "tenant_id": tenant,
           "recipients": [OWNER],
           "data": {}},
          H_noauth(), expected=400)


# ── Health probes ─────────────────────────────────────────────────────────
def run_health():
    g = "Health"
    print(f"\n── {g} ──")
    check(g, "healthz", "Liveness probe", "GET", "/healthz", H_noauth())
    check(g, "readyz",  "Readiness probe", "GET", "/readyz",  H_noauth())
    check(g, "asyncapi","AsyncAPI contract served", "GET", "/asyncapi.yaml", H_noauth())


# ── Excel output ──────────────────────────────────────────────────────────
PASS_FILL = PatternFill("solid", fgColor="C6EFCE") if HAS_EXCEL else None
FAIL_FILL = PatternFill("solid", fgColor="FFC7CE") if HAS_EXCEL else None
HDR_FILL  = PatternFill("solid", fgColor="4472C4") if HAS_EXCEL else None
HDR_FONT  = Font(bold=True, color="FFFFFF")        if HAS_EXCEL else None


def write_excel(path: Path, rows: list) -> None:
    if not HAS_EXCEL:
        return
    wb = openpyxl.Workbook()
    ws = wb.active
    ws.title = SHEET_NAME

    headers = ["Group", "Route ID", "Description", "Method", "Path",
                "Expected", "Actual", "Pass", "Date"]
    ws.append(headers)
    for cell in ws[1]:
        cell.fill = HDR_FILL
        cell.font = HDR_FONT
        cell.alignment = Alignment(horizontal="center")

    for r in rows:
        row = [r["group"], r["route_id"], r["description"], r["method"],
               r["path"], r["expected"], r["actual"],
               "PASS" if r["pass"] else "FAIL", str(date.today())]
        ws.append(row)
        fill = PASS_FILL if r["pass"] else FAIL_FILL
        for cell in ws[ws.max_row]:
            cell.fill = fill

    ws.column_dimensions["C"].width = 50
    ws.column_dimensions["E"].width = 60

    path.parent.mkdir(parents=True, exist_ok=True)
    wb.save(path)
    print(f"\nResults written to {path}")


# ── Main ──────────────────────────────────────────────────────────────────
def main():
    print(f"notification-api test runner  —  {BASE}")
    print(f"Date: {date.today()}\n")

    run_health()
    run_catalog()
    run_inbox()
    run_push()
    run_channels()
    run_settings()
    run_integrations_list()
    run_oauth_install()
    run_operator()
    run_slack_callback()
    run_system_send()

    # Summary
    total  = len(results)
    passed = sum(1 for r in results if r["pass"])
    failed = total - passed

    print(f"\n{'─'*60}")
    print(f"  Total: {total}   Passed: {passed}   Failed: {failed}")
    print(f"{'─'*60}")

    if failed:
        print("\nFailed tests:")
        for r in results:
            if not r["pass"]:
                print(f"  ❌ {r['route_id']:<8} {r['method']:6} {r['path']}"
                      f"  expected={r['expected']} actual={r['actual']}{r['extra']}")

    write_excel(EXCEL_PATH, results)
    return 0 if failed == 0 else 1


if __name__ == "__main__":
    raise SystemExit(main())
