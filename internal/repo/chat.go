package repo

import (
	"context"
	"time"

	pgcommon "github.com/BCBP-SOLUTIONS-FZC-LLC/platform-pgcommon/v2/pkg/pgcommon"
	"github.com/google/uuid"
)

// ChatIntegration is a row from chat_integrations.
type ChatIntegration struct {
	ID                uuid.UUID
	TenantID          uuid.UUID
	Provider          string // "slack" or "teams"
	ExternalTenantID  string
	SecretPath        *string
	DefaultChannelRef *string
	State             string // "active", "revoked", "error"
	InstalledBy       uuid.UUID
	InstalledAt       time.Time
	RevokedAt         *time.Time
}

// ChatUserLink is a row from chat_user_links.
type ChatUserLink struct {
	ID              uuid.UUID
	TenantID        uuid.UUID
	UserID          uuid.UUID
	IntegrationID   uuid.UUID
	ExternalUserID  string
	ConversationRef []byte // raw JSONB
	Status          string // "matched","confirmed","unlinked","unavailable"
	UpdatedAt       time.Time
}

// ChatRepo handles database operations for chat_integrations and chat_user_links.
type ChatRepo struct{}

// GetActiveIntegration returns the active integration for a provider, or nil if none.
func (r *ChatRepo) GetActiveIntegration(ctx context.Context, tx pgcommon.Tx, tenantID uuid.UUID, provider string) (*ChatIntegration, error) {
	const sql = `
SELECT id, tenant_id, provider, external_tenant_id, secret_path,
       default_channel_ref, state, installed_by, installed_at, revoked_at
FROM   chat_integrations
WHERE  tenant_id = $1 AND provider = $2 AND state = 'active'
`
	var ci ChatIntegration
	err := tx.QueryRow(ctx, sql, tenantID, provider).Scan(
		&ci.ID, &ci.TenantID, &ci.Provider, &ci.ExternalTenantID, &ci.SecretPath,
		&ci.DefaultChannelRef, &ci.State, &ci.InstalledBy, &ci.InstalledAt, &ci.RevokedAt,
	)
	if err == pgcommon.ErrNoRows {
		return nil, nil
	}
	return &ci, err
}

// GetIntegrationByExternalID looks up a chat integration by the provider's
// external tenant ID (Slack team_id or Entra tenant ID). Used in callback handlers.
func (r *ChatRepo) GetIntegrationByExternalID(ctx context.Context, tx pgcommon.Tx, provider, externalTenantID string) (*ChatIntegration, error) {
	const sql = `
SELECT id, tenant_id, provider, external_tenant_id, secret_path,
       default_channel_ref, state, installed_by, installed_at, revoked_at
FROM   chat_integrations
WHERE  provider = $1 AND external_tenant_id = $2 AND state = 'active'
`
	var ci ChatIntegration
	err := tx.QueryRow(ctx, sql, provider, externalTenantID).Scan(
		&ci.ID, &ci.TenantID, &ci.Provider, &ci.ExternalTenantID, &ci.SecretPath,
		&ci.DefaultChannelRef, &ci.State, &ci.InstalledBy, &ci.InstalledAt, &ci.RevokedAt,
	)
	if err == pgcommon.ErrNoRows {
		return nil, nil
	}
	return &ci, err
}

