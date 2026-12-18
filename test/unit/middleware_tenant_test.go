package unit

import (
	middleware "github.com/BCBP-SOLUTIONS-FZC-LLC/notification-api/internal/adapter/inbound/http/middleware"
	"net/http"
	"net/http/httptest"
	"testing"

	gincommon "github.com/BCBP-SOLUTIONS-FZC-LLC/platform-gincommon/v2/pkg/gincommon"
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
	c.Set(middleware.CtxTenantRoles, []string{"tenant_admin"})

	nextCalled := false
	mw := middleware.RequireTenantAdmin()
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
	c.Set(middleware.CtxTenantRoles, []string{"tenant_owner"})

	mw := middleware.RequireTenantAdmin()
	mw(c)

	assert.False(t, c.IsAborted())
	assert.Equal(t, http.StatusOK, w.Code)
}

func TestRequireTenantAdmin_NoMatchingRole_Returns403(t *testing.T) {
	c, w := newTestContext()
	c.Set(middleware.CtxTenantRoles, []string{"some_other_role"})

	mw := middleware.RequireTenantAdmin()
	mw(c)

	assert.True(t, c.IsAborted())
	assert.Equal(t, http.StatusForbidden, w.Code)
}

func TestRequireTenantAdmin_PlatformOperator_Returns403(t *testing.T) {
	c, w := newTestContext()
	c.Set(middleware.CtxTenantRoles, []string{"platform_operator"})

	mw := middleware.RequireTenantAdmin()
	mw(c)

	assert.True(t, c.IsAborted())
	assert.Equal(t, http.StatusForbidden, w.Code)
}

func TestRequireTenantAdmin_NoRoles_Returns403(t *testing.T) {
	c, w := newTestContext()
	// No roles set at all.

	mw := middleware.RequireTenantAdmin()
	mw(c)

	assert.True(t, c.IsAborted())
	assert.Equal(t, http.StatusForbidden, w.Code)
}

func TestRequireTenantAdmin_MultipleRolesIncludingAdmin_CallsNext(t *testing.T) {
	c, _ := newTestContext()
	c.Set(middleware.CtxTenantRoles, []string{"some_role", "tenant_admin"})

	mw := middleware.RequireTenantAdmin()
	mw(c)

	assert.False(t, c.IsAborted())
}

// ─── UserID ──────────────────────────────────────────────────────────────────

func TestUserID_FromContextKey(t *testing.T) {
	c, _ := newTestContext()
	c.Set(middleware.CtxUserID, "user-abc")

	got := middleware.UserID(c)
	assert.Equal(t, "user-abc", got)
}

func TestUserID_FallbackFromHeader(t *testing.T) {
	c, _ := newTestContext()
	c.Request.Header.Set(middleware.HeaderUserID, "user-from-header")

	got := middleware.UserID(c)
	assert.Equal(t, "user-from-header", got)
}

func TestUserID_NeitherSet_ReturnsEmpty(t *testing.T) {
	c, _ := newTestContext()

	got := middleware.UserID(c)
	assert.Equal(t, "", got)
}

func TestUserID_ContextKeyTakesPrecedenceOverHeader(t *testing.T) {
	c, _ := newTestContext()
	c.Set(middleware.CtxUserID, "ctx-user")
	c.Request.Header.Set(middleware.HeaderUserID, "header-user")

	got := middleware.UserID(c)
	assert.Equal(t, "ctx-user", got)
}

// ─── TenantID ────────────────────────────────────────────────────────────────

func TestTenantID_FromContextKey(t *testing.T) {
	c, _ := newTestContext()
	c.Set(middleware.CtxTenantID, "tenant-xyz")

	got := middleware.TenantID(c)
	assert.Equal(t, "tenant-xyz", got)
}

func TestTenantID_FallbackFromHeader(t *testing.T) {
	c, _ := newTestContext()
	c.Request.Header.Set(middleware.HeaderTenantID, "tenant-from-header")

	got := middleware.TenantID(c)
	assert.Equal(t, "tenant-from-header", got)
}

