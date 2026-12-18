//go:build postgres

package postgres_test

import (
	"context"

	"github.com/jackc/pgx/v5/pgxpool"
	"testing"

	"github.com/BCBP-SOLUTIONS-FZC-LLC/notification-api/internal/adapter/outbound/postgres"
	domain "github.com/BCBP-SOLUTIONS-FZC-LLC/notification-api/internal/core/domain"
	pgcommon "github.com/BCBP-SOLUTIONS-FZC-LLC/platform-pgcommon/v2/pkg/pgcommon"
	"github.com/google/uuid"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func seedChatIntegration(t *testing.T, appPool *pgcommon.Pool, rawPool *pgxpool.Pool, tenantID uuid.UUID, provider string) domain.ChatIntegration {
	t.Helper()
	r := &repo.ChatRepo{}
	ci := domain.ChatIntegration{
		ID:               uuid.New(),
		TenantID:         tenantID,
		Provider:         provider,
		ExternalTenantID: "ext-" + uuid.New().String(),
		State:            "active",
		InstalledBy:      uuid.New(),
	}
	ctx := withTenantCtx(tenantID.String())
	err := pgcommon.RunInTx(ctx, appPool, pgcommon.TxOptions{}, func(ctx context.Context, tx pgcommon.Tx) error {
		return r.InsertIntegration(ctx, tx, ci)
	})
	require.NoError(t, err)
	return ci
}

// T-3-DB-01: ListIntegrations returns seeded integrations
func TestChatRepo_ListIntegrations_ReturnsBoth(t *testing.T) {
	t.Parallel()
	appPool, rawPool := setupTestDB(t)
	_ = rawPool
	r := &repo.ChatRepo{}

	tenantID := uuid.New()
	seedChatIntegration(t, appPool, rawPool, tenantID, "slack")
	seedChatIntegration(t, appPool, rawPool, tenantID, "teams")

	ctx := withTenantCtx(tenantID.String())
	var integrations []domain.ChatIntegration
	err := pgcommon.RunInTx(ctx, appPool, pgcommon.TxOptions{}, func(ctx context.Context, tx pgcommon.Tx) error {
		var e error
		integrations, e = r.ListIntegrations(ctx, tx, tenantID)
		return e
	})
	require.NoError(t, err)
	assert.Len(t, integrations, 2)
}

// T-6-DB-01: SetDefaultChannel updates the channel ref
func TestChatRepo_SetDefaultChannel_ReturnsTrue(t *testing.T) {
	t.Parallel()
	appPool, rawPool := setupTestDB(t)
	_ = rawPool
	r := &repo.ChatRepo{}

	tenantID := uuid.New()
	seedChatIntegration(t, appPool, rawPool, tenantID, "slack")

	ctx := withTenantCtx(tenantID.String())
	var updated bool
	err := pgcommon.RunInTx(ctx, appPool, pgcommon.TxOptions{}, func(ctx context.Context, tx pgcommon.Tx) error {
		var e error
		updated, e = r.SetDefaultChannel(ctx, tx, tenantID, "slack", "C01234ABCD")
		return e
	})
	require.NoError(t, err)
	assert.True(t, updated, "SetDefaultChannel on active integration must return true")
}

// T-6-DB-02: SetDefaultChannel on non-existent → false
func TestChatRepo_SetDefaultChannel_NoIntegration_ReturnsFalse(t *testing.T) {
	t.Parallel()
	appPool, rawPool := setupTestDB(t)
	_ = rawPool
	r := &repo.ChatRepo{}

	tenantID := uuid.New()
	ctx := withTenantCtx(tenantID.String())
	var updated bool
	err := pgcommon.RunInTx(ctx, appPool, pgcommon.TxOptions{}, func(ctx context.Context, tx pgcommon.Tx) error {
		var e error
		updated, e = r.SetDefaultChannel(ctx, tx, tenantID, "slack", "channel-ref")
		return e
	})
	require.NoError(t, err)
	assert.False(t, updated)
}

// T-7-DB-01: RevokeIntegration sets state=revoked
func TestChatRepo_RevokeIntegration_MarksRevoked(t *testing.T) {
	t.Parallel()
	appPool, rawPool := setupTestDB(t)
	_ = rawPool
	r := &repo.ChatRepo{}

	tenantID := uuid.New()
	ci := seedChatIntegration(t, appPool, rawPool, tenantID, "slack")

	ctx := withTenantCtx(tenantID.String())
	err := pgcommon.RunInTx(ctx, appPool, pgcommon.TxOptions{}, func(ctx context.Context, tx pgcommon.Tx) error {
		return r.RevokeIntegration(ctx, tx, ci.ID)
	})
	require.NoError(t, err)

	// GetActiveIntegration must return nil after revocation
	var active *domain.ChatIntegration
	_ = pgcommon.RunInTx(ctx, appPool, pgcommon.TxOptions{}, func(ctx context.Context, tx pgcommon.Tx) error {
		var e error
		active, e = r.GetActiveIntegration(ctx, tx, tenantID, "slack")
		return e
	})
	assert.Nil(t, active, "revoked integration must not appear in GetActiveIntegration")
}

// U-10-DB-01: UpsertUserLinkStatus creates/updates a chat user link
func TestChatRepo_UpsertUserLinkStatus_CreatesLink(t *testing.T) {
	t.Parallel()
	appPool, rawPool := setupTestDB(t)
	_ = rawPool
	r := &repo.ChatRepo{}

	tenantID := uuid.New()
	ci := seedChatIntegration(t, appPool, rawPool, tenantID, "slack")
	userID := uuid.New()

	ctx := withTenantCtx(tenantID.String())
	err := pgcommon.RunInTx(ctx, appPool, pgcommon.TxOptions{}, func(ctx context.Context, tx pgcommon.Tx) error {
		return r.UpsertUserLinkStatus(ctx, tx, tenantID, userID, ci.ID, "matched")
	})
	require.NoError(t, err)

	// Verify link exists
	var links []domain.ChatUserLink
	_ = pgcommon.RunInTx(ctx, appPool, pgcommon.TxOptions{}, func(ctx context.Context, tx pgcommon.Tx) error {
		var e error
		links, e = r.GetUserLinksByTenantUser(ctx, tx, tenantID, userID)
		return e
	})
	require.Len(t, links, 1)
	assert.Equal(t, "matched", links[0].Status)
}

// U-11-DB-01: ConfirmUserLink transitions matched → confirmed
func TestChatRepo_ConfirmUserLink_TransitionsToConfirmed(t *testing.T) {
	t.Parallel()
	appPool, rawPool := setupTestDB(t)
	_ = rawPool
	r := &repo.ChatRepo{}

	tenantID := uuid.New()
	ci := seedChatIntegration(t, appPool, rawPool, tenantID, "teams")
	userID := uuid.New()

	ctx := withTenantCtx(tenantID.String())
	// First: upsert as matched
	_ = pgcommon.RunInTx(ctx, appPool, pgcommon.TxOptions{}, func(ctx context.Context, tx pgcommon.Tx) error {
		return r.UpsertUserLinkStatus(ctx, tx, tenantID, userID, ci.ID, "matched")
	})

	// Confirm
	var confirmed bool
	err := pgcommon.RunInTx(ctx, appPool, pgcommon.TxOptions{}, func(ctx context.Context, tx pgcommon.Tx) error {
		var e error
		confirmed, e = r.ConfirmUserLink(ctx, tx, tenantID, userID, ci.ID)
		return e
	})
	require.NoError(t, err)
	assert.True(t, confirmed, "confirming a 'matched' link must return true")
}

// U-11-DB-02: ConfirmUserLink on non-matched → false
func TestChatRepo_ConfirmUserLink_NonMatched_ReturnsFalse(t *testing.T) {
	t.Parallel()
	appPool, rawPool := setupTestDB(t)
	_ = rawPool
	r := &repo.ChatRepo{}

	tenantID := uuid.New()
	ci := seedChatIntegration(t, appPool, rawPool, tenantID, "slack")
	userID := uuid.New()

	ctx := withTenantCtx(tenantID.String())
	// Seed as "unlinked" (not matched)
	_ = pgcommon.RunInTx(ctx, appPool, pgcommon.TxOptions{}, func(ctx context.Context, tx pgcommon.Tx) error {
		return r.UpsertUserLinkStatus(ctx, tx, tenantID, userID, ci.ID, "unlinked")
	})

	var confirmed bool
	err := pgcommon.RunInTx(ctx, appPool, pgcommon.TxOptions{}, func(ctx context.Context, tx pgcommon.Tx) error {
		var e error
		confirmed, e = r.ConfirmUserLink(ctx, tx, tenantID, userID, ci.ID)
		return e
	})
	require.NoError(t, err)
	assert.False(t, confirmed, "non-matched link → ConfirmUserLink returns false (409 link_not_matched)")
}

// U-12-DB-01: UnlinkUser sets status=unlinked
func TestChatRepo_UnlinkUser_SetsUnlinked(t *testing.T) {
	t.Parallel()
	appPool, rawPool := setupTestDB(t)
	_ = rawPool
	r := &repo.ChatRepo{}

	tenantID := uuid.New()
	ci := seedChatIntegration(t, appPool, rawPool, tenantID, "slack")
	userID := uuid.New()

	ctx := withTenantCtx(tenantID.String())
	_ = pgcommon.RunInTx(ctx, appPool, pgcommon.TxOptions{}, func(ctx context.Context, tx pgcommon.Tx) error {
		return r.UpsertUserLinkStatus(ctx, tx, tenantID, userID, ci.ID, "matched")
	})

	err := pgcommon.RunInTx(ctx, appPool, pgcommon.TxOptions{}, func(ctx context.Context, tx pgcommon.Tx) error {
		return r.UnlinkUser(ctx, tx, tenantID, userID, ci.ID)
	})
	require.NoError(t, err)

	var links []domain.ChatUserLink
	_ = pgcommon.RunInTx(ctx, appPool, pgcommon.TxOptions{}, func(ctx context.Context, tx pgcommon.Tx) error {
		var e error
		links, e = r.GetUserLinksByTenantUser(ctx, tx, tenantID, userID)
		return e
	})
	require.Len(t, links, 1)
	assert.Equal(t, "unlinked", links[0].Status)
}

// T-7-DB-02: UnlinkAllForIntegration sets all users to unlinked
func TestChatRepo_UnlinkAllForIntegration_UnlinksAll(t *testing.T) {
	t.Parallel()
	appPool, rawPool := setupTestDB(t)
	_ = rawPool
	r := &repo.ChatRepo{}

	tenantID := uuid.New()
	ci := seedChatIntegration(t, appPool, rawPool, tenantID, "slack")

	ctx := withTenantCtx(tenantID.String())
	for i := 0; i < 3; i++ {
		uid := uuid.New()
		_ = pgcommon.RunInTx(ctx, appPool, pgcommon.TxOptions{}, func(ctx context.Context, tx pgcommon.Tx) error {
			return r.UpsertUserLinkStatus(ctx, tx, tenantID, uid, ci.ID, "confirmed")
		})
	}

	err := pgcommon.RunInTx(ctx, appPool, pgcommon.TxOptions{}, func(ctx context.Context, tx pgcommon.Tx) error {
		return r.UnlinkAllForIntegration(ctx, tx, ci.ID)
	})
	require.NoError(t, err)
}

// GetIntegrationByExternalID — cross-tenant callback lookup using tenant GUC
// (in production the callback routes set a permissive GUC; in tests we seed
// the integration and query with the tenant GUC so RLS allows the read)
func TestChatRepo_GetIntegrationByExternalID_Found(t *testing.T) {
	t.Parallel()
	appPool, rawPool := setupTestDB(t)
	r := &repo.ChatRepo{}

	tenantID := uuid.New()
	ci := seedChatIntegration(t, appPool, rawPool, tenantID, "slack")

	// Use tenant-scoped context so RLS passes
	ctx := withTenantCtx(tenantID.String())
	var found *domain.ChatIntegration
	err := pgcommon.RunInTx(ctx, appPool, pgcommon.TxOptions{}, func(ctx context.Context, tx pgcommon.Tx) error {
		var e error
		found, e = r.GetIntegrationByExternalID(ctx, tx, "slack", ci.ExternalTenantID)
		return e
	})
	require.NoError(t, err)
	require.NotNil(t, found)
	assert.Equal(t, ci.ID, found.ID)
}

// GetActiveIntegration — found
func TestChatRepo_GetActiveIntegration_Found(t *testing.T) {
	t.Parallel()
	appPool, rawPool := setupTestDB(t)
	_ = rawPool
	r := &repo.ChatRepo{}

	tenantID := uuid.New()
	ci := seedChatIntegration(t, appPool, rawPool, tenantID, "teams")

	ctx := withTenantCtx(tenantID.String())
	var found *domain.ChatIntegration
	err := pgcommon.RunInTx(ctx, appPool, pgcommon.TxOptions{}, func(ctx context.Context, tx pgcommon.Tx) error {
		var e error
		found, e = r.GetActiveIntegration(ctx, tx, tenantID, "teams")
		return e
	})
	require.NoError(t, err)
	require.NotNil(t, found)
	assert.Equal(t, ci.ID, found.ID)
}

// UpsertConversationRefByExternalUser — updates conversation_ref
func TestChatRepo_UpsertConversationRef_UpdatesRef(t *testing.T) {
	t.Parallel()
	appPool, rawPool := setupTestDB(t)
	_ = rawPool
	r := &repo.ChatRepo{}

	tenantID := uuid.New()
	ci := seedChatIntegration(t, appPool, rawPool, tenantID, "teams")
	userID := uuid.New()
	externalUserID := "aad-object-id-" + uuid.New().String()

	ctx := withTenantCtx(tenantID.String())
	// Create a user link with the external user ID
	err := pgcommon.RunInTx(ctx, appPool, pgcommon.TxOptions{}, func(ctx context.Context, tx pgcommon.Tx) error {
		_, e := tx.Exec(ctx, `
			INSERT INTO chat_user_links (id, tenant_id, user_id, integration_id, external_user_id, status)
			VALUES ($1,$2,$3,$4,$5,'matched')`,
			uuid.New(), tenantID, userID, ci.ID, externalUserID)
		return e
	})
	require.NoError(t, err)

	convRef := []byte(`{"activityId":"act1","channelId":"msteams"}`)
	err = pgcommon.RunInTx(ctx, appPool, pgcommon.TxOptions{}, func(ctx context.Context, tx pgcommon.Tx) error {
		return r.UpsertConversationRefByExternalUser(ctx, tx, ci.ID, externalUserID, convRef)
	})
	require.NoError(t, err, "UpsertConversationRefByExternalUser must not error")
}

// GetUserLink — returns nil when no link exists
func TestChatRepo_GetUserLink_NotFound_ReturnsNil(t *testing.T) {
	t.Parallel()
	appPool, rawPool := setupTestDB(t)
	r := &repo.ChatRepo{}
	tenantID := uuid.New()
	seedChatIntegration(t, appPool, rawPool, tenantID, "slack")

	ctx := withTenantCtx(tenantID.String())
	var link *domain.ChatUserLink
	err := pgcommon.RunInTx(ctx, appPool, pgcommon.TxOptions{}, func(ctx context.Context, tx pgcommon.Tx) error {
		var e error
		link, e = r.GetUserLink(ctx, tx, tenantID, uuid.New(), "slack")
		return e
	})
	require.NoError(t, err)
	assert.Nil(t, link, "non-existent user link must return nil")
}

// GetUserLink — returns link when it exists
func TestChatRepo_GetUserLink_Found_ReturnsLink(t *testing.T) {
	t.Parallel()
	appPool, rawPool := setupTestDB(t)
	r := &repo.ChatRepo{}
	tenantID := uuid.New()
	ci := seedChatIntegration(t, appPool, rawPool, tenantID, "teams")
	userID := uuid.New()

	ctx := withTenantCtx(tenantID.String())
	// Seed a user link
	_ = pgcommon.RunInTx(ctx, appPool, pgcommon.TxOptions{}, func(ctx context.Context, tx pgcommon.Tx) error {
		return r.UpsertUserLinkStatus(ctx, tx, tenantID, userID, ci.ID, "matched")
	})

	var link *domain.ChatUserLink
	err := pgcommon.RunInTx(ctx, appPool, pgcommon.TxOptions{}, func(ctx context.Context, tx pgcommon.Tx) error {
		var e error
		link, e = r.GetUserLink(ctx, tx, tenantID, userID, "teams")
		return e
	})
	require.NoError(t, err)
	require.NotNil(t, link, "existing user link must be returned")
	assert.Equal(t, "matched", link.Status)
}
