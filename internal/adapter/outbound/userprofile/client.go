// Package userprofile provides a client for the User Profile service.
// notification-api calls it in U-9 (GET /api/v1/me/channels) to fetch
// the caller's email address for the suppression check (C-IAM-12).
package userprofile

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"time"

	gincommon "github.com/BCBP-SOLUTIONS-FZC-LLC/platform-gincommon/v2/pkg/gincommon"
)

const (
	// notificationContextPath is the User Profile internal endpoint.
	// C-IAM-12 — notification-api must be in the User Profile's internalCallerPrincipals.
	notificationContextPath = "/api/v1/internal/users:notification-context"

	// systemUserID is the x-user-id sent on all calls to iam-user-profile.
	// iam-user-profile admits notification-system as its own principal on this
	// route (LLD rev 0.77); every other internal route refuses it with 403.
	systemUserID = "notification-system"

	// systemRole is the x-tenant-roles value required by the notification-context
	// route gate in iam-user-profile.
	systemRole = "notification-system"

	defaultTimeout = 5 * time.Second
)

// NotificationPreference is one entry from the notification_preferences array
// returned by iam-user-profile on the notification-context endpoint.
type NotificationPreference struct {
	EventType string `json:"event_type"`
	Channel   string `json:"channel"`
}

// NotificationContext is the full response from POST /internal/users:notification-context
// (iam-user-profile LLD rev 0.77). Fields are decoded but only Email is currently used
// by notification-api; the rest are available for future use.
//
// Schema guarantees from iam-user-profile:
//   - email is always present in the JSON object — it is null (not absent) when
//     the user has no primary address, is deleted, or has only a provisional placeholder.
//   - email_verified is true exactly when email is non-null.
//   - preferences is [] (empty slice) when no preferences have been set.
type NotificationContext struct {
	UserID        string                   `json:"user_id"`
	Email         *string                  `json:"email"`          // null when user has no verified address
	EmailVerified bool                     `json:"email_verified"` // true iff email is non-null
	DisplayName   string                   `json:"display_name"`
	Locale        string                   `json:"locale"`
	Status        string                   `json:"status"` // "active" | "disabled" | "deleted"
	Preferences   []NotificationPreference `json:"preferences"`
}

// Client is a lightweight HTTP client for the User Profile service.
type Client struct {
	baseURL    string
	httpClient *http.Client
}

// New returns a Client. baseURL is cfg.UserProfileBaseURL.
func New(baseURL string) *Client {
	return &Client{
		baseURL:    baseURL,
		httpClient: &http.Client{Timeout: defaultTimeout},
	}
}

// GetNotificationContext fetches the caller's email and notification-relevant
// profile fields. Returns a context with Email = nil when the user exists but
// has no email on record (not an error).
//
// On any HTTP error (network failure, non-2xx), returns a non-nil error —
// the U-9 handler maps this to 503 dependency_unavailable.
func (c *Client) GetNotificationContext(ctx context.Context, tenantID, userID string) (_ *NotificationContext, err error) {
	ctx, end := gincommon.StartSpan(ctx, "notification-api", "user_profile.notification_context",
		gincommon.WithSpanKind(gincommon.SpanKindClient),
		gincommon.WithSpanAttribute("peer.service", "iam-user-profile"),
	)
	defer func() { end(err) }()

	reqBody, _ := json.Marshal(map[string]any{
		"user_ids":  []string{userID},
		"tenant_id": tenantID,
	})

	req, err := http.NewRequestWithContext(ctx, http.MethodPost,
		c.baseURL+notificationContextPath, bytes.NewReader(reqBody))
	if err != nil {
		return nil, fmt.Errorf("user profile request: %w", err)
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("x-user-id", systemUserID)
	req.Header.Set("x-tenant-id", tenantID)
	req.Header.Set("x-tenant-roles", systemRole)
	gincommon.InjectTraceContext(ctx, req.Header)

	resp, err := c.httpClient.Do(req)
	if err != nil {
		return nil, fmt.Errorf("user profile call: %w", err)
	}
	defer func() { _ = resp.Body.Close() }()

	if resp.StatusCode == http.StatusNotFound {
		return &NotificationContext{UserID: userID}, nil
	}
	if resp.StatusCode >= 300 {
		err = fmt.Errorf("user profile returned HTTP %d", resp.StatusCode)
		return nil, err
	}

	var envelope struct {
		Users []NotificationContext `json:"users"`
	}
	if err = json.NewDecoder(resp.Body).Decode(&envelope); err != nil {
		return nil, fmt.Errorf("user profile decode: %w", err)
	}
	if len(envelope.Users) == 0 {
		return &NotificationContext{UserID: userID}, nil
	}
	return &envelope.Users[0], nil
}
