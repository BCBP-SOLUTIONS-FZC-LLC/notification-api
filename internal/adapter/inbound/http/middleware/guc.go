package middleware

import (
	gincommon "github.com/BCBP-SOLUTIONS-FZC-LLC/platform-gincommon/v2/pkg/gincommon"
	pgcomdomain "github.com/BCBP-SOLUTIONS-FZC-LLC/platform-pgcommon/v2/pkg/domain"
	pgcommon "github.com/BCBP-SOLUTIONS-FZC-LLC/platform-pgcommon/v2/pkg/pgcommon"
	"github.com/gin-gonic/gin"
)

// GUCBridgeMiddleware reads the platform request context (populated by
// gincommon.ProtectedMiddlewares) and stores the tenant/user identity as a
// pgcommon.GUCSet in the request context. The pool's GUCProvider
// (pgcommon.GUCSetFromContext) picks it up on every connection acquire, so
// no handler or service needs to call pgcommon.WithGUCSet directly when this
// middleware has already run.
func GUCBridgeMiddleware() gin.HandlerFunc {
	return func(c *gin.Context) {
		rc, ok := gincommon.RequestContext(c)
		if ok && rc != nil {
			ctx := pgcommon.WithGUCSet(c.Request.Context(), pgcomdomain.GUCSet{
				TenantID:    rc.TenantID,
				UserID:      rc.UserID,
				TenantRoles: rc.Roles,
			})
			c.Request = c.Request.WithContext(ctx)
		}
		c.Next()
	}
}
