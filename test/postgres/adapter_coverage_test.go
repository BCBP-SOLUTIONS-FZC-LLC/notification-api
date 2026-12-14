//go:build postgres

// adapter_coverage_test.go — targeted tests for RowsAffected()==0 branches
// and InsertIfNew conflict path in the postgres adapters.
//
// These complement the main *_repo_test.go files by exercising branches that
// only fire under specific database state (duplicate insert, already-archived
// row, link with wrong status, revoked integration, etc.).
package postgres_test

import (
	"context"
	"testing"
	"time"

	repo "github.com/BCBP-SOLUTIONS-FZC-LLC/notification-api/internal/adapter/outbound/postgres"
	domain "github.com/BCBP-SOLUTIONS-FZC-LLC/notification-api/internal/core/domain"
	pgcommon "github.com/BCBP-SOLUTIONS-FZC-LLC/platform-pgcommon/v2/pkg/pgcommon"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// ── InboxRepo.Archive ──────────────────────────────────────────────────────

// AC-INB-01: Archive on an already-archived notification returns false (RowsAffected==0).
// The WHERE archived_at IS NULL predicate makes the UPDATE a no-op.
func TestInboxRepo_Archive_AlreadyArchived_ReturnsFalse(t *testing.T) {
	t.Parallel()
	appPool, rawPool := setupTestDB(t)
	r := &repo.InboxRepo{}

	tenantID := uuid.New()
	userID := uuid.New()
	n := seedNotification(t, rawPool, tenantID, userID)

	ctx := withTenantCtx(tenantID.String())

	// First archive: must succeed.
	var first bool
	err := pgcommon.RunInTx(ctx, appPool, pgcommon.TxOptions{}, func(ctx context.Context, tx pgcommon.Tx) error {
		var e error
		first, e = r.Archive(ctx, tx, tenantID, userID, n.ID)
		return e
	})
	require.NoError(t, err)
	require.True(t, first, "first Archive must return true")

	// Second archive: WHERE archived_at IS NULL is false → RowsAffected()==0 → false.
	var second bool
	err = pgcommon.RunInTx(ctx, appPool, pgcommon.TxOptions{}, func(ctx context.Context, tx pgcommon.Tx) error {
		var e error
		second, e = r.Archive(ctx, tx, tenantID, userID, n.ID)
		return e
	})
	require.NoError(t, err)
	assert.False(t, second, "archiving an already-archived notification must return false (idempotent)")
}

// AC-INB-02: Archive on a notification that belongs to a different user
// returns false (tenant_id/user_id/id triple does not match).
func TestInboxRepo_Archive_WrongUser_ReturnsFalse(t *testing.T) {
	t.Parallel()
	appPool, rawPool := setupTestDB(t)
	r := &repo.InboxRepo{}

	tenantID := uuid.New()
	userID := uuid.New()
	n := seedNotification(t, rawPool, tenantID, userID)

	ctx := withTenantCtx(tenantID.String())
	otherUser := uuid.New()

	var updated bool
	err := pgcommon.RunInTx(ctx, appPool, pgcommon.TxOptions{}, func(ctx context.Context, tx pgcommon.Tx) error {
		var e error
		updated, e = r.Archive(ctx, tx, tenantID, otherUser, n.ID)
		return e
	})
	require.NoError(t, err)
	assert.False(t, updated, "Archive with wrong userID must return false")
}

// AC-INB-03: InsertIfNew ON CONFLICT DO NOTHING returns false when a
// duplicate (source_event_id, user_id, type_code, created_at) already exists.
func TestInboxRepo_InsertIfNew_Duplicate_ReturnsFalse(t *testing.T) {
	t.Parallel()
	appPool, _ := setupTestDB(t)
	r := &repo.InboxRepo{}

	tenantID := uuid.New()
	userID := uuid.New()
	now := time.Now().UTC().Truncate(time.Microsecond)
	sourceEventID := uuid.New()

	params := domain.InsertParams{
		ID:            uuid.New(),
		TenantID:      tenantID,
		UserID:        userID,
		TypeCode:      "work.task_assigned",
		SourceEventID: sourceEventID,
		CollapseKey:   "work.task_assigned",
		Title:         "Task assigned",
		Body:          "You have a new task.",
		DeepLink:      "/tasks",
		CreatedAt:     now,
	}

	ctx := withTenantCtx(tenantID.String())

	// First insert: must succeed and return true.
	var first bool
	err := pgcommon.RunInTx(ctx, appPool, pgcommon.TxOptions{}, func(ctx context.Context, tx pgcommon.Tx) error {
		var e error
		first, e = r.InsertIfNew(ctx, tx, params)
		return e
	})
	require.NoError(t, err)
	require.True(t, first, "first InsertIfNew must return true")

	// Duplicate with the same (source_event_id, user_id, type_code, created_at):
	// ON CONFLICT DO NOTHING → QueryRow returns pgcommon.ErrNoRows → false.
	params.ID = uuid.New() // different PK, same conflict key
	var second bool
	err = pgcommon.RunInTx(ctx, appPool, pgcommon.TxOptions{}, func(ctx context.Context, tx pgcommon.Tx) error {
		var e error
		second, e = r.InsertIfNew(ctx, tx, params)
		return e
	})
	require.NoError(t, err)
	assert.False(t, second, "duplicate InsertIfNew must return false (ON CONFLICT DO NOTHING)")
}

// ── ChatRepo.SetDefaultChannel ────────────────────────────────────────────

// AC-CHT-01: SetDefaultChannel on a revoked integration returns false
// because the WHERE state='active' predicate is not satisfied.
func TestChatRepo_SetDefaultChannel_RevokedIntegration_ReturnsFalse(t *testing.T) {
	t.Parallel()
	appPool, rawPool := setupTestDB(t)
	chatR := &repo.ChatRepo{}

	tenantID := uuid.New()
	ci := seedChatIntegration(t, appPool, rawPool, tenantID, "slack")

	ctx := withTenantCtx(tenantID.String())

	// Revoke the integration first.
	err := pgcommon.RunInTx(ctx, appPool, pgcommon.TxOptions{}, func(ctx context.Context, tx pgcommon.Tx) error {
		return chatR.RevokeIntegration(ctx, tx, ci.ID)
	})
	require.NoError(t, err)

	// SetDefaultChannel on a revoked integration: state != 'active' → RowsAffected()==0.
	var updated bool
	err = pgcommon.RunInTx(ctx, appPool, pgcommon.TxOptions{}, func(ctx context.Context, tx pgcommon.Tx) error {
		var e error
		updated, e = chatR.SetDefaultChannel(ctx, tx, tenantID, "slack", "C09999ZZZZ")
		return e
	})
	require.NoError(t, err)
	assert.False(t, updated, "SetDefaultChannel on revoked integration must return false")
}

// AC-CHT-02: SetDefaultChannel for an unknown provider returns false (no rows match).
func TestChatRepo_SetDefaultChannel_UnknownProvider_ReturnsFalse(t *testing.T) {
	t.Parallel()
	appPool, rawPool := setupTestDB(t)
	_ = rawPool
	chatR := &repo.ChatRepo{}

	tenantID := uuid.New()
	// No integration seeded for 'teams'.

	ctx := withTenantCtx(tenantID.String())
	var updated bool
	err := pgcommon.RunInTx(ctx, appPool, pgcommon.TxOptions{}, func(ctx context.Context, tx pgcommon.Tx) error {
		var e error
		updated, e = chatR.SetDefaultChannel(ctx, tx, tenantID, "teams", "general")
		return e
	})
	require.NoError(t, err)
	assert.False(t, updated, "SetDefaultChannel with no matching integration must return false")
}

// ── ChatRepo.ConfirmUserLink ───────────────────────────────────────────────

// AC-CHT-03: ConfirmUserLink when link is already 'confirmed' returns false.
// The WHERE status='matched' clause makes the UPDATE a no-op.
func TestChatRepo_ConfirmUserLink_AlreadyConfirmed_ReturnsFalse(t *testing.T) {
	t.Parallel()
	appPool, rawPool := setupTestDB(t)
	_ = rawPool
	chatR := &repo.ChatRepo{}

	tenantID := uuid.New()
	ci := seedChatIntegration(t, appPool, rawPool, tenantID, "teams")
	userID := uuid.New()

	ctx := withTenantCtx(tenantID.String())

	// Seed link as 'matched'.
	err := pgcommon.RunInTx(ctx, appPool, pgcommon.TxOptions{}, func(ctx context.Context, tx pgcommon.Tx) error {
		return chatR.UpsertUserLinkStatus(ctx, tx, tenantID, userID, ci.ID, "matched")
	})
	require.NoError(t, err)

	// First confirm: transitions matched → confirmed, returns true.
	var first bool
	err = pgcommon.RunInTx(ctx, appPool, pgcommon.TxOptions{}, func(ctx context.Context, tx pgcommon.Tx) error {
		var e error
		first, e = chatR.ConfirmUserLink(ctx, tx, tenantID, userID, ci.ID)
		return e
	})
	require.NoError(t, err)
	require.True(t, first, "first ConfirmUserLink (matched→confirmed) must return true")

	// Second confirm: status is now 'confirmed', WHERE status='matched' fails → RowsAffected()==0.
	var second bool
	err = pgcommon.RunInTx(ctx, appPool, pgcommon.TxOptions{}, func(ctx context.Context, tx pgcommon.Tx) error {
		var e error
		second, e = chatR.ConfirmUserLink(ctx, tx, tenantID, userID, ci.ID)
		return e
	})
	require.NoError(t, err)
	assert.False(t, second, "ConfirmUserLink on already-confirmed link must return false")
}

// AC-CHT-04: ConfirmUserLink when no link exists for the user returns false.
func TestChatRepo_ConfirmUserLink_NoLink_ReturnsFalse(t *testing.T) {
	t.Parallel()
	appPool, rawPool := setupTestDB(t)
	_ = rawPool
	chatR := &repo.ChatRepo{}

	tenantID := uuid.New()
	ci := seedChatIntegration(t, appPool, rawPool, tenantID, "slack")
	userID := uuid.New() // no link seeded for this user

	ctx := withTenantCtx(tenantID.String())
	var confirmed bool
	err := pgcommon.RunInTx(ctx, appPool, pgcommon.TxOptions{}, func(ctx context.Context, tx pgcommon.Tx) error {
		var e error
		confirmed, e = chatR.ConfirmUserLink(ctx, tx, tenantID, userID, ci.ID)
		return e
	})
	require.NoError(t, err)
	assert.False(t, confirmed, "ConfirmUserLink with no link must return false")
}

// ── Postgres adapter Exec error branches ───────────────────────────────────
// These cover the `return false, err` / `return nil, err` branches when the
// underlying UPDATE / INSERT returns a genuine DB error (not ErrNoRows).
// Triggered by revoking the UPDATE / INSERT permission from notification_api.

// AC-CHAT-02: SetDefaultChannel returns error when UPDATE is denied (Exec error).
func TestChatRepo_SetDefaultChannel_ExecError_ReturnsError(t *testing.T) {
	t.Parallel()
	appPool, rawPool := setupTestDB(t)
	r := &repo.ChatRepo{}
	ctx := context.Background()

	tenantID := uuid.New()
	seedChatIntegrationRaw(t, rawPool, tenantID, "slack")

	// Revoke UPDATE so the Exec call fails.
	_, err := rawPool.Exec(ctx, `REVOKE UPDATE ON chat_integrations FROM notification_api`)
	require.NoError(t, err)
	t.Cleanup(func() {
		_, _ = rawPool.Exec(ctx, `GRANT UPDATE ON chat_integrations TO notification_api`)
	})

	appCtx := withTenantCtx(tenantID.String())
	err = pgcommon.RunInTx(appCtx, appPool, pgcommon.TxOptions{}, func(ctx context.Context, tx pgcommon.Tx) error {
		_, e := r.SetDefaultChannel(ctx, tx, tenantID, "slack", "C0123456")
		return e
	})
	require.Error(t, err, "expected an error when UPDATE is denied")
}

// AC-CHAT-03: ConfirmUserLink returns error when UPDATE is denied (Exec error).
func TestChatRepo_ConfirmUserLink_ExecError_ReturnsError(t *testing.T) {
	t.Parallel()
	appPool, rawPool := setupTestDB(t)
	r := &repo.ChatRepo{}
	ctx := context.Background()

	tenantID := uuid.New()
	integrationID := seedChatIntegrationRaw(t, rawPool, tenantID, "teams")
	userID := uuid.New()
	// Seed a matched link.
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
		_, e := r.ConfirmUserLink(ctx, tx, tenantID, userID, integrationID)
		return e
	})
	require.Error(t, err, "expected an error when UPDATE is denied")
}

