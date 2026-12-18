package unit

import (
	middleware "github.com/BCBP-SOLUTIONS-FZC-LLC/notification-api/internal/adapter/inbound/http/middleware"
	"testing"

	gincommon "github.com/BCBP-SOLUTIONS-FZC-LLC/platform-gincommon/v2/pkg/gincommon"
	"github.com/stretchr/testify/assert"
)

// ─── GUCBridgeMiddleware ──────────────────────────────────────────────────────

// TestGUCBridgeMiddleware_NoRequestContext verifies that when no gincommon
// RequestContext has been set in the gin context (the normal unit-test scenario
// since we don't run the full gincommon middleware stack), the middleware does
// not panic and simply calls c.Next().
func TestGUCBridgeMiddleware_NoRequestContext_DoesNotPanic(t *testing.T) {
	c, _ := newTestContext()

	mw := middleware.GUCBridgeMiddleware()
	assert.NotPanics(t, func() {
		mw(c)
	})

	// Middleware ran and did not abort.
	assert.False(t, c.IsAborted())
}

// TestGUCBridgeMiddleware_ReturnsHandlerFunc verifies the factory returns a
// non-nil handler.
func TestGUCBridgeMiddleware_ReturnsNonNilHandler(t *testing.T) {
	mw := middleware.GUCBridgeMiddleware()
	assert.NotNil(t, mw)
}

// TestGUCBridgeMiddleware_WithRequestContext_DoesNotPanicAndCallsNext
// populates a gincommon.RequestContextData (the exported alias for the internal
// domain.RequestContext) so gincommon.RequestContext(c) returns a non-nil value
// and the middleware executes the happy path (WithGUCSet branch).
func TestGUCBridgeMiddleware_WithRequestContext_DoesNotPanicAndCallsNext(t *testing.T) {
	c, _ := newTestContext()

	rc := &gincommon.RequestContextData{
		TenantID: "tenant-abc",
		UserID:   "user-xyz",
		Roles:    []string{"tenant_admin"},
	}
	// Inject as *domain.RequestContext under the key gincommon.RequestContext reads.
	c.Set(gincommon.RequestContextKey, rc)

	mw := middleware.GUCBridgeMiddleware()
	assert.NotPanics(t, func() {
		mw(c)
	})
	assert.False(t, c.IsAborted())
}
