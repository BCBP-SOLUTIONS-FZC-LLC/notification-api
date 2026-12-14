// Package main global Swagger annotations. `swag init` reads this file (via
// `-g swagger_info.go`) for the top-level Swagger 2.0 document: title,
// version, base path, security schemes and tags. Per-route annotations live
// in internal/handler/ files.
//
// Same layout as commercial-billing. Regenerate with:
//
//	make swag
//
// The generated files under docs/swagger/ (docs.go, swagger.json,
// swagger.yaml) are checked in; make swag-check fails a PR whose annotations
// diverge from them. docs/swagger/openapi.json (OpenAPI 3.0, LLD §5.3) is
// kept in sync manually until TestOpenAPIGolden is wired up.
//
// @title           notification-api
// @version         1.0
// @description     Notification API — in-app inbox, push device registration, Slack/Teams integration, provider callbacks, and operator management (LLD §5).
// @description
// @description     **Identity.** Only from gateway- or mesh-injected x-user-id, x-tenant-id and x-tenant-roles (§5.1, API-1), never the body. Errors are RFC 9457 problems (application/problem+json) with the §17 error code.
// @description
// @description     **Route groups.**  `/api/v1/notifications/*` and `/api/v1/me/*` — authenticated users.  `/api/v1/tenant/*` — tenant admins (tenant_admin or tenant_owner role).  `/api/v1/operator/*` — platform operators (platform_operator role).  `/hooks/*` and `/integrations/*/callback` — provider callbacks (signature-verified, no JWT).  `/internal/v1/*` — mesh-only (notification-jobs SA, Istio AuthorizationPolicy).
//
// @contact.name   BCBP Solutions
//
// @license.name   Proprietary
//
// No @host: Swagger UI's Try-it-out calls the origin that served the page.
//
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
// @description                Tenant UUID injected by the API gateway; sets the RLS context for all database queries (API-1, RLS-1).
//
// @securityDefinitions.apikey TenantRoles
// @in                         header
// @name                       x-tenant-roles
// @description                Comma-separated tenant roles injected by the API gateway. Tenant-admin routes require tenant_admin or tenant_owner; operator routes require platform_operator.
package main