// AC-INB-03: InboxRepo.Archive returns error when UPDATE is denied (Exec error).
func TestInboxRepo_Archive_ExecError_ReturnsError(t *testing.T) {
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
		_, e := r.Archive(ctx, tx, tenantID, userID, n.ID)
		return e
	})
	require.Error(t, err, "expected an error when UPDATE is denied")
}

// seedChatIntegrationRaw is a helper that inserts a chat integration via rawPool
// and returns the integration ID.
func seedChatIntegrationRaw(t testing.TB, rawPool *pgxpool.Pool, tenantID uuid.UUID, provider string) uuid.UUID {
	t.Helper()
	id := uuid.New()
	_, err := rawPool.Exec(context.Background(), `
		INSERT INTO chat_integrations
		  (id, tenant_id, provider, external_tenant_id, state, installed_by, installed_at)
		VALUES ($1,$2,$3,$4,'active',$5,now())`,
		id, tenantID, provider, "ext-"+uuid.New().String(), uuid.New())
	require.NoError(t, err)
	return id
}

// ── Additional scan/exec error branches via permission revocation ─────────────

// AC-INB-04: InboxRepo.MarkAllRead returns scan error when UPDATE is denied.
func TestInboxRepo_MarkAllRead_UpdateDenied_ReturnsError(t *testing.T) {
	t.Parallel()
	appPool, rawPool := setupTestDB(t)
	r := &repo.InboxRepo{}
	ctx := context.Background()

	tenantID := uuid.New()
	userID := uuid.New()
	seedNotification(t, rawPool, tenantID, userID)

	_, err := rawPool.Exec(ctx, `REVOKE UPDATE ON notifications FROM notification_api`)
	require.NoError(t, err)
	t.Cleanup(func() {
		_, _ = rawPool.Exec(ctx, `GRANT UPDATE ON notifications TO notification_api`)
	})

	appCtx := withTenantCtx(tenantID.String())
	err = pgcommon.RunInTx(appCtx, appPool, pgcommon.TxOptions{}, func(ctx context.Context, tx pgcommon.Tx) error {
		_, e := r.MarkAllRead(ctx, tx, tenantID, userID)
		return e
	})
	require.Error(t, err)
}

