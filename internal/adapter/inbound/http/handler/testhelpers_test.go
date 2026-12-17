package handler

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/BCBP-SOLUTIONS-FZC-LLC/notification-api/internal/adapter/inbound/http/middleware"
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

// setParam adds a URL path parameter to gin.Context.
func setParam(c *gin.Context, key, value string) {
	c.Params = append(c.Params, gin.Param{Key: key, Value: value})
}

// assertCode asserts HTTP status code.
func assertCode(t *testing.T, w *httptest.ResponseRecorder, want int) {
	t.Helper()
	assert.Equal(t, want, w.Code)
}

// assertJSONCode asserts HTTP status AND the error code in the JSON body.
// Checks "errorCode" (RFC 9457 platform format from gincommon.AbortWithProblem)
// first, then falls back to "code" for responses written via c.JSON directly
// (e.g. Slack callback ack codes that intentionally bypass the problem renderer).
func assertJSONCode(t *testing.T, w *httptest.ResponseRecorder, wantStatus int, wantCode string) {
	t.Helper()
	assert.Equal(t, wantStatus, w.Code, "http status")
	var body map[string]any
	if err := json.Unmarshal(w.Body.Bytes(), &body); err == nil {
		got := body["errorCode"]
		if got == nil {
			got = body["code"]
		}
		assert.Equal(t, wantCode, got, "JSON error code")
	}
}