// ─── TenantRoles ─────────────────────────────────────────────────────────────

func TestTenantRoles_FromContextKey(t *testing.T) {
	c, _ := newTestContext()
	c.Set(middleware.CtxTenantRoles, []string{"tenant_admin", "some_role"})

	got := middleware.TenantRoles(c)
	assert.Equal(t, []string{"tenant_admin", "some_role"}, got)
}

func TestTenantRoles_FallbackFromHeader_CommaSeparated(t *testing.T) {
	c, _ := newTestContext()
	c.Request.Header.Set(middleware.HeaderTenantRoles, "tenant_admin, platform_operator , viewer")

	got := middleware.TenantRoles(c)
	assert.Equal(t, []string{"tenant_admin", "platform_operator", "viewer"}, got)
}

func TestTenantRoles_EmptyHeader_ReturnsNil(t *testing.T) {
	c, _ := newTestContext()
	// No context key, no header.

	got := middleware.TenantRoles(c)
	assert.Nil(t, got)
}

func TestTenantRoles_ContextKeyNotStringSlice_FallsBackToHeader(t *testing.T) {
	c, _ := newTestContext()
	c.Set(middleware.CtxTenantRoles, 42) // wrong type
	c.Request.Header.Set(middleware.HeaderTenantRoles, "tenant_admin")

	got := middleware.TenantRoles(c)
	assert.Equal(t, []string{"tenant_admin"}, got)
}

// ─── RequireInternalCaller ────────────────────────────────────────────────────
//
// principalFromXFCC is unexported and is fully exercised via RequireInternalCaller,
// which passes c.GetHeader("X-Forwarded-Client-Cert") into it.

// TestRequireInternalCaller_EmptyAllowedPrincipal_CallsNext verifies the dev-bypass
// branch: when allowedPrincipal == "" all callers are admitted (c.Next() called).
func TestRequireInternalCaller_EmptyAllowedPrincipal_CallsNext(t *testing.T) {
	c, w := newTestContext()

	mw := middleware.RequireInternalCaller("")
	mw(c)

	assert.False(t, c.IsAborted())
	assert.Equal(t, http.StatusOK, w.Code)
}

// TestRequireInternalCaller_MatchingPrincipal_CallsNext verifies the happy path:
// when the XFCC URI matches the expected principal exactly, the request proceeds.
func TestRequireInternalCaller_MatchingPrincipal_CallsNext(t *testing.T) {
	c, w := newTestContext()
	// Istio appends: Hash=…;Subject="";URI=spiffe://cluster.local/ns/jobs/sa/notification-jobs
	// principalFromXFCC strips "spiffe://" and returns the remainder.
	c.Request.Header.Set("X-Forwarded-Client-Cert",
		`Hash=abc;Subject="";URI=spiffe://cluster.local/ns/jobs/sa/notification-jobs`)

	mw := middleware.RequireInternalCaller("cluster.local/ns/jobs/sa/notification-jobs")
	mw(c)

	assert.False(t, c.IsAborted())
	assert.Equal(t, http.StatusOK, w.Code)
}

// TestRequireInternalCaller_MismatchedPrincipal_Returns403 verifies the deny path:
// when the XFCC principal does not match, the request is aborted with 403.
func TestRequireInternalCaller_MismatchedPrincipal_Returns403(t *testing.T) {
	c, w := newTestContext()
	c.Request.Header.Set("X-Forwarded-Client-Cert",
		`Hash=abc;Subject="";URI=spiffe://cluster.local/ns/other/sa/other-svc`)

	mw := middleware.RequireInternalCaller("cluster.local/ns/jobs/sa/notification-jobs")
	mw(c)

	assert.True(t, c.IsAborted())
	assert.Equal(t, http.StatusForbidden, w.Code)
}

// TestRequireInternalCaller_EmptyXFCCHeader_Returns403 covers principalFromXFCC("")
// fast-return: an empty XFCC header produces "" which cannot match a non-empty principal.
func TestRequireInternalCaller_EmptyXFCCHeader_Returns403(t *testing.T) {
	c, w := newTestContext()
	// No X-Forwarded-Client-Cert header set → c.GetHeader returns "".

	mw := middleware.RequireInternalCaller("cluster.local/ns/jobs/sa/notification-jobs")
	mw(c)

	assert.True(t, c.IsAborted())
	assert.Equal(t, http.StatusForbidden, w.Code)
}

