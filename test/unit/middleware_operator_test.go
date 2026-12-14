package unit

import (
	middleware "github.com/BCBP-SOLUTIONS-FZC-LLC/notification-api/internal/adapter/inbound/http/middleware"
	"net/http"
	"testing"

	"github.com/stretchr/testify/assert"
)

// ─── RequireOperatorRole ──────────────────────────────────────────────────────

func TestRequireOperatorRole_PlatformOperator_CallsNext(t *testing.T) {
	c, _ := newTestContext()
	c.Set(middleware.CtxTenantRoles, []string{"platform_operator"})

	mw := middleware.RequireOperatorRole()
	mw(c)

	assert.False(t, c.IsAborted())
}

func TestRequireOperatorRole_TenantAdmin_Returns403(t *testing.T) {
	c, w := newTestContext()
	c.Set(middleware.CtxTenantRoles, []string{"tenant_admin"})

	mw := middleware.RequireOperatorRole()
	mw(c)

	assert.True(t, c.IsAborted())
	assert.Equal(t, http.StatusForbidden, w.Code)
}

func TestRequireOperatorRole_NoRoles_Returns403(t *testing.T) {
	c, w := newTestContext()
	// No roles set.

	mw := middleware.RequireOperatorRole()
	mw(c)

	assert.True(t, c.IsAborted())
	assert.Equal(t, http.StatusForbidden, w.Code)
}

func TestRequireOperatorRole_MultipleRolesIncludingOperator_CallsNext(t *testing.T) {
	c, _ := newTestContext()
	c.Set(middleware.CtxTenantRoles, []string{"tenant_admin", "platform_operator"})

	mw := middleware.RequireOperatorRole()
	mw(c)

	assert.False(t, c.IsAborted())
}

func TestRequireOperatorRole_FromHeader_PlatformOperator(t *testing.T) {
	c, _ := newTestContext()
	c.Request.Header.Set(middleware.HeaderTenantRoles, "platform_operator")

	mw := middleware.RequireOperatorRole()
	mw(c)

	assert.False(t, c.IsAborted())
}
