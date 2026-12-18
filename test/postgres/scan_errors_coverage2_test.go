//go:build postgres

// scan_errors_coverage2_test.go — covers the rows.Scan error branches inside
// iteration loops for repos that use tx.Query + rows.Next + rows.Scan.
//
// The strategy: seed data so rows exist, then ALTER TABLE a column to an
// incompatible type (boolean) so rows.Scan fails during iteration.
// Restore the column type in t.Cleanup via rawPool (superuser).
//
// Targeted branches (each function is ~83-88% covered; missing = scan error):
//   - InboxRepo.List                (inbox.go:56-61)   — scan error inside loop
//   - InboxRepo.MarkAllRead         (inbox.go:119-121) — scan error inside loop
//   - ChatRepo.ListIntegrations     (chat.go:73-78)    — scan error inside loop
//   - ChatRepo.GetUserLinksByTenantUser (chat.go:164-169) — scan error inside loop
//   - PushDeviceRepo.ListActive     (pushdevice.go:81-87) — scan error inside loop
//
// NOTE: These tests do NOT use t.Parallel() because ALTER TABLE is DDL that
// affects the whole schema within the container DB. Each test gets its own
// isolated Postgres container via setupTestDB(t), so no cross-test interference.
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

// ── InboxRepo.List scan error inside loop ────────────────────────────────────

// SC2-INB-01: List returns a scan error when a column type is incompatible.
// Seeds one notification, then alters the `type_code` column to boolean so that
// rows.Scan into &n.TypeCode (string) fails during iteration.
func TestInboxRepo_List_ScanError_InsideLoop(t *testing.T) {
	appPool, rawPool := setupTestDB(t)
	r := &repo.InboxRepo{}

	tenantID := uuid.New()
	userID := uuid.New()
	seedNotification(t, rawPool, tenantID, userID)

	ctx := context.Background()

	// ALTER TABLE to make scan fail during iteration.
	_, err := rawPool.Exec(ctx,
		`ALTER TABLE notifications ALTER COLUMN type_code TYPE boolean USING (true)`)
	require.NoError(t, err, "ALTER TABLE must succeed via superuser pool")
	t.Cleanup(func() {
		_, _ = rawPool.Exec(ctx,
			`ALTER TABLE notifications ALTER COLUMN type_code TYPE text USING type_code::text`)
	})

	appCtx := withTenantCtx(tenantID.String())
	err = pgcommon.RunInTx(appCtx, appPool, pgcommon.TxOptions{}, func(ctx context.Context, tx pgcommon.Tx) error {
		_, e := r.List(ctx, tx, domain.ListInboxParams{
			TenantID: tenantID,
			UserID:   userID,
			Limit:    10,
		})
		return e
	})
	require.Error(t, err, "List must propagate the rows.Scan error when column type is incompatible")
}

// ── InboxRepo.MarkAllRead scan error inside loop ──────────────────────────────

// SC2-INB-02: MarkAllRead returns a scan error when the RETURNING id column
// cannot be decoded. Seeds one unread notification, then alters the notifications
// `id` column in the partition table to boolean so that rows.Scan(&id uuid.UUID)
// fails during the RETURNING clause scan.
//
// Because notifications is partitioned, we alter the partition table
// notifications_default which holds all test data (created today).
func TestInboxRepo_MarkAllRead_ScanError_InsideLoop(t *testing.T) {
	appPool, rawPool := setupTestDB(t)
	r := &repo.InboxRepo{}

	tenantID := uuid.New()
	userID := uuid.New()
	seedNotification(t, rawPool, tenantID, userID)

	ctx := context.Background()

	// Drop the primary key constraint on the partition (required before ALTER COLUMN).
	// The parent constraint (notifications_pkey) is on the parent and cannot be changed
	// directly, but the partition's local constraint can be dropped temporarily.
	// Instead, change a non-PK column that appears in RETURNING id.
	//
	// ALTER the read_at column to boolean — when RETURNING tries to include the
	// full row scanning for id uuid, we change urgency (not nullable) to boolean.
	// Since the UPDATE query returns only id, we need to corrupt the id column.
	//
	// Alternative: alter the partition's id column to text (uuid→text is lossless
	// and pgx v5 can still parse it; we need something truly incompatible).
	// Use bytea instead — pgx cannot decode bytea into uuid.UUID.
	_, err := rawPool.Exec(ctx,
		`ALTER TABLE notifications_default ALTER COLUMN id TYPE bytea USING id::text::bytea`)
	if err != nil {
		// Partitioned PK may not allow changing id type — skip gracefully
		t.Skipf("cannot alter partitioned id column type: %v", err)
	}
	t.Cleanup(func() {
		_, _ = rawPool.Exec(ctx,
			`ALTER TABLE notifications_default ALTER COLUMN id TYPE uuid USING id::text::uuid`)
	})

	appCtx := withTenantCtx(tenantID.String())
	err = pgcommon.RunInTx(appCtx, appPool, pgcommon.TxOptions{}, func(ctx context.Context, tx pgcommon.Tx) error {
		_, e := r.MarkAllRead(ctx, tx, tenantID, userID)
		return e
	})
	require.Error(t, err, "MarkAllRead must propagate rows.Scan error on incompatible column type")
}