// TestRequireInternalCaller_MultiCertXFCC_UsesLastElement verifies that
// principalFromXFCC picks the last comma-separated element when the header
// contains multiple chained certs (Istio APPEND_FORWARD behaviour).
func TestRequireInternalCaller_MultiCertXFCC_UsesLastElement(t *testing.T) {
	c, w := newTestContext()
	// Two comma-separated certificates; principal is extracted from the last one.
	c.Request.Header.Set("X-Forwarded-Client-Cert",
		`Hash=aaa;URI=spiffe://cluster.local/ns/ingress/sa/ingress-gw,`+
			`Hash=bbb;URI=spiffe://cluster.local/ns/jobs/sa/notification-jobs`)

	mw := middleware.RequireInternalCaller("cluster.local/ns/jobs/sa/notification-jobs")
	mw(c)

	assert.False(t, c.IsAborted())
	assert.Equal(t, http.StatusOK, w.Code)
}

// TestRequireInternalCaller_NoURIPairInXFCC_Returns403 covers principalFromXFCC
// returning "" when no URI= key exists among the semicolon-delimited pairs.
func TestRequireInternalCaller_NoURIPairInXFCC_Returns403(t *testing.T) {
	c, w := newTestContext()
	// Valid-looking XFCC header but no URI= pair.
	c.Request.Header.Set("X-Forwarded-Client-Cert", `Hash=abc;Subject="CN=foo"`)

	mw := middleware.RequireInternalCaller("cluster.local/ns/jobs/sa/notification-jobs")
	mw(c)

	assert.True(t, c.IsAborted())
	assert.Equal(t, http.StatusForbidden, w.Code)
}

// TestRequireInternalCaller_QuotedURIValue_StripsQuotes verifies that
// principalFromXFCC trims surrounding double-quotes from the URI value.
func TestRequireInternalCaller_QuotedURIValue_StripsQuotes(t *testing.T) {
	c, w := newTestContext()
	// URI value wrapped in double quotes as some Envoy versions produce.
	c.Request.Header.Set("X-Forwarded-Client-Cert",
		`Hash=abc;URI="spiffe://cluster.local/ns/jobs/sa/notification-jobs"`)

	mw := middleware.RequireInternalCaller("cluster.local/ns/jobs/sa/notification-jobs")
	mw(c)

	assert.False(t, c.IsAborted())
	assert.Equal(t, http.StatusOK, w.Code)
}

// TestRequireInternalCaller_CaseInsensitiveURIKey_Matches verifies the EqualFold
// comparison: "uri=" (lowercase) is treated the same as "URI=".
func TestRequireInternalCaller_CaseInsensitiveURIKey_Matches(t *testing.T) {
	c, w := newTestContext()
	// Use lowercase "uri=" key.
	c.Request.Header.Set("X-Forwarded-Client-Cert",
		`Hash=abc;uri=spiffe://cluster.local/ns/jobs/sa/notification-jobs`)

	mw := middleware.RequireInternalCaller("cluster.local/ns/jobs/sa/notification-jobs")
	mw(c)

	assert.False(t, c.IsAborted())
	assert.Equal(t, http.StatusOK, w.Code)
}

// ─── three-level fallback level-1: gincommon.RequestContext ───────────────────

// TestUserID_FromRequestContext verifies the level-1 (gincommon.RequestContext) path.
func TestUserID_FromRequestContext(t *testing.T) {
	c, _ := newTestContext()
	rc := &gincommon.RequestContextData{UserID: "rc-user-123"}
	c.Set(gincommon.RequestContextKey, rc)

	got := middleware.UserID(c)
	assert.Equal(t, "rc-user-123", got)
}

