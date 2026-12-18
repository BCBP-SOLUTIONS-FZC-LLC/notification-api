# Security Policy

`notification-api` delivers in-app notifications and manages Slack / Microsoft Teams integrations.
It never processes card data or financial transactions.

## Supported versions

| Version | Supported |
|---------|-----------|
| *(none released)* | The service has no tagged release and is not deployed. Report issues against `main` or the current phase branch. |

## Reporting a vulnerability

**Do not open a public GitHub issue for a security vulnerability.**

Email: vijay@bcbpsolutions.com
Subject: `[notification-api] Security vulnerability`

Include:
- the vulnerability and the affected component (route ID, callback handler, adapter, Helm chart);
- steps to reproduce;
- the impact (tenant isolation bypass, cross-user inbox access, provider callback forgery, token exposure, DoS, …);
- a suggested fix, if any.

### Response timeline

| Step | Target |
|------|--------|
| Acknowledgement | 48 hours |
| Severity assessment | 5 business days |
| Fix for critical / high | 14 days |
| Public disclosure | After the fix ships |

We follow responsible disclosure and credit reporters in the release notes unless asked not to.

## Scope — the most sensitive areas

- **Tenant isolation** (`RLS-1`–`RLS-3`): every query is RLS-enforced via `app.tenant_id`. A session-scoped GUC leaking across PgBouncer backends would expose a tenant's notifications to another. Identity always comes from `x-tenant-id` / `x-user-id` headers injected by the gateway — never from the request body.

- **Provider callbacks** (`CB-1`, `CB-2`):
  - Slack Events API (`/hooks/slack/events`): HMAC-SHA256 + 5-minute timestamp window. A signature bypass allows forging revocation events, uninstalling integrations without consent.
  - Teams Bot Framework (`/hooks/teams/messages`): Bot Framework JWT. A bypass allows forging conversation references used by the dispatcher.

- **OAuth state tokens** (Slack `T-5`, Teams `T-9`): single-use HMAC state tokens stored in Valkey (TTL 600 s). A forged or replayed state token could hijack an install flow.

- **OpenBao secrets** (`T-5`, `T-7`, `CB-1`): Slack bot tokens stored in OpenBao KV. Improper access to `internal/adapter/openbao/` could expose a tenant's Slack bot token.

- **Caller identity** (`I-1`): the system-send route is mesh-only (Istio `AuthorizationPolicy`). Bypassing the SA check allows inserting arbitrary `tenant.integration_broken` notifications for any tenant.

- **Supply chain**: base images (digest-pinned), dependencies (govulncheck, Trivy), signed image (Cosign, SLSA provenance).
