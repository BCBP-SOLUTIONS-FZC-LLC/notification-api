package routes

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	gincommon "github.com/BCBP-SOLUTIONS-FZC-LLC/platform-gincommon/v2/pkg/gincommon"
	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func init() {
	gin.SetMode(gin.TestMode)
}

// ─── requireJSONContentType ───────────────────────────────────────────────────

func TestRequireJSONContentType_POST_WithJSON_CallsNext(t *testing.T) {
	w := httptest.NewRecorder()
	c, _ := gin.CreateTestContext(w)
	c.Request, _ = http.NewRequest(http.MethodPost, "/", strings.NewReader(`{}`))
	c.Request.Header.Set("Content-Type", "application/json")

	mw := requireJSONContentType()
	mw(c)

	assert.False(t, c.IsAborted())
}

func TestRequireJSONContentType_POST_WithoutJSON_Returns415(t *testing.T) {
	w := httptest.NewRecorder()
	c, _ := gin.CreateTestContext(w)
	c.Request, _ = http.NewRequest(http.MethodPost, "/", strings.NewReader(`body`))
	c.Request.Header.Set("Content-Type", "text/plain")

	mw := requireJSONContentType()
	mw(c)

	assert.True(t, c.IsAborted())
	assert.Equal(t, http.StatusUnsupportedMediaType, w.Code)
}

func TestRequireJSONContentType_PUT_WithoutContentType_Returns415(t *testing.T) {
	w := httptest.NewRecorder()
	c, _ := gin.CreateTestContext(w)
	c.Request, _ = http.NewRequest(http.MethodPut, "/", strings.NewReader(`{}`))

	mw := requireJSONContentType()
	mw(c)

	assert.True(t, c.IsAborted())
	assert.Equal(t, http.StatusUnsupportedMediaType, w.Code)
}

func TestRequireJSONContentType_GET_NoContentType_CallsNext(t *testing.T) {
	w := httptest.NewRecorder()
	c, _ := gin.CreateTestContext(w)
	c.Request, _ = http.NewRequest(http.MethodGet, "/", nil)

	mw := requireJSONContentType()
	mw(c)

	assert.False(t, c.IsAborted())
}

func TestRequireJSONContentType_DELETE_NoContentType_CallsNext(t *testing.T) {
	w := httptest.NewRecorder()
	c, _ := gin.CreateTestContext(w)
	c.Request, _ = http.NewRequest(http.MethodDelete, "/", nil)

	mw := requireJSONContentType()
	mw(c)

	assert.False(t, c.IsAborted())
}

func TestRequireJSONContentType_PATCH_WithJSON_CallsNext(t *testing.T) {
	w := httptest.NewRecorder()
	c, _ := gin.CreateTestContext(w)
	c.Request, _ = http.NewRequest(http.MethodPatch, "/", strings.NewReader(`{}`))
	c.Request.Header.Set("Content-Type", "application/json")

	mw := requireJSONContentType()
	mw(c)

	assert.False(t, c.IsAborted())
}

func TestRequireJSONContentType_Response_HasProblemJSONContentType(t *testing.T) {
	w := httptest.NewRecorder()
	c, _ := gin.CreateTestContext(w)
	c.Request, _ = http.NewRequest(http.MethodPost, "/", strings.NewReader(`body`))
	c.Request.Header.Set("Content-Type", "text/plain")

	mw := requireJSONContentType()
	mw(c)

	assert.Equal(t, "application/problem+json", w.Header().Get("Content-Type"))
}

// ─── Register ─────────────────────────────────────────────────────────────────
//
// ObservabilityMiddlewares requires a ServiceName and a domain/service/environment
// that are in the platform registry vocabulary.
// Registry (embedded in platform-gincommon/v2@v2.9.0):
//   domains:      notifications, iam, workflow, billing, tender_management, ...
//   environments: local, dev, staging, prod
//
// We use domain="notifications" and environment="local" so the registry accepts
// the identity without network access.

func testGinConfig() gincommon.Config {
	return gincommon.Config{
		ServiceName: "notification-api",
		Domain:      "notifications",
		Environment: "local",
	}
}

// TestRegister_DoesNotPanic verifies that Register with a valid gincommon.Config
// does not panic. Handler fields are nil — gin records but never invokes them
// during route registration.
func TestRegister_DoesNotPanic(t *testing.T) {
	r := gin.New()
	cfg := Config{GincommonConfig: testGinConfig()}

	require.NotPanics(t, func() {
		Register(r, Handlers{}, cfg)
	})
}

func TestRegister_RoutesRegistered(t *testing.T) {
	r := gin.New()
	Register(r, Handlers{}, Config{GincommonConfig: testGinConfig()})

	assert.Greater(t, len(r.Routes()), 0,
		"at least one route must be registered after Register()")
}

func TestRegister_APIv1NotificationsRoute(t *testing.T) {
	r := gin.New()
	Register(r, Handlers{}, Config{GincommonConfig: testGinConfig()})

	paths := collectPaths(r)
	assert.True(t, containsPrefix(paths, "/api/v1/notifications"),
		"expected at least one /api/v1/notifications/* route")
}

func TestRegister_InternalSystemRoute(t *testing.T) {
	r := gin.New()
	Register(r, Handlers{}, Config{GincommonConfig: testGinConfig()})

	paths := collectPaths(r)
	assert.Contains(t, paths, "/internal/v1/notifications/system",
		"expected /internal/v1/notifications/system route")
}

func TestRegister_HooksSlackEventsRoute(t *testing.T) {
	r := gin.New()
	Register(r, Handlers{}, Config{GincommonConfig: testGinConfig()})

	paths := collectPaths(r)
	assert.Contains(t, paths, "/hooks/slack/events",
		"expected /hooks/slack/events route")
}

func TestRegister_IntegrationsSlackCallbackRoute(t *testing.T) {
	r := gin.New()
	Register(r, Handlers{}, Config{GincommonConfig: testGinConfig()})

	paths := collectPaths(r)
	assert.Contains(t, paths, "/integrations/slack/callback",
		"expected /integrations/slack/callback route")
}

// ─── helpers ──────────────────────────────────────────────────────────────────

func collectPaths(r *gin.Engine) []string {
	routes := r.Routes()
	paths := make([]string, 0, len(routes))
	for _, route := range routes {
		paths = append(paths, route.Path)
	}
	return paths
}

func containsPrefix(paths []string, prefix string) bool {
	for _, p := range paths {
		if strings.HasPrefix(p, prefix) {
			return true
		}
	}
	return false
}
