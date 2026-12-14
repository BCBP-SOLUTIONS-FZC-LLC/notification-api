package middleware

import (
	"net/http"

	"github.com/gin-gonic/gin"
)

// RequireOperatorRole aborts with 403 when x-tenant-roles does not contain
// "platform_operator". Operator routes (O-1..O-3) run this before any handler or DB access.
func RequireOperatorRole() gin.HandlerFunc {
	return func(c *gin.Context) {
		roles := TenantRoles(c)
		for _, r := range roles {
			if r == "platform_operator" {
				c.Next()
				return
			}
		}
		c.AbortWithStatusJSON(http.StatusForbidden, gin.H{
			"status": http.StatusForbidden,
			"code":   "insufficient_role",
			"detail": "platform_operator role required",
		})
	}
}
