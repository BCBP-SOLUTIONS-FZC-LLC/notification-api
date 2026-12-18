package port

import (
	"context"

	"github.com/BCBP-SOLUTIONS-FZC-LLC/notification-api/internal/core/domain"
)

// ── Inbound service interfaces ─────────────────────────────────────────────
// These are the contracts the inbound HTTP adapter depends on.
// Concrete implementations live in internal/core/service/; tests inject fakes.

// InboxService is the read and write API for the in-app notification inbox (U-1–U-6).
type InboxService interface {
	// List returns up to p.Limit+1 notifications so the handler can detect the next page.
	List(ctx context.Context, tenantID, userID string, p domain.ListInboxParams) ([]domain.Notification, error)
	// UnreadCount returns the unread badge count — Valkey primary, SQL fallback (U-3).
	UnreadCount(ctx context.Context, tenantID, userID string) (int64, error)
	// MarkRead marks one notification read and writes a NotificationRead outbox row (U-4).
	MarkRead(ctx context.Context, tenantID, userID, notifID string) error
	// MarkAllRead marks all unread notifications read and writes a NotificationRead outbox
	// row with all_before (U-5).
	MarkAllRead(ctx context.Context, tenantID, userID string) error
	// Archive sets archived_at on one notification; idempotent (U-6).
	Archive(ctx context.Context, tenantID, userID, notifID string) error
}

// SlackService manages the Slack OAuth install flow, token storage in OpenBao,
// and revocation handling (T-4, T-5, T-7, CB-1).
type SlackService interface {
	// InstallURL mints a single-use HMAC state token and returns the Slack OAuth authorize URL (T-4).
	InstallURL(ctx context.Context, tenantID, userID string) (string, error)
	// HandleCallback validates the state token, exchanges the code, writes to OpenBao,
	// inserts chat_integrations, and returns the redirect URL plus tenantID and
	// installerID so the handler can write the AL-5 audit entry (T-5).
	HandleCallback(ctx context.Context, state, code string) (redirectURL, tenantID, installerID string, err error)
	// Revoke revokes the bot token at Slack, deletes the OpenBao secret, and cancels
	// pending deliveries (T-7, admin-initiated).
	Revoke(ctx context.Context, tenantID, adminUserID string) error
	// RevokeByExternalID handles Slack app_uninstalled / tokens_revoked callbacks (CB-1).
	RevokeByExternalID(ctx context.Context, slackTeamID string) error
	// VerifySignature verifies the Slack Events API HMAC-SHA256 signature (CB-1).
	VerifySignature(timestamp, rawBody, signature string) error
}

// TeamsService manages the Teams admin-consent flow and uninstallation (T-8, T-9, T-11).
type TeamsService interface {
	// InstallURL mints a state token and returns the Entra admin-consent redirect URL (T-8).
	InstallURL(ctx context.Context, tenantID, userID string) (string, error)
	// HandleCallback validates the state token, stores the Entra tenant ID,
	// inserts chat_integrations, and returns the redirect URL plus tenantID and
	// installerID so the handler can write the AL-5 audit entry (T-9).
	HandleCallback(ctx context.Context, state, entraTeamID, adminConsent string) (redirectURL, tenantID, installerID string, err error)
	// Uninstall cancels pending Teams deliveries and marks the integration revoked (T-11).
	Uninstall(ctx context.Context, tenantID, adminUserID string) error
}

// SystemSendService handles the mesh-only system-send route (I-1).
type SystemSendService interface {
	// Execute inserts one notifications row per recipient and writes the outbox event.
	// Returns the count of rows written (or already existing via ON CONFLICT DO NOTHING).
	Execute(ctx context.Context, req domain.SystemSendRequest) (int, error)
}