// TestTenantID_FromRequestContext verifies the level-1 path for TenantID.
func TestTenantID_FromRequestContext(t *testing.T) {
	c, _ := newTestContext()
	rc := &gincommon.RequestContextData{TenantID: "rc-tenant-abc"}
	c.Set(gincommon.RequestContextKey, rc)

	got := middleware.TenantID(c)
	assert.Equal(t, "rc-tenant-abc", got)
}

// TestTenantRoles_FromRequestContext verifies the level-1 path for TenantRoles.
func TestTenantRoles_FromRequestContext(t *testing.T) {
	c, _ := newTestContext()
	rc := &gincommon.RequestContextData{Roles: []string{"tenant_admin", "viewer"}}
	c.Set(gincommon.RequestContextKey, rc)

	got := middleware.TenantRoles(c)
	assert.Equal(t, []string{"tenant_admin", "viewer"}, got)
}

// ─── ctx-key type-assertion failure for UserID and TenantID ──────────────────

// TestUserID_ContextKeyWrongType_FallsBackToHeader covers the branch where
// a non-string is stored under CtxUserID — the type assertion fails and
// execution falls through to the header.
func TestUserID_ContextKeyWrongType_FallsBackToHeader(t *testing.T) {
	c, _ := newTestContext()
	c.Set(middleware.CtxUserID, 42) // wrong type: int instead of string
	c.Request.Header.Set(middleware.HeaderUserID, "header-user")

	got := middleware.UserID(c)
	assert.Equal(t, "header-user", got)
}

// TestTenantID_ContextKeyWrongType_FallsBackToHeader covers the analogous
// type-assertion failure for CtxTenantID.
func TestTenantID_ContextKeyWrongType_FallsBackToHeader(t *testing.T) {
	c, _ := newTestContext()
	c.Set(middleware.CtxTenantID, 99) // wrong type
	c.Request.Header.Set(middleware.HeaderTenantID, "header-tenant")

	got := middleware.TenantID(c)
	assert.Equal(t, "header-tenant", got)
}

// ─── TenantID neither-set → empty string ─────────────────────────────────────

// TestTenantID_NeitherSet_ReturnsEmpty is the TenantID equivalent of
// TestUserID_NeitherSet_ReturnsEmpty — no ctx key and no header.
func TestTenantID_NeitherSet_ReturnsEmpty(t *testing.T) {
	c, _ := newTestContext()

	got := middleware.TenantID(c)
	assert.Equal(t, "", got)
}

// ─── TenantRoles blank-segment filtering ─────────────────────────────────────

// TestTenantRoles_HeaderWithBlankSegments_FiltersEmptyEntries exercises the
// `if t != "" { trimmed = append(...) }` guard inside the split loop.
// A header like "role1,,role2" contains an empty segment between the two commas.
func TestTenantRoles_HeaderWithBlankSegments_FiltersEmptyEntries(t *testing.T) {
	c, _ := newTestContext()
	// Two empty segments: one between the commas, one at the end.
	c.Request.Header.Set(middleware.HeaderTenantRoles, "tenant_admin,,viewer,")

	got := middleware.TenantRoles(c)
	assert.Equal(t, []string{"tenant_admin", "viewer"}, got)
}

// TestTenantRoles_HeaderWithWhitespaceOnlySegment_FiltersIt verifies that a segment
// consisting solely of whitespace is also excluded after TrimSpace.
func TestTenantRoles_HeaderWithWhitespaceOnlySegment_FiltersIt(t *testing.T) {
	c, _ := newTestContext()
	c.Request.Header.Set(middleware.HeaderTenantRoles, " ,tenant_admin, , viewer ")

	got := middleware.TenantRoles(c)
	assert.Equal(t, []string{"tenant_admin", "viewer"}, got)
}

// ─── smoke: newTestContext helper validation ──────────────────────────────────

// TestNewTestContext_ReturnsNonNil is a micro-sanity check that newTestContext
// (defined in middleware_tenant_test.go) works correctly.
func TestNewTestContext_ReturnsNonNilContextAndRecorder(t *testing.T) {
	c, w := newTestContext()
	require.NotNil(t, c)
	require.NotNil(t, w)
}
