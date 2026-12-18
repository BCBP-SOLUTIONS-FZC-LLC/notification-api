# AWS IAM policy for notification-api

## notification-api needs NO IRSA role

Unlike `commercial-billing`, `notification-api` makes **no AWS API calls** and
therefore needs no IRSA role and no `serviceAccount.annotations` in the Helm values.

The `policy.json` in this directory is intentionally empty. Do not add AWS permissions
without first adding a corresponding entry to the LLD (§12) and reviewing with the
platform team.

## Why no AWS access is needed

| AWS service | Why not needed |
|---|---|
| **SNS** | notification-api writes to `outbox_events` (Postgres). The outbox relay — which calls SNS — lives in `notification-router`, not here. |
| **SQS** | notification-api has no SQS consumer. All inbound domain event processing is in `notification-router`. |
| **Glue** | notification-api produces events via the outbox, not by calling Glue directly. The Glue codec lives in the router. |
| **S3 / KMS** | No objects stored. |
| **Secrets Manager / SSM** | Secrets come from OpenBao through External Secrets Operator. The operator's own identity reads from OpenBao; the pod never calls Secrets Manager. |
| **CloudWatch** | Metrics are scraped by Prometheus (ServiceMonitor). Logs go to stdout. |

## What notification-api does call at runtime

All of these are in-cluster or private network, not AWS:

| Dependency | Protocol | Why |
|---|---|---|
| Postgres (via PgBouncer) | TCP 6432 | Main datastore (`notification_api` role, RLS enforced) |
| Valkey | TCP 6379 | Unread-count cache (§6, U-3) |
| OpenBao | TCP 8200 | Slack bot token storage and retrieval at runtime (T-5, T-7, CB-1) |
| IAM Audit Log | HTTP 8080 | Best-effort audit writes (T-2, O-3) |
| IAM User Profile | HTTP 8080 | Email address for suppression check (U-9) |
| Slack API (HTTPS) | TCP 443 | OAuth token exchange (T-5), token revocation (T-7) |
| Teams / Microsoft | TCP 443 | Admin-consent OAuth callback (T-9), Bot Framework JWT validation (CB-2) |

The External Secrets Operator — not the pod — syncs secrets from OpenBao to Kubernetes
Secrets using the ESO's own identity. The pod reads the Kubernetes Secret at startup.

The pod does call OpenBao **directly** at runtime for Slack bot tokens (write on T-5,
read on Slack API calls, delete on T-7 and CB-1). This is an in-cluster HTTP call using
the `OPENBAO_TOKEN` from the Kubernetes Secret, not IRSA.

## Migrate hook

The migrate hook Job runs as `notification-api-migrate` ServiceAccount (created as a
Helm hook, deleted after the Job). It needs **Postgres only** (direct RDS, not PgBouncer)
and has no IRSA role.
