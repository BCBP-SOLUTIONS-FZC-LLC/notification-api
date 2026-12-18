package port

import (
	"context"

	domain "github.com/BCBP-SOLUTIONS-FZC-LLC/notification-api/internal/core/domain"
	pgcommon "github.com/BCBP-SOLUTIONS-FZC-LLC/platform-pgcommon/v2/pkg/pgcommon"
	"github.com/google/uuid"
)

// ChatRepository owns chat_integrations and chat_user_links (LLD §4.3.4, §4.3.5).
// All operations are RLS-scoped. CI-1: external_tenant_id is set at insert, never updated.
type ChatRepository interface {
	// Integration operations (chat_integrations)

	// GetActiveIntegration returns the active integration for a provider, or nil.
	GetActiveIntegration(ctx context.Context, tx pgcommon.Tx, tenantID uuid.UUID, provider string) (*domain.ChatIntegration, error)

	// GetIntegrationByExternalID looks up an integration by its provider tenant ID (CI-1).
	// Used by provider callbacks (CB-1, CB-2) — tenant identity never comes from headers.
	GetIntegrationByExternalID(ctx context.Context, tx pgcommon.Tx, provider, externalTenantID string) (*domain.ChatIntegration, error)

	// ListIntegrations returns Slack and Teams integration state (T-3).
	ListIntegrations(ctx context.Context, tx pgcommon.Tx, tenantID uuid.UUID) ([]domain.ChatIntegration, error)

	// InsertIntegration inserts a new integration row (T-5, T-9).
	InsertIntegration(ctx context.Context, tx pgcommon.Tx, ci domain.ChatIntegration) error

	// RevokeIntegration marks the integration revoked (T-7, T-11, CB-1).
	RevokeIntegration(ctx context.Context, tx pgcommon.Tx, integrationID uuid.UUID) error

	// SetDefaultChannel updates default_channel_ref (T-6, T-10).
	SetDefaultChannel(ctx context.Context, tx pgcommon.Tx, tenantID uuid.UUID, provider, channelRef string) (bool, error)

	// User link operations (chat_user_links)

	// GetUserLink returns the link for a user+provider, or nil.
	GetUserLink(ctx context.Context, tx pgcommon.Tx, tenantID, userID uuid.UUID, provider string) (*domain.ChatUserLink, error)

	// GetUserLinksByTenantUser returns all links for a user (U-9).
	GetUserLinksByTenantUser(ctx context.Context, tx pgcommon.Tx, tenantID, userID uuid.UUID) ([]domain.ChatUserLink, error)

	// UpsertUserLinkStatus upserts status=matched (U-10 relink).
	UpsertUserLinkStatus(ctx context.Context, tx pgcommon.Tx, tenantID, userID, integrationID uuid.UUID, status string) error

	// ConfirmUserLink transitions matched → confirmed (U-11, CL-1).
	ConfirmUserLink(ctx context.Context, tx pgcommon.Tx, tenantID, userID, integrationID uuid.UUID) (bool, error)

	// UnlinkUser sets status=unlinked (U-12).
	UnlinkUser(ctx context.Context, tx pgcommon.Tx, tenantID, userID, integrationID uuid.UUID) error

	// UnlinkAllForIntegration unlinks all users when an integration is revoked (T-7, T-11, CB-1).
	UnlinkAllForIntegration(ctx context.Context, tx pgcommon.Tx, integrationID uuid.UUID) error

	// UpsertConversationRefByExternalUser stores the Teams ConversationReference (CB-2).
	UpsertConversationRefByExternalUser(ctx context.Context, tx pgcommon.Tx, integrationID uuid.UUID, externalUserID string, conversationRef []byte) error
}
