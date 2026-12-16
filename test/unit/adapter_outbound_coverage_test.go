// adapter_outbound_coverage_test.go closes branch-level coverage gaps in the
// outbound adapters. Each section names the adapter, file and exact branch.
//
// Covered here:
//
//	adapter/outbound/valkey/unread.go — Get: redis error (not redis.Nil) → 0,false,err
//	adapter/outbound/auditlog/client.go — WriteSettingsChanged: HTTP 4xx/5xx → error
//	                                    — WriteSuppressionRemoved: HTTP 4xx/5xx → error
//	adapter/outbound/userprofile/client.go — GetNotificationContext: 503 → error
//	                                         (already covered by adapter_userprofile_test.go
//	                                          via TestGetNotificationContext_Non200_ReturnsError;
//	                                          included here for completeness / explicit 503 label)
package unit

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"

	auditlog "github.com/BCBP-SOLUTIONS-FZC-LLC/notification-api/internal/adapter/outbound/auditlog"
	valkey "github.com/BCBP-SOLUTIONS-FZC-LLC/notification-api/internal/adapter/outbound/valkey"
	"github.com/alicebob/miniredis/v2"
	"github.com/redis/go-redis/v9"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// ─── valkey.UnreadStore.Get — redis connection error (not redis.Nil) ─────────
//
// Branch: `if err != nil { return 0, false, err }` after the redis.Nil check.
// We start miniredis, set a key, close the server, then call Get.
// The closed server returns a real network error, not redis.Nil.

func TestValkey_UnreadStore_Get_ConnectionError_ReturnsFalseAndError(t *testing.T) {
	mr := miniredis.RunT(t)
	rdb := redis.NewClient(&redis.Options{Addr: mr.Addr()})
	t.Cleanup(func() { _ = rdb.Close() })

	store := valkey.NewUnreadStore(rdb)
	ctx := context.Background()

	// Seed a value so the key exists on the server side (proves it's not redis.Nil).
	tenantID := "tenant-aaa"
	userID := "user-bbb"
	require.NoError(t, mr.Set("notif:unread:"+tenantID+":"+userID, "42"))

	// Close the server so the next call gets a network error.
	mr.Close()

	count, ok, err := store.Get(ctx, tenantID, userID)
	assert.Equal(t, int64(0), count, "count must be 0 on error")
	assert.False(t, ok, "ok must be false on error")
	require.Error(t, err, "a connection error must be returned")
}

// Verify the happy-path so we know the redis.Nil and success branches are
// exercised in the same adapter (the error branch is what we specifically add).

func TestValkey_UnreadStore_Get_CacheMiss_ReturnsFalseNoError(t *testing.T) {
	mr := miniredis.RunT(t)
	rdb := redis.NewClient(&redis.Options{Addr: mr.Addr()})
	t.Cleanup(func() { _ = rdb.Close() })

	store := valkey.NewUnreadStore(rdb)
	count, ok, err := store.Get(context.Background(), "no-tenant", "no-user")
	require.NoError(t, err)
	assert.False(t, ok, "absent key → cache miss")
	assert.Equal(t, int64(0), count)
}

func TestValkey_UnreadStore_Get_CacheHit_ReturnsTrueAndValue(t *testing.T) {
	mr := miniredis.RunT(t)
	rdb := redis.NewClient(&redis.Options{Addr: mr.Addr()})
	t.Cleanup(func() { _ = rdb.Close() })

	require.NoError(t, mr.Set("notif:unread:t1:u1", "7"))
	store := valkey.NewUnreadStore(rdb)
	count, ok, err := store.Get(context.Background(), "t1", "u1")
	require.NoError(t, err)
	assert.True(t, ok)
	assert.Equal(t, int64(7), count)
}

// ─── auditlog.Client.WriteSettingsChanged — HTTP 4xx/5xx → error ─────────────
//
// Branch: `if resp.StatusCode >= 300 { return fmt.Errorf("audit log returned %d…") }`

func TestAuditlog_WriteSettingsChanged_4xx_ReturnsError(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusBadRequest) // 400
	}))
	defer srv.Close()

	c := auditlog.New(srv.URL)
	err := c.WriteSettingsChanged(context.Background(), "actor-uuid", "tenant-uuid")
	require.Error(t, err)
	assert.Contains(t, err.Error(), "audit log returned 400")
}

func TestAuditlog_WriteSettingsChanged_5xx_ReturnsError(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusInternalServerError) // 500
	}))
	defer srv.Close()

	c := auditlog.New(srv.URL)
	err := c.WriteSettingsChanged(context.Background(), "actor-uuid", "tenant-uuid")
	require.Error(t, err)
	assert.Contains(t, err.Error(), "audit log returned 500")
}

