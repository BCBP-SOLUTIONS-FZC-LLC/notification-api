package unit

import (
	"context"
	"github.com/BCBP-SOLUTIONS-FZC-LLC/notification-api/internal/adapter/outbound/logger"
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

// ─── New ─────────────────────────────────────────────────────────────────────

func TestNew_Development_ReturnsNonNilLogger(t *testing.T) {
	l, err := logger.New("development")
	require.NoError(t, err)
	assert.NotNil(t, l)
}

func TestNew_Production_ReturnsNonNilLogger(t *testing.T) {
	l, err := logger.New("production")
	require.NoError(t, err)
	assert.NotNil(t, l)
}

// ─── FromContext ──────────────────────────────────────────────────────────────

func TestFromContext_Background_ReturnsNonNil(t *testing.T) {
	l := logger.FromContext(context.Background())
	assert.NotNil(t, l)
}

func TestFromContext_CancelledContext_ReturnsNonNil(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	l := logger.FromContext(ctx)
	assert.NotNil(t, l)
}

// ─── FromGin ─────────────────────────────────────────────────────────────────

func TestFromGin_ValidContext_ReturnsNonNil(t *testing.T) {
	w := httptest.NewRecorder()
	c, _ := gin.CreateTestContext(w)
	c.Request, _ = http.NewRequest(http.MethodGet, "/", nil)

	l := logger.FromGin(c)
	assert.NotNil(t, l)
}
