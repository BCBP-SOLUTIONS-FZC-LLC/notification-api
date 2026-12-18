// adapter_userprofile_gaps_test.go — closes coverage gaps in
// internal/adapter/outbound/userprofile/client.go that are not covered by
// the existing adapter_userprofile_test.go.
//
// Gaps closed:
//  1. Empty users slice (line 123-125): 200 response with {"users": []} returns
//     &NotificationContext{UserID: userID}, nil without error.
//  2. Success with null email (line 126): 200 response where email is JSON null
//     returns a non-nil *NotificationContext with Email == nil.
//  3. http.NewRequestWithContext error (lines 94-96): malformed base URL triggers
//     request construction failure → "user profile request: %w" error.
package unit

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	userprofile "github.com/BCBP-SOLUTIONS-FZC-LLC/notification-api/internal/adapter/outbound/userprofile"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// GAP 1: 200 response with empty users slice → returns context with nil email, nil error.
func TestGetNotificationContext_EmptyUsersSlice_ReturnsContextNoEmail(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]any{
			"users": []any{}, // empty slice
		})
	}))
	defer srv.Close()

	c := userprofile.New(srv.URL)
	nc, err := c.GetNotificationContext(context.Background(), "tenant-id", "user-id")
	require.NoError(t, err)
	require.NotNil(t, nc, "must return a non-nil NotificationContext")
	assert.Equal(t, "user-id", nc.UserID, "UserID must be set from the argument")
	assert.Nil(t, nc.Email, "Email must be nil when users slice is empty")
}

// GAP 2: 200 response with a user whose email is JSON null.
// Schema contract: email can be null (not absent) when user has no primary address.
func TestGetNotificationContext_NullEmail_ReturnsContextWithNilEmail(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		// email is JSON null — the *string field will be nil.
		_, _ = w.Write([]byte(`{"users":[{"user_id":"uid-null","email":null,"email_verified":false}]}`))
	}))
	defer srv.Close()

	c := userprofile.New(srv.URL)
	nc, err := c.GetNotificationContext(context.Background(), "tenant-id", "user-id")
	require.NoError(t, err)
	require.NotNil(t, nc, "must return a non-nil NotificationContext")
	assert.Nil(t, nc.Email, "null JSON email must produce nil *string field")
}

// GAP 3: http.NewRequestWithContext fails when baseURL contains a null byte,
// exercising the `if err != nil { return nil, fmt.Errorf("user profile request: %w", err) }` branch.
func TestGetNotificationContext_MalformedBaseURL_ReturnsRequestError(t *testing.T) {
	// A null byte in the URL causes net/url.Parse to fail inside NewRequestWithContext.
	c := userprofile.New("http://host\x00invalid")
	_, err := c.GetNotificationContext(context.Background(), "tenant", "user")
	require.Error(t, err)
	assert.Contains(t, err.Error(), "user profile request",
		"error must reference the request construction failure")
}