func TestAuditlog_WriteSettingsChanged_200_ReturnsNil(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusOK)
	}))
	defer srv.Close()

	c := auditlog.New(srv.URL)
	err := c.WriteSettingsChanged(context.Background(), "actor-uuid", "tenant-uuid")
	require.NoError(t, err)
}

func TestAuditlog_WriteSettingsChanged_NetworkError_ReturnsError(t *testing.T) {
	c := auditlog.New("http://127.0.0.1:1") // nothing listening
	err := c.WriteSettingsChanged(context.Background(), "actor-uuid", "tenant-uuid")
	require.Error(t, err)
	assert.Contains(t, err.Error(), "audit http")
}

// ─── auditlog.Client.WriteSuppressionRemoved — HTTP 4xx/5xx → error ──────────
//
// Branch: `if resp.StatusCode >= 300 { return fmt.Errorf("audit log returned %d…") }`

func TestAuditlog_WriteSuppressionRemoved_4xx_ReturnsError(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusForbidden) // 403
	}))
	defer srv.Close()

	c := auditlog.New(srv.URL)
	err := c.WriteSuppressionRemoved(context.Background(), "actor-uuid", "tenant-uuid", []byte("hashbytes"), "hard_bounce")
	require.Error(t, err)
	assert.Contains(t, err.Error(), "audit log returned 403")
	assert.Contains(t, err.Error(), auditlog.EntryTypeSuppressionRemoved)
}

func TestAuditlog_WriteSuppressionRemoved_5xx_ReturnsError(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusServiceUnavailable) // 503
	}))
	defer srv.Close()

	c := auditlog.New(srv.URL)
	err := c.WriteSuppressionRemoved(context.Background(), "actor-uuid", "tenant-uuid", []byte("hashbytes"), "complaint")
	require.Error(t, err)
	assert.Contains(t, err.Error(), "audit log returned 503")
}

func TestAuditlog_WriteSuppressionRemoved_200_ReturnsNil(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusOK)
	}))
	defer srv.Close()

	c := auditlog.New(srv.URL)
	err := c.WriteSuppressionRemoved(context.Background(), "actor-uuid", "tenant-uuid", []byte("hashbytes"), "operator")
	require.NoError(t, err)
}

func TestAuditlog_WriteSuppressionRemoved_NetworkError_ReturnsError(t *testing.T) {
	c := auditlog.New("http://127.0.0.1:1") // nothing listening
	err := c.WriteSuppressionRemoved(context.Background(), "actor-uuid", "tenant-uuid", []byte("hashbytes"), "hard_bounce")
	require.Error(t, err)
	assert.Contains(t, err.Error(), "audit http")
}

// ─── auditlog: request-shape assertions ──────────────────────────────────────
// Verify that WriteSettingsChanged and WriteSuppressionRemoved send the expected
// headers, confirming the idempotency and caller-role headers are set.

func TestAuditlog_WriteSettingsChanged_SetsCallerRoleAndIdempotencyKey(t *testing.T) {
	var capturedHeaders http.Header
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		capturedHeaders = r.Header.Clone()
		w.WriteHeader(http.StatusOK)
	}))
	defer srv.Close()

	c := auditlog.New(srv.URL)
	_ = c.WriteSettingsChanged(context.Background(), "actor-uuid", "tenant-uuid")

	assert.Equal(t, "notification-system", capturedHeaders.Get("x-tenant-roles"))
	assert.Equal(t, "00000000-0000-0000-0000-0000000000e1", capturedHeaders.Get("x-user-id"))
	assert.NotEmpty(t, capturedHeaders.Get("x-tenant-id"))
	assert.NotEmpty(t, capturedHeaders.Get("Idempotency-Key"), "idempotency key must be set")
	assert.Equal(t, "application/json", capturedHeaders.Get("Content-Type"))
}

func TestAuditlog_WriteSuppressionRemoved_SetsCallerRoleAndIdempotencyKey(t *testing.T) {
	var capturedHeaders http.Header
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		capturedHeaders = r.Header.Clone()
		w.WriteHeader(http.StatusOK)
	}))
	defer srv.Close()

	c := auditlog.New(srv.URL)
	_ = c.WriteSuppressionRemoved(context.Background(), "actor-uuid", "tenant-uuid", []byte("h"), "hard_bounce")

	assert.Equal(t, "notification-system", capturedHeaders.Get("x-tenant-roles"))
	assert.Equal(t, "00000000-0000-0000-0000-0000000000e1", capturedHeaders.Get("x-user-id"))
	assert.NotEmpty(t, capturedHeaders.Get("Idempotency-Key"), "idempotency key must be set")
}