// AC-SETTINGS-01: SettingsRepo.Upsert returns error when INSERT/UPDATE is denied.
func TestSettingsRepo_Upsert_InsertDenied_ReturnsError(t *testing.T) {
	t.Parallel()
	appPool, rawPool := setupTestDB(t)
	r := &repo.SettingsRepo{}
	ctx := context.Background()

	tenantID := uuid.New()

	_, err := rawPool.Exec(ctx, `REVOKE INSERT, UPDATE ON tenant_notification_settings FROM notification_api`)
	require.NoError(t, err)
	t.Cleanup(func() {
		_, _ = rawPool.Exec(ctx, `GRANT INSERT, UPDATE ON tenant_notification_settings TO notification_api`)
	})

	appCtx := withTenantCtx(tenantID.String())
	err = pgcommon.RunInTx(appCtx, appPool, pgcommon.TxOptions{}, func(ctx context.Context, tx pgcommon.Tx) error {
		_, _, _, e := r.Upsert(ctx, tx, tenantID, uuid.New(),
			[]string{"in_app"}, nil, 0)
		return e
	})
	require.Error(t, err)
}

// AC-PUSH-01: PushDeviceRepo.ListActive returns error when SELECT is denied.
func TestPushDeviceRepo_ListActive_SelectDenied_ReturnsError(t *testing.T) {
	t.Parallel()
	appPool, rawPool := setupTestDB(t)
	r := &repo.PushDeviceRepo{}
	ctx := context.Background()

	tenantID := uuid.New()
	userID := uuid.New()

	_, err := rawPool.Exec(ctx, `REVOKE SELECT ON push_devices FROM notification_api`)
	require.NoError(t, err)
	t.Cleanup(func() {
		_, _ = rawPool.Exec(ctx, `GRANT SELECT ON push_devices TO notification_api`)
	})

	appCtx := withTenantCtx(tenantID.String())
	err = pgcommon.RunInTx(appCtx, appPool, pgcommon.TxOptions{}, func(ctx context.Context, tx pgcommon.Tx) error {
		_, e := r.ListActive(ctx, tx, tenantID, userID)
		return e
	})
	require.Error(t, err)
}