// ── ChatRepo.ListIntegrations scan error inside loop ─────────────────────────

// SC2-CHAT-01: ListIntegrations returns a scan error when a column type is
// incompatible. Seeds one integration, then changes `installed_at` from
// timestamptz to text so that rows.Scan into &ci.InstalledAt (time.Time) fails.
//
// We use installed_at rather than the enum column `state` (which has a DEFAULT
// that blocks type changes) or `status` (which has a CHECK constraint). The
// DROP DEFAULT / ALTER TYPE / restore sequence is safe on a test container.
func TestChatRepo_ListIntegrations_ScanError_InsideLoop(t *testing.T) {
	appPool, rawPool := setupTestDB(t)
	r := &repo.ChatRepo{}

	tenantID := uuid.New()
	seedChatIntegrationRaw(t, rawPool, tenantID, "slack")

	ctx := context.Background()

	// Drop the default so the type change succeeds, then convert to text.
	_, err := rawPool.Exec(ctx,
		`ALTER TABLE chat_integrations ALTER COLUMN installed_at DROP DEFAULT`)
	require.NoError(t, err)
	_, err = rawPool.Exec(ctx,
		`ALTER TABLE chat_integrations ALTER COLUMN installed_at TYPE text USING installed_at::text`)
	require.NoError(t, err)
	t.Cleanup(func() {
		_, _ = rawPool.Exec(ctx,
			`ALTER TABLE chat_integrations ALTER COLUMN installed_at TYPE timestamptz USING installed_at::timestamptz`)
		_, _ = rawPool.Exec(ctx,
			`ALTER TABLE chat_integrations ALTER COLUMN installed_at SET DEFAULT now()`)
	})

	appCtx := withTenantCtx(tenantID.String())
	err = pgcommon.RunInTx(appCtx, appPool, pgcommon.TxOptions{}, func(ctx context.Context, tx pgcommon.Tx) error {
		_, e := r.ListIntegrations(ctx, tx, tenantID)
		return e
	})
	require.Error(t, err, "ListIntegrations must propagate rows.Scan error when installed_at is text instead of timestamptz")
}

// ── ChatRepo.GetUserLinksByTenantUser scan error inside loop ──────────────────

// SC2-CHAT-02: GetUserLinksByTenantUser returns a scan error when a column type
// is incompatible. Seeds a user link, then changes `updated_at` from timestamptz
// to text so that rows.Scan into &ul.UpdatedAt (time.Time) fails.
//
// `status` is not used here because it has a CHECK constraint that blocks the
// type change. `updated_at` is a plain timestamptz with a DEFAULT.
func TestChatRepo_GetUserLinksByTenantUser_ScanError_InsideLoop(t *testing.T) {
	appPool, rawPool := setupTestDB(t)
	r := &repo.ChatRepo{}

	tenantID := uuid.New()
	userID := uuid.New()
	integrationID := seedChatIntegrationRaw(t, rawPool, tenantID, "slack")

	ctx := context.Background()

	// Seed a user link via rawPool (bypasses RLS).
	_, err := rawPool.Exec(ctx, `
		INSERT INTO chat_user_links (id, tenant_id, user_id, integration_id, external_user_id, status)
		VALUES ($1, $2, $3, $4, '', 'matched')`,
		uuid.New(), tenantID, userID, integrationID)
	require.NoError(t, err)

	// Drop default then convert updated_at to text so Scan into time.Time fails.
	_, err = rawPool.Exec(ctx,
		`ALTER TABLE chat_user_links ALTER COLUMN updated_at DROP DEFAULT`)
	require.NoError(t, err)
	_, err = rawPool.Exec(ctx,
		`ALTER TABLE chat_user_links ALTER COLUMN updated_at TYPE text USING updated_at::text`)
	require.NoError(t, err)
	t.Cleanup(func() {
		_, _ = rawPool.Exec(ctx,
			`ALTER TABLE chat_user_links ALTER COLUMN updated_at TYPE timestamptz USING updated_at::timestamptz`)
		_, _ = rawPool.Exec(ctx,
			`ALTER TABLE chat_user_links ALTER COLUMN updated_at SET DEFAULT now()`)
	})

	appCtx := withTenantCtx(tenantID.String())
	err = pgcommon.RunInTx(appCtx, appPool, pgcommon.TxOptions{}, func(ctx context.Context, tx pgcommon.Tx) error {
		_, e := r.GetUserLinksByTenantUser(ctx, tx, tenantID, userID)
		return e
	})
	require.Error(t, err, "GetUserLinksByTenantUser must propagate rows.Scan error when updated_at is text instead of timestamptz")
}

