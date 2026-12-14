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
)

const (
	// notificationContextPath is the User Profile internal endpoint.
	// C-IAM-12 — notification-api must be in the User Profile's internalCallerPrincipals.
	notificationContextPath = "/api/v1/internal/users:notification-context"

	defaultTimeout = 5 * time.Second
)

// NotificationContext is the subset of the User Profile response needed by this service.
type NotificationContext struct {
	UserID string  `json:"user_id"`
	Email  *string `json:"email"` // nil when the user has no email on record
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
func (c *Client) GetNotificationContext(ctx context.Context, tenantID, userID string) (*NotificationContext, error) {
	reqBody, _ := json.Marshal(map[string]string{
		"user_id":   userID,
		"tenant_id": tenantID,
	})

	req, err := http.NewRequestWithContext(ctx, http.MethodPost,
		c.baseURL+notificationContextPath, bytes.NewReader(reqBody))
	if err != nil {
		return nil, fmt.Errorf("user profile request: %w", err)
	}
	req.Header.Set("Content-Type", "application/json")

	resp, err := c.httpClient.Do(req)
	if err != nil {
		return nil, fmt.Errorf("user profile call: %w", err)
	}
	defer func() { _ = resp.Body.Close() }()

	if resp.StatusCode == http.StatusNotFound {
		// User exists in IAM but has no profile record — treat email as absent.
		return &NotificationContext{UserID: userID}, nil
	}
	if resp.StatusCode >= 300 {
		return nil, fmt.Errorf("user profile returned HTTP %d", resp.StatusCode)
	}

	var nc NotificationContext
	if err := json.NewDecoder(resp.Body).Decode(&nc); err != nil {
		return nil, fmt.Errorf("user profile decode: %w", err)
	}
	return &nc, nil
}
