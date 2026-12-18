//go:build postgres

// scan_errors_coverage_test.go — covers the specific uncovered branches identified in
// the postgres-scan-errors group:
//
//   - inbox.go: UnreadOnly=true filter, MarkRead Exec error, MarkAllRead zero-rows,
//     CountUnread Scan error
//   - chat.go: GetActiveIntegration ErrNoRows + DB error, GetIntegrationByExternalID
//     ErrNoRows + DB error, ListIntegrations empty result, GetUserLink DB error,
//     GetUserLinksByTenantUser empty result, write-method Exec errors
//     (UpsertUserLinkStatus, RevokeIntegration, UnlinkUser, UnlinkAllForIntegration,
//     UpsertConversationRefByExternalUser), and UpsertConversationRefByExternalUser no-op
//   - pushdevice.go: cross-user token transfer, non-nil optional fields, wrong-user
//     Deactivate no-op, idempotent double-Deactivate, mixed active/inactive ListActive,
//     cross-tenant isolation, empty-result ListActive
//   - suppression.go: Find non-ErrNoRows DB error, Remove Exec error
package postgres_test

import (
	"context"
	"testing"

	repo "github.com/BCBP-SOLUTIONS-FZC-LLC/notification-api/internal/adapter/outbound/postgres"
	domain "github.com/BCBP-SOLUTIONS-FZC-LLC/notification-api/internal/core/domain"
	pgcommon "github.com/BCBP-SOLUTIONS-FZC-LLC/platform-pgcommon/v2/pkg/pgcommon"
	"github.com/google/uuid"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// ─────────────────────────────────────────────────────────────────────────────
// InboxRepo additional branches
// ─────────────────────────────────────────────────────────────────────────────

// SC-INB-01: List with UnreadOnly=true only returns unread notifications.
// Verifies the $3::boolean filter branch that suppresses already-read rows.
func TestInboxRepo_List_UnreadOnly_FiltersReadNotifications(t *testing.T) {
	t.Parallel()
	appPool, rawPool := setupTestDB(t)
	r := &repo.InboxRepo{}

	tenantID := uuid.New()
	userID := uuid.New()
	n := seedNotification(t, rawPool, tenantID, userID) // unread

	ctx := withTenantCtx(tenantID.String())

	// Mark n as read via MarkRead so we have one read + will seed one more unread.
	_ = pgcommon.RunInTx(ctx, appPool, pgcommon.TxOptions{}, func(ctx context.Context, tx pgcommon.Tx) error {
		return r.MarkRead(ctx, tx, tenantID, userID, n.ID, n.CreatedAt)
	})

	// Seed a second (unread) notification.
	unread := seedNotification(t, rawPool, tenantID, userID)

	// Without UnreadOnly: both should appear.
	var allItems []domain.Notification
	err := pgcommon.RunInTx(ctx, appPool, pgcommon.TxOptions{}, func(ctx context.Context, tx pgcommon.Tx) error {
		var e error
		allItems, e = r.List(ctx, tx, domain.ListInboxParams{
			TenantID: tenantID, UserID: userID, Limit: 10,
		})
		return e
	})
	require.NoError(t, err)
	assert.Len(t, allItems, 2, "without UnreadOnly both notifications should appear")

	// With UnreadOnly=true: only the unread one.
	var unreadItems []domain.Notification
	err = pgcommon.RunInTx(ctx, appPool, pgcommon.TxOptions{}, func(ctx context.Context, tx pgcommon.Tx) error {
		var e error
		unreadItems, e = r.List(ctx, tx, domain.ListInboxParams{
			TenantID: tenantID, UserID: userID, Limit: 10, UnreadOnly: true,
		})
		return e
	})
	require.NoError(t, err)
	require.Len(t, unreadItems, 1, "UnreadOnly=true must filter out the read notification")
	assert.Equal(t, unread.ID, unreadItems[0].ID)
}

// SC-INB-02: MarkRead returns error when UPDATE is denied.
// This is distinct from the Archive ExecError test; it exercises the MarkRead
// code path specifically.
func TestInboxRepo_MarkRead_UpdateDenied_ReturnsError(t *testing.T) {
	t.Parallel()
	appPool, rawPool := setupTestDB(t)
	r := &repo.InboxRepo{}
	ctx := context.Background()

	tenantID := uuid.New()
	userID := uuid.New()
	n := seedNotification(t, rawPool, tenantID, userID)

	_, err := rawPool.Exec(ctx, `REVOKE UPDATE ON notifications FROM notification_api`)
	require.NoError(t, err)
	t.Cleanup(func() {
		_, _ = rawPool.Exec(ctx, `GRANT UPDATE ON notifications TO notification_api`)
	})

	appCtx := withTenantCtx(tenantID.String())
	err = pgcommon.RunInTx(appCtx, appPool, pgcommon.TxOptions{}, func(ctx context.Context, tx pgcommon.Tx) error {
		return r.MarkRead(ctx, tx, tenantID, userID, n.ID, n.CreatedAt)
	})
	require.Error(t, err, "MarkRead must propagate the Exec error when UPDATE is denied")
}

// SC-INB-03: MarkAllRead with no unread notifications returns nil ids (zero-rows path).
// Verifies the nil vs empty-slice contract when the RETURNING clause produces no rows.
func TestInboxRepo_MarkAllRead_NoUnread_ReturnsNilIDs(t *testing.T) {
	t.Parallel()
	appPool, rawPool := setupTestDB(t)
	r := &repo.InboxRepo{}

	tenantID := uuid.New()
	userID := uuid.New()
	n := seedNotification(t, rawPool, tenantID, userID)

	ctx := withTenantCtx(tenantID.String())

	// Mark the only notification as read first.
	_ = pgcommon.RunInTx(ctx, appPool, pgcommon.TxOptions{}, func(ctx context.Context, tx pgcommon.Tx) error {
		return r.MarkRead(ctx, tx, tenantID, userID, n.ID, n.CreatedAt)
	})

	// Now MarkAllRead when there are zero unread notifications.
	var ids []uuid.UUID
	err := pgcommon.RunInTx(ctx, appPool, pgcommon.TxOptions{}, func(ctx context.Context, tx pgcommon.Tx) error {
		var e error
		ids, e = r.MarkAllRead(ctx, tx, tenantID, userID)
		return e
	})
	require.NoError(t, err)
	assert.Empty(t, ids, "MarkAllRead with no unread notifications must return empty/nil ids")
}

// SC-INB-04: CountUnread returns error when SELECT is denied.
// CountUnread is the only InboxRepo method without a dedicated error-path test.
func TestInboxRepo_CountUnread_SelectDenied_ReturnsError(t *testing.T) {
	t.Parallel()
	appPool, rawPool := setupTestDB(t)
	r := &repo.InboxRepo{}
	ctx := context.Background()

	tenantID := uuid.New()
	userID := uuid.New()

	_, err := rawPool.Exec(ctx, `REVOKE SELECT ON notifications FROM notification_api`)
	require.NoError(t, err)
	t.Cleanup(func() {
		_, _ = rawPool.Exec(ctx, `GRANT SELECT ON notifications TO notification_api`)
	})

	appCtx := withTenantCtx(tenantID.String())
	err = pgcommon.RunInTx(appCtx, appPool, pgcommon.TxOptions{}, func(ctx context.Context, tx pgcommon.Tx) error {
		_, e := r.CountUnread(ctx, tx, tenantID, userID)
		return e
	})
	require.Error(t, err, "CountUnread must propagate the Scan error when SELECT is denied")
}

// ─────────────────────────────────────────────────────────────────────────────
// ChatRepo additional branches
// ─────────────────────────────────────────────────────────────────────────────

// SC-CHAT-01: GetActiveIntegration returns nil when no active integration exists.
// Tests the ErrNoRows → nil, nil branch directly (without revoking first).
func TestChatRepo_GetActiveIntegration_NotFound_ReturnsNil(t *testing.T) {
	t.Parallel()
	appPool, rawPool := setupTestDB(t)
	_ = rawPool
	r := &repo.ChatRepo{}

	tenantID := uuid.New() // fresh tenant with no integrations

	ctx := withTenantCtx(tenantID.String())
	var ci *domain.ChatIntegration
	err := pgcommon.RunInTx(ctx, appPool, pgcommon.TxOptions{}, func(ctx context.Context, tx pgcommon.Tx) error {
		var e error
		ci, e = r.GetActiveIntegration(ctx, tx, tenantID, "slack")
		return e
	})
	require.NoError(t, err)
	assert.Nil(t, ci, "GetActiveIntegration for tenant with no integration must return nil")
}

// SC-CHAT-02: GetActiveIntegration returns error when SELECT is denied.
// Tests the non-ErrNoRows DB error path (line 31 in chat.go).
func TestChatRepo_GetActiveIntegration_SelectDenied_ReturnsError(t *testing.T) {
	t.Parallel()
	appPool, rawPool := setupTestDB(t)
	r := &repo.ChatRepo{}
	ctx := context.Background()

	tenantID := uuid.New()

	_, err := rawPool.Exec(ctx, `REVOKE SELECT ON chat_integrations FROM notification_api`)
	require.NoError(t, err)
	t.Cleanup(func() {
		_, _ = rawPool.Exec(ctx, `GRANT SELECT ON chat_integrations TO notification_api`)
	})

	appCtx := withTenantCtx(tenantID.String())
	err = pgcommon.RunInTx(appCtx, appPool, pgcommon.TxOptions{}, func(ctx context.Context, tx pgcommon.Tx) error {
		_, e := r.GetActiveIntegration(ctx, tx, tenantID, "slack")
		return e
	})
	require.Error(t, err, "GetActiveIntegration must propagate DB error when SELECT is denied")
}

// SC-CHAT-03: GetIntegrationByExternalID returns nil when no matching active row exists.
// Tests the ErrNoRows → nil, nil branch (line 48-49 in chat.go).
func TestChatRepo_GetIntegrationByExternalID_NotFound_ReturnsNil(t *testing.T) {
	t.Parallel()
	appPool, rawPool := setupTestDB(t)
	_ = rawPool
	r := &repo.ChatRepo{}

	// Use context.Background() — GetIntegrationByExternalID is a system call
	// that runs without a tenant GUC.
	var ci *domain.ChatIntegration
	err := pgcommon.RunInTx(context.Background(), appPool, pgcommon.TxOptions{}, func(ctx context.Context, tx pgcommon.Tx) error {
		var e error
		ci, e = r.GetIntegrationByExternalID(ctx, tx, "slack", "ext-does-not-exist")
		return e
	})
	require.NoError(t, err)
	assert.Nil(t, ci, "GetIntegrationByExternalID for unknown externalTenantID must return nil")
}

// SC-CHAT-04: GetIntegrationByExternalID returns error when SELECT is denied.
// Tests the non-ErrNoRows DB error path (line 51 in chat.go).
func TestChatRepo_GetIntegrationByExternalID_SelectDenied_ReturnsError(t *testing.T) {
	t.Parallel()
	appPool, rawPool := setupTestDB(t)
	r := &repo.ChatRepo{}
	ctx := context.Background()

	_, err := rawPool.Exec(ctx, `REVOKE SELECT ON chat_integrations FROM notification_api`)
	require.NoError(t, err)
	t.Cleanup(func() {
		_, _ = rawPool.Exec(ctx, `GRANT SELECT ON chat_integrations TO notification_api`)
	})

	err = pgcommon.RunInTx(context.Background(), appPool, pgcommon.TxOptions{}, func(ctx context.Context, tx pgcommon.Tx) error {
		_, e := r.GetIntegrationByExternalID(ctx, tx, "slack", "ext-some-id")
		return e
	})
	require.Error(t, err, "GetIntegrationByExternalID must propagate DB error when SELECT is denied")
}

// SC-CHAT-05: ListIntegrations returns nil/empty when tenant has no integrations.
// Verifies the zero-rows path (the rows.Next loop never executes → items is nil).
func TestChatRepo_ListIntegrations_Empty_ReturnsNil(t *testing.T) {
	t.Parallel()
	appPool, rawPool := setupTestDB(t)
	_ = rawPool
	r := &repo.ChatRepo{}

	tenantID := uuid.New() // no integrations seeded

	ctx := withTenantCtx(tenantID.String())
	var integrations []domain.ChatIntegration
	err := pgcommon.RunInTx(ctx, appPool, pgcommon.TxOptions{}, func(ctx context.Context, tx pgcommon.Tx) error {
		var e error
		integrations, e = r.ListIntegrations(ctx, tx, tenantID)
		return e
	})
	require.NoError(t, err)
	assert.Empty(t, integrations, "ListIntegrations for tenant with no integrations must return empty")
}

// SC-CHAT-06: GetUserLink returns error when SELECT is denied (non-ErrNoRows path, line 142).
func TestChatRepo_GetUserLink_SelectDenied_ReturnsError(t *testing.T) {
	t.Parallel()
	appPool, rawPool := setupTestDB(t)
	r := &repo.ChatRepo{}
	ctx := context.Background()

	tenantID := uuid.New()

	_, err := rawPool.Exec(ctx, `REVOKE SELECT ON chat_user_links FROM notification_api`)
	require.NoError(t, err)
	t.Cleanup(func() {
		_, _ = rawPool.Exec(ctx, `GRANT SELECT ON chat_user_links TO notification_api`)
	})

	appCtx := withTenantCtx(tenantID.String())
	err = pgcommon.RunInTx(appCtx, appPool, pgcommon.TxOptions{}, func(ctx context.Context, tx pgcommon.Tx) error {
		_, e := r.GetUserLink(ctx, tx, tenantID, uuid.New(), "slack")
		return e
	})
	require.Error(t, err, "GetUserLink must propagate DB error when SELECT is denied")
}

// SC-CHAT-07: GetUserLinksByTenantUser returns empty slice when user has no links.
func TestChatRepo_GetUserLinksByTenantUser_Empty_ReturnsEmpty(t *testing.T) {
	t.Parallel()
	appPool, rawPool := setupTestDB(t)
	_ = rawPool
	r := &repo.ChatRepo{}

	tenantID := uuid.New()
	userID := uuid.New() // no links seeded

	ctx := withTenantCtx(tenantID.String())
	var links []domain.ChatUserLink
	err := pgcommon.RunInTx(ctx, appPool, pgcommon.TxOptions{}, func(ctx context.Context, tx pgcommon.Tx) error {
		var e error
		links, e = r.GetUserLinksByTenantUser(ctx, tx, tenantID, userID)
		return e
	})
	require.NoError(t, err)
	assert.Empty(t, links, "GetUserLinksByTenantUser for user with no links must return empty")
}

// SC-CHAT-08: UpsertUserLinkStatus returns error when INSERT is denied.
func TestChatRepo_UpsertUserLinkStatus_InsertDenied_ReturnsError(t *testing.T) {
	t.Parallel()
	appPool, rawPool := setupTestDB(t)
	r := &repo.ChatRepo{}
	ctx := context.Background()

	tenantID := uuid.New()
	integrationID := seedChatIntegrationRaw(t, rawPool, tenantID, "slack")

	_, err := rawPool.Exec(ctx, `REVOKE INSERT, UPDATE ON chat_user_links FROM notification_api`)
	require.NoError(t, err)
	t.Cleanup(func() {
		_, _ = rawPool.Exec(ctx, `GRANT INSERT, UPDATE ON chat_user_links TO notification_api`)
	})

	appCtx := withTenantCtx(tenantID.String())
	err = pgcommon.RunInTx(appCtx, appPool, pgcommon.TxOptions{}, func(ctx context.Context, tx pgcommon.Tx) error {
		return r.UpsertUserLinkStatus(ctx, tx, tenantID, uuid.New(), integrationID, "matched")
	})
	require.Error(t, err, "UpsertUserLinkStatus must propagate error when INSERT is denied")
}

// SC-CHAT-09: RevokeIntegration returns error when UPDATE is denied.
func TestChatRepo_RevokeIntegration_UpdateDenied_ReturnsError(t *testing.T) {
	t.Parallel()
	appPool, rawPool := setupTestDB(t)
	r := &repo.ChatRepo{}
	ctx := context.Background()

	tenantID := uuid.New()
	integrationID := seedChatIntegrationRaw(t, rawPool, tenantID, "teams")

	_, err := rawPool.Exec(ctx, `REVOKE UPDATE ON chat_integrations FROM notification_api`)
	require.NoError(t, err)
	t.Cleanup(func() {
		_, _ = rawPool.Exec(ctx, `GRANT UPDATE ON chat_integrations TO notification_api`)
	})

	appCtx := withTenantCtx(tenantID.String())
	err = pgcommon.RunInTx(appCtx, appPool, pgcommon.TxOptions{}, func(ctx context.Context, tx pgcommon.Tx) error {
		return r.RevokeIntegration(ctx, tx, integrationID)
	})
	require.Error(t, err, "RevokeIntegration must propagate error when UPDATE is denied")
}

// SC-CHAT-10: UnlinkUser returns error when UPDATE is denied.
func TestChatRepo_UnlinkUser_UpdateDenied_ReturnsError(t *testing.T) {
	t.Parallel()
	appPool, rawPool := setupTestDB(t)
	r := &repo.ChatRepo{}
	ctx := context.Background()

	tenantID := uuid.New()
	integrationID := seedChatIntegrationRaw(t, rawPool, tenantID, "slack")
	userID := uuid.New()

	// Seed a link so there is a row to target.
	_, err := rawPool.Exec(ctx, `
		INSERT INTO chat_user_links
		  (id, tenant_id, user_id, integration_id, external_user_id, status, updated_at)
		VALUES ($1,$2,$3,$4,'ext-user','matched',now())`,
		uuid.New(), tenantID, userID, integrationID)
	require.NoError(t, err)

	_, err = rawPool.Exec(ctx, `REVOKE UPDATE ON chat_user_links FROM notification_api`)
	require.NoError(t, err)
	t.Cleanup(func() {
		_, _ = rawPool.Exec(ctx, `GRANT UPDATE ON chat_user_links TO notification_api`)
	})

	appCtx := withTenantCtx(tenantID.String())
	err = pgcommon.RunInTx(appCtx, appPool, pgcommon.TxOptions{}, func(ctx context.Context, tx pgcommon.Tx) error {
		return r.UnlinkUser(ctx, tx, tenantID, userID, integrationID)
	})
	require.Error(t, err, "UnlinkUser must propagate error when UPDATE is denied")
}

// SC-CHAT-11: UnlinkAllForIntegration returns error when UPDATE is denied.
func TestChatRepo_UnlinkAllForIntegration_UpdateDenied_ReturnsError(t *testing.T) {
	t.Parallel()
	appPool, rawPool := setupTestDB(t)
	r := &repo.ChatRepo{}
	ctx := context.Background()

	tenantID := uuid.New()
	integrationID := seedChatIntegrationRaw(t, rawPool, tenantID, "teams")

	_, err := rawPool.Exec(ctx, `REVOKE UPDATE ON chat_user_links FROM notification_api`)
	require.NoError(t, err)
	t.Cleanup(func() {
		_, _ = rawPool.Exec(ctx, `GRANT UPDATE ON chat_user_links TO notification_api`)
	})

	appCtx := withTenantCtx(tenantID.String())
	err = pgcommon.RunInTx(appCtx, appPool, pgcommon.TxOptions{}, func(ctx context.Context, tx pgcommon.Tx) error {
		return r.UnlinkAllForIntegration(ctx, tx, integrationID)
	})
	require.Error(t, err, "UnlinkAllForIntegration must propagate error when UPDATE is denied")
}

// SC-CHAT-12: UpsertConversationRefByExternalUser is a no-op when no matching link exists.
// The UPDATE silently affects 0 rows; no error should be returned.
func TestChatRepo_UpsertConversationRef_NoMatchingLink_IsNoOp(t *testing.T) {
	t.Parallel()
	appPool, rawPool := setupTestDB(t)
	r := &repo.ChatRepo{}

	tenantID := uuid.New()
	integrationID := seedChatIntegrationRaw(t, rawPool, tenantID, "teams")

	appCtx := withTenantCtx(tenantID.String())
	err := pgcommon.RunInTx(appCtx, appPool, pgcommon.TxOptions{}, func(ctx context.Context, tx pgcommon.Tx) error {
		return r.UpsertConversationRefByExternalUser(ctx, tx, integrationID, "ext-nonexistent-user", []byte(`{}`))
	})
	assert.NoError(t, err, "UpsertConversationRefByExternalUser with no matching link must be a no-op (no error)")
}

// SC-CHAT-13: UpsertConversationRefByExternalUser returns error when UPDATE is denied.
func TestChatRepo_UpsertConversationRef_UpdateDenied_ReturnsError(t *testing.T) {
	t.Parallel()
	appPool, rawPool := setupTestDB(t)
	r := &repo.ChatRepo{}
	ctx := context.Background()

	tenantID := uuid.New()
	integrationID := seedChatIntegrationRaw(t, rawPool, tenantID, "slack")

	_, err := rawPool.Exec(ctx, `REVOKE UPDATE ON chat_user_links FROM notification_api`)
	require.NoError(t, err)
	t.Cleanup(func() {
		_, _ = rawPool.Exec(ctx, `GRANT UPDATE ON chat_user_links TO notification_api`)
	})

	appCtx := withTenantCtx(tenantID.String())
	err = pgcommon.RunInTx(appCtx, appPool, pgcommon.TxOptions{}, func(ctx context.Context, tx pgcommon.Tx) error {
		return r.UpsertConversationRefByExternalUser(ctx, tx, integrationID, "ext-user-id", []byte(`{}`))
	})
	require.Error(t, err, "UpsertConversationRefByExternalUser must propagate error when UPDATE is denied")
}

// ─────────────────────────────────────────────────────────────────────────────
// PushDeviceRepo additional branches
// ─────────────────────────────────────────────────────────────────────────────

// SC-PUSH-01: Register same-tenant cross-user token transfer.
// When the same active fcm_token is registered by a different userID within the
// same tenant, the DO UPDATE path transfers ownership and returns Inserted=false.
// Note: cross-TENANT transfers are blocked by RLS (the existing row belongs to a
// different tenant and is not visible under the new tenant's GUC context).
func TestPushDeviceRepo_Register_CrossUserTokenTransfer(t *testing.T) {
	t.Parallel()
	appPool, rawPool := setupTestDB(t)
	_ = rawPool
	r := &repo.PushDeviceRepo{}

	tenantID := uuid.New()
	userA := uuid.New()
	userB := uuid.New()
	fcmToken := "shared-cross-user-" + uuid.New().String()

	ctx := withTenantCtx(tenantID.String())

	// Register under userA.
	var r1 domain.UpsertResult
	err := pgcommon.RunInTx(ctx, appPool, pgcommon.TxOptions{}, func(ctx context.Context, tx pgcommon.Tx) error {
		var e error
		r1, e = r.Register(ctx, tx, tenantID, userA, "android", fcmToken, nil, nil)
		return e
	})
	require.NoError(t, err)
	assert.True(t, r1.Inserted, "first registration must be Inserted=true")

	// Re-register same token under userB in the same tenant.
	// This triggers the ON CONFLICT DO UPDATE path that transfers ownership.
	var r2 domain.UpsertResult
	err = pgcommon.RunInTx(ctx, appPool, pgcommon.TxOptions{}, func(ctx context.Context, tx pgcommon.Tx) error {
		var e error
		r2, e = r.Register(ctx, tx, tenantID, userB, "ios", fcmToken, nil, nil)
		return e
	})
	require.NoError(t, err)
	assert.False(t, r2.Inserted, "same-tenant cross-user re-registration must return Inserted=false (DO UPDATE)")
	assert.Equal(t, r1.ID, r2.ID, "upsert must retain the original device row ID")
}

// SC-PUSH-02: Register with non-nil appVersion and deviceLabel.
// Verifies the nullable pointer round-trip for the optional columns.
func TestPushDeviceRepo_Register_WithOptionalFields(t *testing.T) {
	t.Parallel()
	appPool, rawPool := setupTestDB(t)
	_ = rawPool
	r := &repo.PushDeviceRepo{}

	tenantID := uuid.New()
	userID := uuid.New()
	fcmToken := "optional-fields-" + uuid.New().String()
	appVersion := "2.3.1"
	deviceLabel := "My Phone"

	ctx := withTenantCtx(tenantID.String())
	var result domain.UpsertResult
	err := pgcommon.RunInTx(ctx, appPool, pgcommon.TxOptions{}, func(ctx context.Context, tx pgcommon.Tx) error {
		var e error
		result, e = r.Register(ctx, tx, tenantID, userID, "ios", fcmToken, &appVersion, &deviceLabel)
		return e
	})
	require.NoError(t, err)
	assert.True(t, result.Inserted)
	assert.NotEqual(t, uuid.Nil, result.ID)

	// Round-trip: ListActive must return the device with the optional fields populated.
	var devices []domain.PushDevice
	err = pgcommon.RunInTx(ctx, appPool, pgcommon.TxOptions{}, func(ctx context.Context, tx pgcommon.Tx) error {
		var e error
		devices, e = r.ListActive(ctx, tx, tenantID, userID)
		return e
	})
	require.NoError(t, err)
	require.Len(t, devices, 1)
	require.NotNil(t, devices[0].AppVersion)
	assert.Equal(t, appVersion, *devices[0].AppVersion)
	require.NotNil(t, devices[0].DeviceLabel)
	assert.Equal(t, deviceLabel, *devices[0].DeviceLabel)
}

// SC-PUSH-03: Deactivate with wrong userID is a no-op (the WHERE user_id = $3 guard).
// The device must still appear in ListActive after the failed deactivation attempt.
func TestPushDeviceRepo_Deactivate_WrongUser_IsNoOp(t *testing.T) {
	t.Parallel()
	appPool, rawPool := setupTestDB(t)
	_ = rawPool
	r := &repo.PushDeviceRepo{}

	tenantID := uuid.New()
	userA := uuid.New()
	fcmToken := "wrong-user-deactivate-" + uuid.New().String()

	ctx := withTenantCtx(tenantID.String())
	var deviceID uuid.UUID
	_ = pgcommon.RunInTx(ctx, appPool, pgcommon.TxOptions{}, func(ctx context.Context, tx pgcommon.Tx) error {
		result, e := r.Register(ctx, tx, tenantID, userA, "android", fcmToken, nil, nil)
		deviceID = result.ID
		return e
	})

	// Deactivate with a different userID.
	wrongUser := uuid.New()
	err := pgcommon.RunInTx(ctx, appPool, pgcommon.TxOptions{}, func(ctx context.Context, tx pgcommon.Tx) error {
		return r.Deactivate(ctx, tx, tenantID, wrongUser, deviceID)
	})
	require.NoError(t, err, "Deactivate with wrong userID must return nil (no-op)")

	// Device still active.
	var devices []domain.PushDevice
	_ = pgcommon.RunInTx(ctx, appPool, pgcommon.TxOptions{}, func(ctx context.Context, tx pgcommon.Tx) error {
		var e error
		devices, e = r.ListActive(ctx, tx, tenantID, userA)
		return e
	})
	assert.Len(t, devices, 1, "wrong-user Deactivate must leave the device active")
}

// SC-PUSH-04: Deactivate is idempotent — calling it twice returns nil both times.
func TestPushDeviceRepo_Deactivate_Idempotent(t *testing.T) {
	t.Parallel()
	appPool, rawPool := setupTestDB(t)
	_ = rawPool
	r := &repo.PushDeviceRepo{}

	tenantID := uuid.New()
	userID := uuid.New()
	fcmToken := "idempotent-deactivate-" + uuid.New().String()

	ctx := withTenantCtx(tenantID.String())
	var deviceID uuid.UUID
	_ = pgcommon.RunInTx(ctx, appPool, pgcommon.TxOptions{}, func(ctx context.Context, tx pgcommon.Tx) error {
		result, e := r.Register(ctx, tx, tenantID, userID, "web", fcmToken, nil, nil)
		deviceID = result.ID
		return e
	})

	// First deactivation.
	err := pgcommon.RunInTx(ctx, appPool, pgcommon.TxOptions{}, func(ctx context.Context, tx pgcommon.Tx) error {
		return r.Deactivate(ctx, tx, tenantID, userID, deviceID)
	})
	require.NoError(t, err, "first Deactivate must succeed")

	// Second deactivation: WHERE deactivated_at IS NULL is now false → 0 rows updated, still nil.
	err = pgcommon.RunInTx(ctx, appPool, pgcommon.TxOptions{}, func(ctx context.Context, tx pgcommon.Tx) error {
		return r.Deactivate(ctx, tx, tenantID, userID, deviceID)
	})
	assert.NoError(t, err, "second Deactivate on already-deactivated device must be idempotent (nil error)")
}

// SC-PUSH-05: ListActive with mixed active/inactive devices returns only active ones.
func TestPushDeviceRepo_ListActive_MixedDevices_ReturnsOnlyActive(t *testing.T) {
	t.Parallel()
	appPool, rawPool := setupTestDB(t)
	_ = rawPool
	r := &repo.PushDeviceRepo{}

	tenantID := uuid.New()
	userID := uuid.New()

	ctx := withTenantCtx(tenantID.String())

	// Register 3 devices.
	var deviceIDs [3]uuid.UUID
	for i := 0; i < 3; i++ {
		fcmToken := "mixed-active-" + uuid.New().String()
		_ = pgcommon.RunInTx(ctx, appPool, pgcommon.TxOptions{}, func(ctx context.Context, tx pgcommon.Tx) error {
			result, e := r.Register(ctx, tx, tenantID, userID, "android", fcmToken, nil, nil)
			deviceIDs[i] = result.ID
			return e
		})
	}

	// Deactivate the first device.
	_ = pgcommon.RunInTx(ctx, appPool, pgcommon.TxOptions{}, func(ctx context.Context, tx pgcommon.Tx) error {
		return r.Deactivate(ctx, tx, tenantID, userID, deviceIDs[0])
	})

	// ListActive must return exactly 2 (the remaining active ones).
	var devices []domain.PushDevice
	err := pgcommon.RunInTx(ctx, appPool, pgcommon.TxOptions{}, func(ctx context.Context, tx pgcommon.Tx) error {
		var e error
		devices, e = r.ListActive(ctx, tx, tenantID, userID)
		return e
	})
	require.NoError(t, err)
	assert.Len(t, devices, 2, "ListActive must exclude the deactivated device")
	for _, d := range devices {
		assert.NotEqual(t, deviceIDs[0], d.ID, "deactivated device must not appear")
		assert.Nil(t, d.DeactivatedAt, "active devices must have nil deactivated_at")
	}
}

// SC-PUSH-06: ListActive cross-tenant isolation.
// A device registered under tenantA must not appear when querying under tenantB
// for the same userID.
func TestPushDeviceRepo_ListActive_CrossTenantIsolation(t *testing.T) {
	t.Parallel()
	appPool, rawPool := setupTestDB(t)
	_ = rawPool
	r := &repo.PushDeviceRepo{}

	tenantA := uuid.New()
	tenantB := uuid.New()
	userID := uuid.New() // same userID across tenants

	// Register a device under tenantA.
	ctxA := withTenantCtx(tenantA.String())
	_ = pgcommon.RunInTx(ctxA, appPool, pgcommon.TxOptions{}, func(ctx context.Context, tx pgcommon.Tx) error {
		_, e := r.Register(ctx, tx, tenantA, userID, "android", "cross-tenant-token-"+uuid.New().String(), nil, nil)
		return e
	})

	// Query ListActive under tenantB for the same userID — must return empty.
	ctxB := withTenantCtx(tenantB.String())
	var devices []domain.PushDevice
	err := pgcommon.RunInTx(ctxB, appPool, pgcommon.TxOptions{}, func(ctx context.Context, tx pgcommon.Tx) error {
		var e error
		devices, e = r.ListActive(ctx, tx, tenantB, userID)
		return e
	})
	require.NoError(t, err)
	assert.Empty(t, devices, "ListActive under tenantB must not return devices registered under tenantA")
}

// SC-PUSH-07: ListActive returns empty when user has no devices.
func TestPushDeviceRepo_ListActive_Empty_ReturnsEmpty(t *testing.T) {
	t.Parallel()
	appPool, rawPool := setupTestDB(t)
	_ = rawPool
	r := &repo.PushDeviceRepo{}

	tenantID := uuid.New()
	userID := uuid.New() // no devices registered

	ctx := withTenantCtx(tenantID.String())
	var devices []domain.PushDevice
	err := pgcommon.RunInTx(ctx, appPool, pgcommon.TxOptions{}, func(ctx context.Context, tx pgcommon.Tx) error {
		var e error
		devices, e = r.ListActive(ctx, tx, tenantID, userID)
		return e
	})
	require.NoError(t, err)
	assert.Empty(t, devices, "ListActive for user with no devices must return empty/nil")
}

// ─────────────────────────────────────────────────────────────────────────────
// SuppressionRepo additional branches
// ─────────────────────────────────────────────────────────────────────────────

// SC-SUPP-01: Find returns error for a non-ErrNoRows DB failure.
// Triggered by revoking EXECUTE on the security-definer function.
// The existing tests cover the ErrNoRows path and the success path; this covers
// the second `if err != nil` branch (lines 25-27 in suppression.go).
func TestSuppressionRepo_Find_ExecDenied_ReturnsError(t *testing.T) {
	t.Parallel()
	appPool, rawPool := setupTestDB(t)
	r := &repo.SuppressionRepo{}
	ctx := context.Background()

	// Revoke from both notification_api and PUBLIC — PostgreSQL grants EXECUTE
	// to PUBLIC by default for new functions, so revoking from notification_api
	// alone leaves the PUBLIC grant intact and the call still succeeds.
	_, err := rawPool.Exec(ctx, `REVOKE EXECUTE ON FUNCTION email_suppression_find(bytea) FROM PUBLIC, notification_api`)
	require.NoError(t, err)
	t.Cleanup(func() {
		_, _ = rawPool.Exec(ctx, `GRANT EXECUTE ON FUNCTION email_suppression_find(bytea) TO notification_api`)
	})

	hash := hashEmail("error-test@example.com", "some-hmac-key")
	err = pgcommon.RunInTx(context.Background(), appPool, pgcommon.TxOptions{}, func(ctx context.Context, tx pgcommon.Tx) error {
		_, e := r.Find(ctx, tx, hash)
		return e
	})
	require.Error(t, err, "Find must propagate the non-ErrNoRows DB error when EXECUTE is denied")
}

// SC-SUPP-02: Remove returns error when EXECUTE is denied on the security-definer function.
// Covers the `return err` path at line 36 in suppression.go.
func TestSuppressionRepo_Remove_ExecDenied_ReturnsError(t *testing.T) {
	t.Parallel()
	appPool, rawPool := setupTestDB(t)
	r := &repo.SuppressionRepo{}
	ctx := context.Background()

	_, err := rawPool.Exec(ctx, `REVOKE EXECUTE ON FUNCTION email_suppression_remove(bytea) FROM PUBLIC, notification_api`)
	require.NoError(t, err)
	t.Cleanup(func() {
		_, _ = rawPool.Exec(ctx, `GRANT EXECUTE ON FUNCTION email_suppression_remove(bytea) TO notification_api`)
	})

	hash := hashEmail("remove-error@example.com", "some-hmac-key")
	err = pgcommon.RunInTx(context.Background(), appPool, pgcommon.TxOptions{}, func(ctx context.Context, tx pgcommon.Tx) error {
		return r.Remove(ctx, tx, hash)
	})
	require.Error(t, err, "Remove must propagate the Exec error when EXECUTE is denied")
}