// AC-CHAT-04: ChatRepo.GetUserLinksByTenantUser returns error when SELECT is denied.
func TestChatRepo_GetUserLinksByTenantUser_SelectDenied_ReturnsError(t *testing.T) {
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
		_, e := r.GetUserLinksByTenantUser(ctx, tx, tenantID, uuid.New())
		return e
	})
	require.Error(t, err)
}

// AC-CHAT-05: ChatRepo.ListIntegrations returns error when SELECT is denied.
func TestChatRepo_ListIntegrations_SelectDenied_ReturnsError(t *testing.T) {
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
		_, e := r.ListIntegrations(ctx, tx, tenantID)
		return e
	})
	require.Error(t, err)
}

// ── Additional error paths via permission revocation ──────────────────────────

// AC-INB-05: InboxRepo.InsertIfNew returns error when INSERT is denied.
func TestInboxRepo_InsertIfNew_InsertDenied_ReturnsError(t *testing.T) {
	t.Parallel()
	appPool, rawPool := setupTestDB(t)
	r := &repo.InboxRepo{}
	ctx := context.Background()

	tenantID := uuid.New()
	userID := uuid.New()

	_, err := rawPool.Exec(ctx, `REVOKE INSERT ON notifications FROM notification_api`)
	require.NoError(t, err)
	t.Cleanup(func() {
		_, _ = rawPool.Exec(ctx, `GRANT INSERT ON notifications TO notification_api`)
	})

	appCtx := withTenantCtx(tenantID.String())
	err = pgcommon.RunInTx(appCtx, appPool, pgcommon.TxOptions{}, func(ctx context.Context, tx pgcommon.Tx) error {
		_, e := r.InsertIfNew(ctx, tx, domain.InsertParams{
			ID: uuid.New(), TenantID: tenantID, UserID: userID,
			TypeCode: "work.test", SourceEventID: uuid.New(),
			CollapseKey: "work.test", Title: "T", Body: "B",
			DeepLink: "https://app.example.com", CreatedAt: time.Now().UTC(),
		})
		return e
	})
	require.Error(t, err)
}

