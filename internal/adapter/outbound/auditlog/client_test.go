package auditlog

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestNew_ReturnsNonNil(t *testing.T) {
	c := New("http://localhost:9000")
	require.NotNil(t, c)
}

// WriteSettingsChanged — 2xx response → nil error
func TestWriteSettingsChanged_Success(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		assert.Equal(t, http.MethodPost, r.Method)
		assert.Contains(t, r.URL.Path, auditEntryPath)
		assert.Equal(t, systemUserID, r.Header.Get("x-user-id"))
		assert.Equal(t, "notification-system", r.Header.Get("x-tenant-roles"))
		assert.NotEmpty(t, r.Header.Get("x-tenant-id"))
		assert.NotEmpty(t, r.Header.Get(idempotencyKeyHeader))
		w.WriteHeader(http.StatusCreated)
	}))
	defer srv.Close()

	c := New(srv.URL)
	err := c.WriteSettingsChanged(context.Background(), "actor-uuid", "tenant-uuid")
	assert.NoError(t, err)
}

// WriteSettingsChanged — non-2xx → error
func TestWriteSettingsChanged_Non2xx_ReturnsError(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusBadRequest)
	}))
	defer srv.Close()

	c := New(srv.URL)
	err := c.WriteSettingsChanged(context.Background(), "actor", "tenant")
	assert.Error(t, err, "non-2xx response must be returned as error")
}

// WriteSettingsChanged — network error → error
func TestWriteSettingsChanged_NetworkError_ReturnsError(t *testing.T) {
	c := New("http://127.0.0.1:1") // nothing listening
	err := c.WriteSettingsChanged(context.Background(), "actor", "tenant")
	assert.Error(t, err)
}

// WriteSuppressionRemoved — 2xx response → nil error
func TestWriteSuppressionRemoved_Success(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		assert.Equal(t, http.MethodPost, r.Method)
		assert.Equal(t, systemUserID, r.Header.Get("x-user-id"))
		assert.Equal(t, "notification-system", r.Header.Get("x-tenant-roles"))
		w.WriteHeader(http.StatusNoContent)
	}))
	defer srv.Close()

	c := New(srv.URL)
	err := c.WriteSuppressionRemoved(context.Background(), "actor-uuid", "tenant-uuid", []byte("hash"), "hard_bounce")
	assert.NoError(t, err)
}

// WriteSuppressionRemoved — non-2xx → error
func TestWriteSuppressionRemoved_Non2xx_ReturnsError(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusInternalServerError)
	}))
	defer srv.Close()

	c := New(srv.URL)
	err := c.WriteSuppressionRemoved(context.Background(), "actor", "tenant", []byte("h"), "complaint")
	assert.Error(t, err)
}

// WriteSuppressionRemoved — network error → error
func TestWriteSuppressionRemoved_NetworkError_ReturnsError(t *testing.T) {
	c := New("http://127.0.0.1:1")
	err := c.WriteSuppressionRemoved(context.Background(), "actor", "tenant", []byte("h"), "operator")
	assert.Error(t, err)
}
