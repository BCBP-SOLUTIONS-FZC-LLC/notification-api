//go:build postgres

package postgres_test

import (
	"context"
	"testing"
	"time"

	"github.com/BCBP-SOLUTIONS-FZC-LLC/notification-api/internal/adapter/outbound/postgres"
	domain "github.com/BCBP-SOLUTIONS-FZC-LLC/notification-api/internal/core/domain"
	pgcommon "github.com/BCBP-SOLUTIONS-FZC-LLC/platform-pgcommon/v2/pkg/pgcommon"
	"github.com/google/uuid"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// U-1-DB-01: List returns seeded notification for the correct tenant+user
func TestInboxRepo_List_ReturnsSeededNotification(t *testing.T) {
	t.Parallel()
	appPool, rawPool := setupTestDB(t)
	_ = rawPool
	r := &repo.InboxRepo{}

	tenantID := uuid.New()
	userID := uuid.New()
	n := seedNotification(t, rawPool, tenantID, userID)

	ctx := withTenantCtx(tenantID.String())
	params := domain.ListInboxParams{TenantID: tenantID, UserID: userID, Limit: 10}

	var items []domain.Notification
	err := pgcommon.RunInTx(ctx, appPool, pgcommon.TxOptions{}, func(ctx context.Context, tx pgcommon.Tx) error {
		var e error
		items, e = r.List(ctx, tx, params)
		return e
	})
	require.NoError(t, err)
	require.Len(t, items, 1)
	assert.Equal(t, n.ID, items[0].ID)
	assert.Equal(t, n.TypeCode, items[0].TypeCode)
}

// U-1-DB-02: List with wrong userID returns empty (RLS isolation)
func TestInboxRepo_List_WrongUser_ReturnsEmpty(t *testing.T) {
	t.Parallel()
	appPool, rawPool := setupTestDB(t)
	_ = rawPool
	r := &repo.InboxRepo{}

	tenantID := uuid.New()
	userID := uuid.New()
	seedNotification(t, rawPool, tenantID, userID)

	ctx := withTenantCtx(tenantID.String())
	params := domain.ListInboxParams{TenantID: tenantID, UserID: uuid.New(), Limit: 10}

	var items []domain.Notification
	err := pgcommon.RunInTx(ctx, appPool, pgcommon.TxOptions{}, func(ctx context.Context, tx pgcommon.Tx) error {
		var e error
		items, e = r.List(ctx, tx, params)
		return e
	})
	require.NoError(t, err)
	assert.Empty(t, items, "wrong userID must return empty list")
}

// U-3-DB-01: CountUnread returns correct count
func TestInboxRepo_CountUnread_ReturnsCount(t *testing.T) {
	t.Parallel()
	appPool, rawPool := setupTestDB(t)
	_ = rawPool
	r := &repo.InboxRepo{}

	tenantID := uuid.New()
	userID := uuid.New()
	seedNotification(t, rawPool, tenantID, userID)
	seedNotification(t, rawPool, tenantID, userID)

	ctx := withTenantCtx(tenantID.String())
	var count int64
	err := pgcommon.RunInTx(ctx, appPool, pgcommon.TxOptions{}, func(ctx context.Context, tx pgcommon.Tx) error {
		var e error
		count, e = r.CountUnread(ctx, tx, tenantID, userID)
		return e
	})
	require.NoError(t, err)
	assert.Equal(t, int64(2), count)
}

// U-4-DB-01: GetForUpdate then MarkRead sets read_at
func TestInboxRepo_MarkRead_SetsReadAt(t *testing.T) {
	t.Parallel()
	appPool, rawPool := setupTestDB(t)
	_ = rawPool
	r := &repo.InboxRepo{}

	tenantID := uuid.New()
	userID := uuid.New()
	n := seedNotification(t, rawPool, tenantID, userID)

	ctx := withTenantCtx(tenantID.String())
	err := pgcommon.RunInTx(ctx, appPool, pgcommon.TxOptions{}, func(ctx context.Context, tx pgcommon.Tx) error {
		notif, e := r.GetForUpdate(ctx, tx, tenantID, userID, n.ID)
		if e != nil {
			return e
		}
		require.NotNil(t, notif)
		assert.Nil(t, notif.ReadAt, "must be unread before marking")
		return r.MarkRead(ctx, tx, tenantID, userID, n.ID, n.CreatedAt)
	})
	require.NoError(t, err)

	// Verify: list should still return it (archived_at is nil)
	var items []domain.Notification
	_ = pgcommon.RunInTx(ctx, appPool, pgcommon.TxOptions{}, func(ctx context.Context, tx pgcommon.Tx) error {
		var e error
		items, e = r.List(ctx, tx, domain.ListInboxParams{TenantID: tenantID, UserID: userID, Limit: 10})
		return e
	})
	require.Len(t, items, 1)
	assert.NotNil(t, items[0].ReadAt, "read_at must be set after MarkRead")
}

// U-5-DB-01: MarkAllRead returns IDs and clears unread count
func TestInboxRepo_MarkAllRead_ReturnsIDs(t *testing.T) {
	t.Parallel()
	appPool, rawPool := setupTestDB(t)
	_ = rawPool
	r := &repo.InboxRepo{}

	tenantID := uuid.New()
	userID := uuid.New()
	n1 := seedNotification(t, rawPool, tenantID, userID)
	n2 := seedNotification(t, rawPool, tenantID, userID)

	ctx := withTenantCtx(tenantID.String())
	var ids []uuid.UUID
	err := pgcommon.RunInTx(ctx, appPool, pgcommon.TxOptions{}, func(ctx context.Context, tx pgcommon.Tx) error {
		var e error
		ids, e = r.MarkAllRead(ctx, tx, tenantID, userID)
		return e
	})
	require.NoError(t, err)
	assert.Len(t, ids, 2)
	assert.Contains(t, ids, n1.ID)
	assert.Contains(t, ids, n2.ID)
}

// U-6-DB-01: Archive sets archived_at, removes from default list
func TestInboxRepo_Archive_SetsArchivedAt(t *testing.T) {
	t.Parallel()
	appPool, rawPool := setupTestDB(t)
	_ = rawPool
	r := &repo.InboxRepo{}

	tenantID := uuid.New()
	userID := uuid.New()
	n := seedNotification(t, rawPool, tenantID, userID)

	ctx := withTenantCtx(tenantID.String())
	var archived bool
	err := pgcommon.RunInTx(ctx, appPool, pgcommon.TxOptions{}, func(ctx context.Context, tx pgcommon.Tx) error {
		var e error
		archived, e = r.Archive(ctx, tx, tenantID, userID, n.ID)
		return e
	})
	require.NoError(t, err)
	assert.True(t, archived, "Archive must return true for unarchived notification")

	// Idempotent: second archive returns false
	var archivedAgain bool
	_ = pgcommon.RunInTx(ctx, appPool, pgcommon.TxOptions{}, func(ctx context.Context, tx pgcommon.Tx) error {
		var e error
		archivedAgain, e = r.Archive(ctx, tx, tenantID, userID, n.ID)
		return e
	})
	assert.False(t, archivedAgain, "already-archived notification → false (idempotent)")

	// Default list (archived_at IS NULL) no longer includes it
	var items []domain.Notification
	_ = pgcommon.RunInTx(ctx, appPool, pgcommon.TxOptions{}, func(ctx context.Context, tx pgcommon.Tx) error {
		var e error
		items, e = r.List(ctx, tx, domain.ListInboxParams{TenantID: tenantID, UserID: userID, Limit: 10})
		return e
	})
	assert.Empty(t, items, "archived notification must be hidden from default list")
}

// GetForUpdate — not found returns nil
func TestInboxRepo_GetForUpdate_NotFound_ReturnsNil(t *testing.T) {
	t.Parallel()
	appPool, rawPool := setupTestDB(t)
	_ = rawPool
	r := &repo.InboxRepo{}

	tenantID := uuid.New()
	userID := uuid.New()
	ctx := withTenantCtx(tenantID.String())

	var notif *domain.Notification
	err := pgcommon.RunInTx(ctx, appPool, pgcommon.TxOptions{}, func(ctx context.Context, tx pgcommon.Tx) error {
		var e error
		notif, e = r.GetForUpdate(ctx, tx, tenantID, userID, uuid.New())
		return e
	})
	require.NoError(t, err)
	assert.Nil(t, notif, "non-existent notification → nil")
}

// List with category filter
func TestInboxRepo_List_CategoryFilter_ReturnsMatchingOnly(t *testing.T) {
	t.Parallel()
	appPool, rawPool := setupTestDB(t)
	_ = rawPool
	r := &repo.InboxRepo{}

	tenantID := uuid.New()
	userID := uuid.New()
	seedNotification(t, rawPool, tenantID, userID) // type_code "work.task_assigned" → category "work"

	ctx := withTenantCtx(tenantID.String())
	var items []domain.Notification
	_ = pgcommon.RunInTx(ctx, appPool, pgcommon.TxOptions{}, func(ctx context.Context, tx pgcommon.Tx) error {
		var e error
		items, e = r.List(ctx, tx, domain.ListInboxParams{
			TenantID: tenantID, UserID: userID,
			Category: "work", Limit: 10,
		})
		return e
	})
	assert.Len(t, items, 1, "'work' category filter must match work.task_assigned")

	_ = pgcommon.RunInTx(ctx, appPool, pgcommon.TxOptions{}, func(ctx context.Context, tx pgcommon.Tx) error {
		var e error
		items, e = r.List(ctx, tx, domain.ListInboxParams{
			TenantID: tenantID, UserID: userID,
			Category: "billing", Limit: 10,
		})
		return e
	})
	assert.Empty(t, items, "'billing' category filter must return nothing")
}

// List pagination with cursor
func TestInboxRepo_List_Cursor_Pagination(t *testing.T) {
	t.Parallel()
	appPool, rawPool := setupTestDB(t)
	_ = rawPool
	r := &repo.InboxRepo{}

	tenantID := uuid.New()
	userID := uuid.New()
	for i := 0; i < 3; i++ {
		seedNotification(t, rawPool, tenantID, userID)
		time.Sleep(time.Millisecond) // ensure different created_at
	}

	ctx := withTenantCtx(tenantID.String())

	// Page 1: limit=2 → repo returns limit+1=3 rows so caller can detect next page.
	// (The handler slices to limit and encodes cursor from the extra row.)
	var page1 []domain.Notification
	_ = pgcommon.RunInTx(ctx, appPool, pgcommon.TxOptions{}, func(ctx context.Context, tx pgcommon.Tx) error {
		var e error
		page1, e = r.List(ctx, tx, domain.ListInboxParams{TenantID: tenantID, UserID: userID, Limit: 2})
		return e
	})
	// Repo returns limit+1 (3 items) so the handler layer can detect there is a next page.
	require.True(t, len(page1) >= 2, "must return at least 2 items")
	// Encode cursor from the last item that fits on page 1 (index 1).
	cursor := domain.InboxCursor{CreatedAt: page1[1].CreatedAt, ID: page1[1].ID}
	var page2 []domain.Notification
	_ = pgcommon.RunInTx(ctx, appPool, pgcommon.TxOptions{}, func(ctx context.Context, tx pgcommon.Tx) error {
		var e error
		page2, e = r.List(ctx, tx, domain.ListInboxParams{
			TenantID: tenantID, UserID: userID, Limit: 2, Cursor: &cursor,
		})
		return e
	})
	assert.True(t, len(page2) >= 1, "page 2 must have the remaining item(s)")
	if len(page2) > 0 {
		assert.NotEqual(t, page1[0].ID, page2[0].ID)
	}
	assert.NotEqual(t, page1[1].ID, page2[0].ID)
}