// AC-SETTINGS-02: SettingsRepo.Get returns error when SELECT is denied.
func TestSettingsRepo_Get_SelectDenied_ReturnsError(t *testing.T) {
	t.Parallel()
	appPool, rawPool := setupTestDB(t)
	r := &repo.SettingsRepo{}
	ctx := context.Background()

	tenantID := uuid.New()

	_, err := rawPool.Exec(ctx, `REVOKE SELECT ON tenant_notification_settings FROM notification_api`)
	require.NoError(t, err)
	t.Cleanup(func() {
		_, _ = rawPool.Exec(ctx, `GRANT SELECT ON tenant_notification_settings TO notification_api`)
	})

	appCtx := withTenantCtx(tenantID.String())
	err = pgcommon.RunInTx(appCtx, appPool, pgcommon.TxOptions{}, func(ctx context.Context, tx pgcommon.Tx) error {
		_, e := r.Get(ctx, tx, tenantID)
		return e
	})
	require.Error(t, err)
}

// AC-DELIVERY-01: DeliveryRepo.GetByID returns error when SELECT is denied.
func TestDeliveryRepo_GetByID_SelectDenied_ReturnsError(t *testing.T) {
	t.Parallel()
	appPool, rawPool := setupTestDB(t)
	r := &repo.DeliveryRepo{}
	ctx := context.Background()

	tenantID := uuid.New()

	_, err := rawPool.Exec(ctx, `REVOKE SELECT ON notification_deliveries FROM notification_api`)
	require.NoError(t, err)
	t.Cleanup(func() {
		_, _ = rawPool.Exec(ctx, `GRANT SELECT ON notification_deliveries TO notification_api`)
	})

	appCtx := withTenantCtx(tenantID.String())
	err = pgcommon.RunInTx(appCtx, appPool, pgcommon.TxOptions{}, func(ctx context.Context, tx pgcommon.Tx) error {
		_, e := r.GetByID(ctx, tx, tenantID, uuid.New())
		return e
	})
	require.Error(t, err)
}

// AC-INB-06: InboxRepo.GetForUpdate returns error when SELECT is denied.
func TestInboxRepo_GetForUpdate_SelectDenied_ReturnsError(t *testing.T) {
	t.Parallel()
	appPool, rawPool := setupTestDB(t)
	r := &repo.InboxRepo{}
	ctx := context.Background()

	tenantID := uuid.New()

	_, err := rawPool.Exec(ctx, `REVOKE SELECT ON notifications FROM notification_api`)
	require.NoError(t, err)
	t.Cleanup(func() {
		_, _ = rawPool.Exec(ctx, `GRANT SELECT ON notifications TO notification_api`)
	})

	appCtx := withTenantCtx(tenantID.String())
	err = pgcommon.RunInTx(appCtx, appPool, pgcommon.TxOptions{}, func(ctx context.Context, tx pgcommon.Tx) error {
		_, e := r.GetForUpdate(ctx, tx, tenantID, uuid.New(), uuid.New())
		return e
	})
	require.Error(t, err)
}

// AC-INB-07: InboxRepo.List returns error when SELECT is denied.
func TestInboxRepo_List_SelectDenied_ReturnsError(t *testing.T) {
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
		_, e := r.List(ctx, tx, domain.ListInboxParams{
			TenantID: tenantID, UserID: userID, Limit: 10,
		})
		return e
	})
	require.Error(t, err)
}
