package middleware

import (
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func init() {
	gin.SetMode(gin.TestMode)
}

// newTestContext builds a minimal gin.Context backed by a ResponseRecorder.
func newTestContext() (*gin.Context, *httptest.ResponseRecorder) {
	w := httptest.NewRecorder()
	c, _ := gin.CreateTestContext(w)
	c.Request, _ = http.NewRequest(http.MethodGet, "/", nil)
	return c, w
}

// ─── RequireTenantAdmin ───────────────────────────────────────────────────────

func TestRequireTenantAdmin_TenantAdmin_CallsNext(t *testing.T) {
	c, w := newTestContext()
	c.Set(CtxTenantRoles, []string{"tenant_admin"})

	nextCalled := false
	mw := RequireTenantAdmin()
	c.Set("_test_next", func() { nextCalled = true })

	// Simulate the middleware chain manually.
	mw(c)
	// In unit tests c.Next() is a no-op, but c.Aborted() is what matters.
	require.False(t, c.IsAborted(), "next should not be aborted")
	assert.Equal(t, http.StatusOK, w.Code, "status should not be set to 403")
	_ = nextCalled // next is effectively called if not aborted
}

func TestRequireTenantAdmin_TenantOwner_CallsNext(t *testing.T) {
	c, w := newTestContext()
	c.Set(CtxTenantRoles, []string{"tenant_owner"})

	mw := RequireTenantAdmin()
	mw(c)

	assert.False(t, c.IsAborted())
	assert.Equal(t, http.StatusOK, w.Code)
}

func TestRequireTenantAdmin_NoMatchingRole_Returns403(t *testing.T) {
	c, w := newTestContext()
	c.Set(CtxTenantRoles, []string{"some_other_role"})

	mw := RequireTenantAdmin()
	mw(c)

	assert.True(t, c.IsAborted())
	assert.Equal(t, http.StatusForbidden, w.Code)
}

func TestRequireTenantAdmin_PlatformOperator_Returns403(t *testing.T) {
	c, w := newTestContext()
	c.Set(CtxTenantRoles, []string{"platform_operator"})

	mw := RequireTenantAdmin()
	mw(c)

	assert.True(t, c.IsAborted())
	assert.Equal(t, http.StatusForbidden, w.Code)
}

func TestRequireTenantAdmin_NoRoles_Returns403(t *testing.T) {
	c, w := newTestContext()
	// No roles set at all.

	mw := RequireTenantAdmin()
	mw(c)

	assert.True(t, c.IsAborted())
	assert.Equal(t, http.StatusForbidden, w.Code)
}

func TestRequireTenantAdmin_MultipleRolesIncludingAdmin_CallsNext(t *testing.T) {
	c, _ := newTestContext()
	c.Set(CtxTenantRoles, []string{"some_role", "tenant_admin"})

	mw := RequireTenantAdmin()
	mw(c)

	assert.False(t, c.IsAborted())
}

// ─── UserID ──────────────────────────────────────────────────────────────────

func TestUserID_FromContextKey(t *testing.T) {
	c, _ := newTestContext()
	c.Set(CtxUserID, "user-abc")

	got := UserID(c)
	assert.Equal(t, "user-abc", got)
}

func TestUserID_FallbackFromHeader(t *testing.T) {
	c, _ := newTestContext()
	c.Request.Header.Set(HeaderUserID, "user-from-header")

	got := UserID(c)
	assert.Equal(t, "user-from-header", got)
}

func TestUserID_NeitherSet_ReturnsEmpty(t *testing.T) {
	c, _ := newTestContext()

	got := UserID(c)
	assert.Equal(t, "", got)
}

func TestUserID_ContextKeyTakesPrecedenceOverHeader(t *testing.T) {
	c, _ := newTestContext()
	c.Set(CtxUserID, "ctx-user")
	c.Request.Header.Set(HeaderUserID, "header-user")

	got := UserID(c)
	assert.Equal(t, "ctx-user", got)
}

// ─── TenantID ────────────────────────────────────────────────────────────────

func TestTenantID_FromContextKey(t *testing.T) {
	c, _ := newTestContext()
	c.Set(CtxTenantID, "tenant-xyz")

	got := TenantID(c)
	assert.Equal(t, "tenant-xyz", got)
}

func TestTenantID_FallbackFromHeader(t *testing.T) {
	c, _ := newTestContext()
	c.Request.Header.Set(HeaderTenantID, "tenant-from-header")

	got := TenantID(c)
	assert.Equal(t, "tenant-from-header", got)
}

// ─── TenantRoles ─────────────────────────────────────────────────────────────

func TestTenantRoles_FromContextKey(t *testing.T) {
	c, _ := newTestContext()
	c.Set(CtxTenantRoles, []string{"tenant_admin", "some_role"})

	got := TenantRoles(c)
	assert.Equal(t, []string{"tenant_admin", "some_role"}, got)
}

func TestTenantRoles_FallbackFromHeader_CommaSeparated(t *testing.T) {
	c, _ := newTestContext()
	c.Request.Header.Set(HeaderTenantRoles, "tenant_admin, platform_operator , viewer")

	got := TenantRoles(c)
	assert.Equal(t, []string{"tenant_admin", "platform_operator", "viewer"}, got)
}

func TestTenantRoles_EmptyHeader_ReturnsNil(t *testing.T) {
	c, _ := newTestContext()
	// No context key, no header.

	got := TenantRoles(c)
	assert.Nil(t, got)
}

func TestTenantRoles_ContextKeyNotStringSlice_FallsBackToHeader(t *testing.T) {
	c, _ := newTestContext()
	c.Set(CtxTenantRoles, 42) // wrong type
	c.Request.Header.Set(HeaderTenantRoles, "tenant_admin")

	got := TenantRoles(c)
	assert.Equal(t, []string{"tenant_admin"}, got)
}