// ListIntegrations returns all integrations (any state) for a tenant.
// Returns one row per provider at most.
func (r *ChatRepo) ListIntegrations(ctx context.Context, tx pgcommon.Tx, tenantID uuid.UUID) ([]ChatIntegration, error) {
	const sql = `
SELECT id, tenant_id, provider, external_tenant_id, secret_path,
       default_channel_ref, state, installed_by, installed_at, revoked_at
FROM   chat_integrations
WHERE  tenant_id = $1
ORDER  BY provider
`
	rows, err := tx.Query(ctx, sql, tenantID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var items []ChatIntegration
	for rows.Next() {
		var ci ChatIntegration
		if err := rows.Scan(
			&ci.ID, &ci.TenantID, &ci.Provider, &ci.ExternalTenantID, &ci.SecretPath,
			&ci.DefaultChannelRef, &ci.State, &ci.InstalledBy, &ci.InstalledAt, &ci.RevokedAt,
		); err != nil {
			return nil, err
		}
		items = append(items, ci)
	}
	return items, rows.Err()
}

// InsertIntegration inserts a new chat integration row.
func (r *ChatRepo) InsertIntegration(ctx context.Context, tx pgcommon.Tx, ci ChatIntegration) error {
	const sql = `
INSERT INTO chat_integrations
    (id, tenant_id, provider, external_tenant_id, secret_path,
     default_channel_ref, state, installed_by, installed_at)
VALUES ($1,$2,$3,$4,$5,$6,$7,$8,now())
`
	_, err := tx.Exec(ctx, sql,
		ci.ID, ci.TenantID, ci.Provider, ci.ExternalTenantID, ci.SecretPath,
		ci.DefaultChannelRef, ci.State, ci.InstalledBy,
	)
	return err
}

// RevokeIntegration marks an integration as revoked.
func (r *ChatRepo) RevokeIntegration(ctx context.Context, tx pgcommon.Tx, integrationID uuid.UUID) error {
	const sql = `
UPDATE chat_integrations
SET    state = 'revoked', revoked_at = now()
WHERE  id = $1
`
	_, err := tx.Exec(ctx, sql, integrationID)
	return err
}

// SetDefaultChannel updates the default_channel_ref on an active integration.
// Returns true if a row was updated.
func (r *ChatRepo) SetDefaultChannel(ctx context.Context, tx pgcommon.Tx, tenantID uuid.UUID, provider, channelRef string) (bool, error) {
	const sql = `
UPDATE chat_integrations
SET    default_channel_ref = $1
WHERE  tenant_id = $2 AND provider = $3 AND state = 'active'
`
	tag, err := tx.Exec(ctx, sql, channelRef, tenantID, provider)
	if err != nil {
		return false, err
	}
	return tag.RowsAffected() > 0, nil
}

// GetUserLink returns the chat link for a (user, provider) pair, or nil if none.
func (r *ChatRepo) GetUserLink(ctx context.Context, tx pgcommon.Tx, tenantID, userID uuid.UUID, provider string) (*ChatUserLink, error) {
	const sql = `
SELECT ul.id, ul.tenant_id, ul.user_id, ul.integration_id,
       ul.external_user_id, ul.conversation_ref, ul.status, ul.updated_at
FROM   chat_user_links ul
JOIN   chat_integrations ci ON ci.id = ul.integration_id
WHERE  ul.tenant_id = $1 AND ul.user_id = $2 AND ci.provider = $3 AND ci.state = 'active'
`
	var ul ChatUserLink
	err := tx.QueryRow(ctx, sql, tenantID, userID, provider).Scan(
		&ul.ID, &ul.TenantID, &ul.UserID, &ul.IntegrationID,
		&ul.ExternalUserID, &ul.ConversationRef, &ul.Status, &ul.UpdatedAt,
	)
	if err == pgcommon.ErrNoRows {
		return nil, nil
	}
	return &ul, err
}

// GetUserLinksByTenantUser returns all chat links for a user (across providers).
// Used by U-9 channel status.
func (r *ChatRepo) GetUserLinksByTenantUser(ctx context.Context, tx pgcommon.Tx, tenantID, userID uuid.UUID) ([]ChatUserLink, error) {
	const sql = `
SELECT ul.id, ul.tenant_id, ul.user_id, ul.integration_id,
       ul.external_user_id, ul.conversation_ref, ul.status, ul.updated_at
FROM   chat_user_links ul
JOIN   chat_integrations ci ON ci.id = ul.integration_id
WHERE  ul.tenant_id = $1 AND ul.user_id = $2
`
	rows, err := tx.Query(ctx, sql, tenantID, userID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var items []ChatUserLink
	for rows.Next() {
		var ul ChatUserLink
		if err := rows.Scan(
			&ul.ID, &ul.TenantID, &ul.UserID, &ul.IntegrationID,
			&ul.ExternalUserID, &ul.ConversationRef, &ul.Status, &ul.UpdatedAt,
		); err != nil {
			return nil, err
		}
		items = append(items, ul)
	}
	return items, rows.Err()
}

// UpsertUserLinkStatus upserts a chat_user_links row with the given status.
// Used by relink (U-10) to set status = 'matched'.
func (r *ChatRepo) UpsertUserLinkStatus(ctx context.Context, tx pgcommon.Tx, tenantID, userID, integrationID uuid.UUID, status string) error {
	const sql = `
INSERT INTO chat_user_links (id, tenant_id, user_id, integration_id, external_user_id, status)
VALUES ($1,$2,$3,$4,'',$5)
ON CONFLICT ON CONSTRAINT uq_chat_user
DO UPDATE SET status = EXCLUDED.status
`
	_, err := tx.Exec(ctx, sql, uuid.New(), tenantID, userID, integrationID, status)
	return err
}

// ConfirmUserLink sets status = 'confirmed' only when the current status is 'matched'.
// Returns true if a row was updated.
func (r *ChatRepo) ConfirmUserLink(ctx context.Context, tx pgcommon.Tx, tenantID, userID, integrationID uuid.UUID) (bool, error) {
	const sql = `
UPDATE chat_user_links
SET    status = 'confirmed'
WHERE  tenant_id      = $1
  AND  user_id        = $2
  AND  integration_id = $3
  AND  status         = 'matched'
`
	tag, err := tx.Exec(ctx, sql, tenantID, userID, integrationID)
	if err != nil {
		return false, err
	}
	return tag.RowsAffected() > 0, nil
}

// UnlinkUser sets status = 'unlinked' (idempotent).
func (r *ChatRepo) UnlinkUser(ctx context.Context, tx pgcommon.Tx, tenantID, userID, integrationID uuid.UUID) error {
	const sql = `
UPDATE chat_user_links
SET    status = 'unlinked'
WHERE  tenant_id      = $1
  AND  user_id        = $2
  AND  integration_id = $3
`
	_, err := tx.Exec(ctx, sql, tenantID, userID, integrationID)
	return err
}

// UnlinkAllForIntegration sets status = 'unlinked' on all user links for an integration.
// Called during Slack/Teams uninstall.
func (r *ChatRepo) UnlinkAllForIntegration(ctx context.Context, tx pgcommon.Tx, integrationID uuid.UUID) error {
	const sql = `
UPDATE chat_user_links
SET    status = 'unlinked'
WHERE  integration_id = $1 AND status IN ('matched','confirmed')
`
	_, err := tx.Exec(ctx, sql, integrationID)
	return err
}

// UpsertConversationRefByExternalUser stores the Teams Bot Framework ConversationReference
// on the chat_user_links row identified by integration_id + external_user_id (Entra aadObjectId).
// Called by CB-2 on conversationUpdate activities. No-op when the user link does not yet
// exist (the dispatcher creates it during the email-to-identity matching job).
func (r *ChatRepo) UpsertConversationRefByExternalUser(
	ctx context.Context, tx pgcommon.Tx,
	integrationID uuid.UUID, externalUserID string, conversationRef []byte,
) error {
	const sql = `
UPDATE chat_user_links
SET    conversation_ref = $1
WHERE  integration_id   = $2
  AND  external_user_id = $3
`
	_, err := tx.Exec(ctx, sql, conversationRef, integrationID, externalUserID)
	return err
}