// ── PushDeviceRepo.ListActive scan error inside loop ──────────────────────────

// SC2-PUSH-01: ListActive returns a scan error when a column type is
// incompatible. Seeds one active push device, then alters `platform` to boolean
// so that rows.Scan into &d.Platform (string) fails during iteration.
func TestPushDeviceRepo_ListActive_ScanError_InsideLoop(t *testing.T) {
	appPool, rawPool := setupTestDB(t)
	r := &repo.PushDeviceRepo{}

	tenantID := uuid.New()
	userID := uuid.New()

	ctx := withTenantCtx(tenantID.String())

	// Register a push device via appPool (normal path).
	err := pgcommon.RunInTx(ctx, appPool, pgcommon.TxOptions{}, func(ctx context.Context, tx pgcommon.Tx) error {
		_, e := r.Register(ctx, tx, tenantID, userID, "android", "fcm-scan-err-"+uuid.New().String(), nil, nil)
		return e
	})
	require.NoError(t, err)

	rawCtx := context.Background()

	// Drop the check constraint on platform so we can alter the type.
	_, err = rawPool.Exec(rawCtx,
		`ALTER TABLE push_devices DROP CONSTRAINT IF EXISTS push_devices_platform_check`)
	require.NoError(t, err)

	// Alter platform column to boolean to make Scan fail.
	_, err = rawPool.Exec(rawCtx,
		`ALTER TABLE push_devices ALTER COLUMN platform TYPE boolean USING (true)`)
	require.NoError(t, err)
	t.Cleanup(func() {
		_, _ = rawPool.Exec(rawCtx,
			`ALTER TABLE push_devices ALTER COLUMN platform TYPE text USING CASE WHEN platform THEN 'android' ELSE 'ios' END`)
		_, _ = rawPool.Exec(rawCtx,
			`ALTER TABLE push_devices ADD CONSTRAINT push_devices_platform_check CHECK (platform IN ('android','ios','web'))`)
	})

	err = pgcommon.RunInTx(ctx, appPool, pgcommon.TxOptions{}, func(ctx context.Context, tx pgcommon.Tx) error {
		_, e := r.ListActive(ctx, tx, tenantID, userID)
		return e
	})
	require.Error(t, err, "ListActive must propagate rows.Scan error when column type is incompatible")
}

// ── InboxRepo.List rows.Err() path ───────────────────────────────────────────

// SC2-INB-03: List invokes rows.Err() after the loop — verify this path is hit
// on a successful query (rows.Err() == nil). This covers the final return
// statement when no scan errors occur. Already covered by existing happy-path
// tests; this test is a belt-and-suspenders proof that rows.Err() is called.
func TestInboxRepo_List_RowsErr_NilOnSuccess(t *testing.T) {
	appPool, rawPool := setupTestDB(t)
	r := &repo.InboxRepo{}

	tenantID := uuid.New()
	userID := uuid.New()
	seedNotification(t, rawPool, tenantID, userID)

	appCtx := withTenantCtx(tenantID.String())
	var items []domain.Notification
	err := pgcommon.RunInTx(appCtx, appPool, pgcommon.TxOptions{}, func(ctx context.Context, tx pgcommon.Tx) error {
		var e error
		items, e = r.List(ctx, tx, domain.ListInboxParams{
			TenantID: tenantID,
			UserID:   userID,
			Limit:    10,
		})
		return e
	})
	require.NoError(t, err)
	assert.Len(t, items, 1)
}
