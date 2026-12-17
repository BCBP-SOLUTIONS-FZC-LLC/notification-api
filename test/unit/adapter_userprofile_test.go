package unit

import (
	"context"
	"encoding/json"
	userprofile "github.com/BCBP-SOLUTIONS-FZC-LLC/notification-api/internal/adapter/outbound/userprofile"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestNew_ReturnsNonNil(t *testing.T) {
	c := userprofile.New("http://localhost:9001")
	require.NotNil(t, c)
}

// Happy path: 200 response with email → returns context, nil error
func TestGetNotificationContext_Success_WithEmail(t *testing.T) {
	email := "user@example.com"
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		assert.Equal(t, http.MethodPost, r.Method)
		assert.Contains(t, r.URL.Path, "users:notification-context")
		assert.Equal(t, "notification-system", r.Header.Get("x-user-id"))
		assert.Equal(t, "tenant-id", r.Header.Get("x-tenant-id"))
		assert.Equal(t, "notification-system", r.Header.Get("x-tenant-roles"))
		w.Header().Set("Content-Type", "application/json")
		// Client expects {"users": [...]} envelope matching iam-user-profile response shape.
		_ = json.NewEncoder(w).Encode(map[string]any{
			"users": []userprofile.NotificationContext{{UserID: "uid", Email: &email}},
		})
	}))
	defer srv.Close()

	c := userprofile.New(srv.URL)
	nc, err := c.GetNotificationContext(context.Background(), "tenant-id", "user-id")
	require.NoError(t, err)
	require.NotNil(t, nc)
	require.NotNil(t, nc.Email)
	assert.Equal(t, email, *nc.Email)
}

// 404 response → returns context with nil email, nil error (user has no profile)
func TestGetNotificationContext_404_ReturnsNilEmail(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusNotFound)
	}))
	defer srv.Close()

	c := userprofile.New(srv.URL)
	nc, err := c.GetNotificationContext(context.Background(), "tenant", "user")
	require.NoError(t, err)
	require.NotNil(t, nc)
	assert.Nil(t, nc.Email, "404 means no profile → email should be nil")
}

// Non-200/non-404 → error
func TestGetNotificationContext_Non200_ReturnsError(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusServiceUnavailable)
	}))
	defer srv.Close()

	c := userprofile.New(srv.URL)
	_, err := c.GetNotificationContext(context.Background(), "tenant", "user")
	assert.Error(t, err)
}

// Network error → error
func TestGetNotificationContext_NetworkError_ReturnsError(t *testing.T) {
	c := userprofile.New("http://127.0.0.1:1")
	_, err := c.GetNotificationContext(context.Background(), "tenant", "user")
	assert.Error(t, err)
}

// Malformed JSON in response → error
func TestGetNotificationContext_MalformedJSON_ReturnsError(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte(`{bad json`))
	}))
	defer srv.Close()

	c := userprofile.New(srv.URL)
	_, err := c.GetNotificationContext(context.Background(), "tenant", "user")
	assert.Error(t, err)
}
