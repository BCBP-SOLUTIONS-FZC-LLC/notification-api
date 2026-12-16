// Package main global Swagger annotations. `swag init` reads this file
// (via `-g swagger_info.go`) to build the top-level OpenAPI/Swagger
// specification — title, version, host, base path, security schemes,
// and tag descriptions. Per-handler `// @…` annotations live next to
// each handler function under internal/adapter/inbound/http/handler/.
//
// Mirrors the sibling iam-org-membership pattern so developers moving
// between services see the same layout. Regenerate the spec with:
//
//	make swag
//
// The generated files under docs/swagger/ are checked into the repo;
// CI's make swag-check fails a PR whose annotations diverge from them.
//
// @title           Notification API
// @version         1.0
// @description     In-app notification inbox, push device registration, Slack/Teams integration, provider callbacks, and operator management (LLD §5).
// @description
// @description     **Tenant isolation.** Every resource is scoped by `x-tenant-id`; cross-tenant reads are blocked by row-level security (`app.tenant_id` GUC, RLS-1). The unread-count badge (U-3) uses a Valkey cache with Postgres fallback.
// @description
// @description     **Route prefixes.**  `/api/v1/*` — authenticated tenant users (JWT via Envoy gateway; trust headers injected).  `/internal/v1/*` — mesh-only (Istio AuthorizationPolicy + XFCC principal check, `notification-jobs` SA).  `/api/v1/operator/*` — platform operators (`platform_operator` role).  `/hooks/*` — provider callbacks (Slack HMAC-SHA256 / Teams Bot Framework JWT, no gateway auth).  `/integrations/*` — OAuth callbacks (state-HMAC token, outside jwt_authn filter).
//
// @contact.name   BCBP Solutions
// @contact.email  admin@bcbpsolutions.com
//
// @license.name   Proprietary
//
// @host      localhost:8080
// @BasePath  /api/v1
//
// @securityDefinitions.apikey UserID
// @in                         header
// @name                       x-user-id
// @description                Authenticated user UUID injected by the API gateway (required on all /api/v1/* routes).
//
// @securityDefinitions.apikey TenantID
// @in                         header
// @name                       x-tenant-id
// @description                Tenant UUID injected by the API gateway. Binds `app.tenant_id` GUC transaction-locally (RLS-1).
//
// @securityDefinitions.apikey TenantRoles
// @in                         header
// @name                       x-tenant-roles
// @description                Comma-separated tenant-role list injected by the API gateway. Tenant-admin routes require `tenant_admin` or `tenant_owner`; operator routes require `platform_operator`.
//
// @tag.name         inbox
// @tag.description  User notification inbox — list, read, archive (U-1..U-6)
//
// @tag.name         push
// @tag.description  Push device token registration and removal (U-7, U-8)
//
// @tag.name         me
// @tag.description  Caller's own channels and Slack/Teams chat-link management (U-9..U-12)
//
// @tag.name         catalog
// @tag.description  Notification type catalog — available type codes and urgency levels (A-1)
//
// @tag.name         settings
// @tag.description  Tenant-level notification settings and channel policy (T-1, T-2)
//
// @tag.name         integrations
// @tag.description  Slack and Teams integration install, configure, and uninstall (T-3..T-12)
//
// @tag.name         operator
// @tag.description  Platform operator tools — preview, resend, suppression management (O-1..O-3)
//
// @tag.name         callbacks
// @tag.description  Provider webhook callbacks — Slack Events API (CB-1) and Teams Bot Framework (CB-2); signature-verified, no gateway auth
//
// @tag.name         internal
// @tag.description  Mesh-only system-send route — notification-jobs SA only, dual-layer: Istio AuthorizationPolicy + XFCC principal check (I-1)
//
// @tag.name         infra
// @tag.description  Health probes and AsyncAPI spec (unauthenticated)

package main

import _ "github.com/BCBP-SOLUTIONS-FZC-LLC/notification-api/docs/swagger" // registers swagger spec via init()
