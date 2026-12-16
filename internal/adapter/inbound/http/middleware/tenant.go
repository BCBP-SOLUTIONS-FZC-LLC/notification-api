package middleware

import (
	"net/http"
	"strings"

	"github.com/gin-gonic/gin"
)

const headerXFCC = "X-Forwarded-Client-Cert"

// principalFromXFCC extracts the mTLS principal ("cluster.local/ns/<ns>/sa/<sa>")
// from the last element of an X-Forwarded-Client-Cert header's URI=spiffe://… pair.
// The Istio sidecar appends the verified peer cert URI (APPEND_FORWARD); Envoy drops
// the header entirely on non-mTLS connections under PeerAuthentication STRICT, so
// a caller outside the mesh cannot forge it.
func principalFromXFCC(h string) string {
	if h == "" {
		return ""
	}
	elems := strings.Split(h, ",")
	for _, pair := range strings.Split(elems[len(elems)-1], ";") {
		k, v, ok := strings.Cut(strings.TrimSpace(pair), "=")
		if ok && strings.EqualFold(k, "URI") {
			return strings.TrimPrefix(strings.Trim(v, `"`), "spiffe://")
		}
	}
	return ""
}

// RequireInternalCaller gates /internal/v1/* by mTLS principal. When
// allowedPrincipal is empty (local dev without a mesh) all callers are
// admitted so the endpoint stays reachable without Istio.
func RequireInternalCaller(allowedPrincipal string) gin.HandlerFunc {
	return func(c *gin.Context) {
		if allowedPrincipal == "" {
			c.Next()
			return
		}
		if principalFromXFCC(c.GetHeader(headerXFCC)) != allowedPrincipal {
			c.AbortWithStatusJSON(http.StatusForbidden, gin.H{
				"status": http.StatusForbidden,
				"code":   "insufficient_principal",
				"detail": "this endpoint is only accessible from internal services",
			})
			return
		}
		c.Next()
	}
}

// Header names injected by the Envoy gateway under mTLS.
// The service trusts these without further JWT parsing.
const (
	HeaderUserID      = "x-user-id"
	HeaderTenantID    = "x-tenant-id"
	HeaderTenantRoles = "x-tenant-roles"
	HeaderResidency   = "x-residency-mode"
)

// Gin context keys set by RequireAuth (platform-gincommon) and read by handlers.
// Keep in sync with platform-gincommon/v2's ContextMiddleware constants.
const (
	CtxUserID      = "user_id"
	CtxTenantID    = "tenant_id"
	CtxTenantRoles = "tenant_roles"
	CtxResidency   = "residency_mode"
)

// RequireTenantAdmin aborts with 403 when x-tenant-roles does not contain
// "tenant_admin" or "tenant_owner". Must run after RequireAuth.
func RequireTenantAdmin() gin.HandlerFunc {
	return func(c *gin.Context) {
		if !hasTenantAdminRole(c) {
			c.AbortWithStatusJSON(http.StatusForbidden, gin.H{
				"status": http.StatusForbidden,
				"code":   "insufficient_role",
				"detail": "tenant_admin or tenant_owner role required",
			})
			return
		}
		c.Next()
	}
}

func hasTenantAdminRole(c *gin.Context) bool {
	roles := TenantRoles(c)
	for _, r := range roles {
		if r == "tenant_admin" || r == "tenant_owner" {
			return true
		}
	}
	return false
}

// UserID returns the x-user-id from the gin context (set by platform-gincommon ContextMiddleware).
func UserID(c *gin.Context) string {
	if v, ok := c.Get(CtxUserID); ok {
		if s, ok := v.(string); ok {
			return s
		}
	}
	return c.GetHeader(HeaderUserID)
}

// TenantID returns the x-tenant-id from the gin context.
func TenantID(c *gin.Context) string {
	if v, ok := c.Get(CtxTenantID); ok {
		if s, ok := v.(string); ok {
			return s
		}
	}
	return c.GetHeader(HeaderTenantID)
}

// TenantRoles returns the parsed x-tenant-roles from the gin context.
func TenantRoles(c *gin.Context) []string {
	if v, ok := c.Get(CtxTenantRoles); ok {
		if roles, ok := v.([]string); ok {
			return roles
		}
	}
	raw := c.GetHeader(HeaderTenantRoles)
	if raw == "" {
		return nil
	}
	parts := strings.Split(raw, ",")
	trimmed := make([]string, 0, len(parts))
	for _, p := range parts {
		if t := strings.TrimSpace(p); t != "" {
			trimmed = append(trimmed, t)
		}
	}
	return trimmed
}
