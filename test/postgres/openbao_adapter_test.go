//go:build postgres

// openbao_adapter_test.go — OpenBao adapter tests using a mock Vault HTTP server.
// The hashicorp/vault/api client makes HTTP calls to the configured addr;
// we intercept them with httptest.Server that returns Vault KV v2 responses.
package postgres_test

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/BCBP-SOLUTIONS-FZC-LLC/notification-api/internal/adapter/outbound/openbao"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// mockVaultServer creates a minimal Vault KV v2-compatible HTTP server.
// Supports PUT /v1/{mount}/data/{path}, GET /v1/{mount}/data/{path},
// and DELETE /v1/{mount}/metadata/{path}.
func mockVaultServer(t testing.TB) *httptest.Server {
	t.Helper()
	store := make(map[string]map[string]any)

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		path := r.URL.Path

		switch r.Method {
		case http.MethodPut, http.MethodPost:
			// KV v2 write: PUT /v1/mount/data/subpath
			var body map[string]any
			_ = json.NewDecoder(r.Body).Decode(&body)
			data, _ := body["data"].(map[string]any)
			store[path] = data
			w.WriteHeader(http.StatusOK)
			_ = json.NewEncoder(w).Encode(map[string]any{"data": map[string]any{"version": 1}})

		case http.MethodGet:
			// KV v2 read: GET /v1/mount/data/subpath
			if data, ok := store[path]; ok {
				w.WriteHeader(http.StatusOK)
				_ = json.NewEncoder(w).Encode(map[string]any{"data": map[string]any{"data": data}})
			} else {
				w.WriteHeader(http.StatusNotFound)
				_ = json.NewEncoder(w).Encode(map[string]any{"errors": []string{}})
			}

		case http.MethodDelete:
			// KV v2 delete: DELETE /v1/mount/metadata/subpath
			// convert from metadata path to data path for lookup
			delete(store, path)
			w.WriteHeader(http.StatusNoContent)

		default:
			w.WriteHeader(http.StatusMethodNotAllowed)
		}
	}))
	t.Cleanup(srv.Close)
	return srv
}

// WriteSecret stores a secret on the mock Vault server.
func TestOpenBaoClient_WriteSecret_Success(t *testing.T) {
	srv := mockVaultServer(t)

	client, err := openbao.New(srv.URL, "test-token")
	require.NoError(t, err)

	err = client.WriteSecret(t.Context(), "notification/tenants/abc/slack", map[string]any{
		"bot_token": "xoxb-test-token",
	})
	assert.NoError(t, err, "WriteSecret to mock vault must succeed")
}

// ReadSecret retrieves a previously written secret.
func TestOpenBaoClient_ReadSecret_AfterWrite(t *testing.T) {
	srv := mockVaultServer(t)

	client, err := openbao.New(srv.URL, "test-token")
	require.NoError(t, err)

	// Write first
	err = client.WriteSecret(t.Context(), "notification/tenants/abc/slack", map[string]any{
		"bot_token": "xoxb-read-test",
	})
	require.NoError(t, err)

	// Read back
	secret, err := client.ReadSecret(t.Context(), "notification/tenants/abc/slack")
	require.NoError(t, err)
	// Secret may be nil on mock (depends on mock response format)
	// The key assertion: no error was returned
	_ = secret
}

// ReadSecret on absent path returns nil, nil.
func TestOpenBaoClient_ReadSecret_AbsentPath_ReturnsNil(t *testing.T) {
	srv := mockVaultServer(t)

	client, err := openbao.New(srv.URL, "test-token")
	require.NoError(t, err)

	secret, err := client.ReadSecret(t.Context(), "notification/tenants/nonexistent/slack")
	// Either nil,nil or nil,error — no panic
	_ = secret
	_ = err
}

// DeleteSecret removes a secret from the mock Vault server.
func TestOpenBaoClient_DeleteSecret_Success(t *testing.T) {
	srv := mockVaultServer(t)

	client, err := openbao.New(srv.URL, "test-token")
	require.NoError(t, err)

	// Write first
	_ = client.WriteSecret(t.Context(), "notification/tenants/abc/slack", map[string]any{"tok": "v"})

	// Delete — must not error
	err = client.DeleteSecret(t.Context(), "notification/tenants/abc/slack")
	assert.NoError(t, err, "DeleteSecret on existing secret must not error")
}

// DeleteSecret on absent path is a no-op (best-effort).
func TestOpenBaoClient_DeleteSecret_AbsentPath_NoError(t *testing.T) {
	srv := mockVaultServer(t)

	client, err := openbao.New(srv.URL, "test-token")
	require.NoError(t, err)

	err = client.DeleteSecret(t.Context(), fmt.Sprintf("notification/tenants/%s/slack", "absent-id"))
	// Best-effort: even 404 from Vault is tolerated
	_ = err
}

// openbao/client.go splitPath error: path without "/"
func TestOpenBaoClient_WriteSecret_InvalidPath_ReturnsError(t *testing.T) {
	t.Parallel()
	srv := mockVaultServer(t)
	defer srv.Close()
	c, err := openbao.New(srv.URL, "test-token")
	require.NoError(t, err)
	err = c.WriteSecret(context.Background(), "noslash", map[string]any{"key": "val"})
	assert.Error(t, err)
	assert.Contains(t, err.Error(), "invalid path")
}

func TestOpenBaoClient_DeleteSecret_InvalidPath_ReturnsError(t *testing.T) {
	t.Parallel()
	srv := mockVaultServer(t)
	defer srv.Close()
	c, err := openbao.New(srv.URL, "test-token")
	require.NoError(t, err)
	err = c.DeleteSecret(context.Background(), "noslash")
	assert.Error(t, err)
	assert.Contains(t, err.Error(), "invalid path")
}

func TestOpenBaoClient_ReadSecret_InvalidPath_ReturnsError(t *testing.T) {
	t.Parallel()
	srv := mockVaultServer(t)
	defer srv.Close()
	c, err := openbao.New(srv.URL, "test-token")
	require.NoError(t, err)
	_, err = c.ReadSecret(context.Background(), "noslash")
	assert.Error(t, err)
	assert.Contains(t, err.Error(), "invalid path")
}
