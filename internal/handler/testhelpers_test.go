package handler

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/BCBP-SOLUTIONS-FZC-LLC/notification-api/internal/middleware"
	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/assert"
)

func init() { gin.SetMode(gin.TestMode) }

// buildCtx creates a gin.Context with request + recorder.
// Sets tenantID and userID into gin context via middleware keys.
func buildCtx(method, path, body, tenantID, userID string) (*gin.Context, *httptest.ResponseRecorder) {
	w := httptest.NewRecorder()
	c, _ := gin.CreateTestContext(w)
	var r io.Reader
	if body != "" {
		r = strings.NewReader(body)
	} else {
		r = http.NoBody
	}
	req := httptest.NewRequestWithContext(context.Background(), method, path, r)
	req.Header.Set("Content-Type", "application/json")
	c.Request = req
	if tenantID != "" {
		c.Set(middleware.CtxTenantID, tenantID)
	}
	if userID != "" {
		c.Set(middleware.CtxUserID, userID)
	}
	return c, w
}

// withRoles adds roles to gin context (call after buildCtx).
func withRoles(c *gin.Context, roles ...string) {
	c.Set(middleware.CtxTenantRoles, roles)
}

// setParam adds a URL path parameter to gin.Context.
func setParam(c *gin.Context, key, value string) {
	c.Params = append(c.Params, gin.Param{Key: key, Value: value})
}

// assertCode asserts HTTP status code.
func assertCode(t *testing.T, w *httptest.ResponseRecorder, want int) {
	t.Helper()
	assert.Equal(t, want, w.Code)
}

// assertJSONCode asserts HTTP status AND the "code" field in the JSON body.
func assertJSONCode(t *testing.T, w *httptest.ResponseRecorder, wantStatus int, wantCode string) {
	t.Helper()
	assert.Equal(t, wantStatus, w.Code, "http status")
	var body map[string]any
	if err := json.Unmarshal(w.Body.Bytes(), &body); err == nil {
		assert.Equal(t, wantCode, body["code"], "JSON error code")
	}
}
