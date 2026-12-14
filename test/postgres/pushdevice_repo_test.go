//go:build postgres

package postgres_test

import (
	"context"
	"testing"

	"github.com/BCBP-SOLUTIONS-FZC-LLC/notification-api/internal/adapter/outbound/postgres"
	domain "github.com/BCBP-SOLUTIONS-FZC-LLC/notification-api/internal/core/domain"
	pgcommon "github.com/BCBP-SOLUTIONS-FZC-LLC/platform-pgcommon/v2/pkg/pgcommon"
	"github.com/google/uuid"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// U-7-DB-01: Register creates a new push device
func TestPushDeviceRepo_Register_CreatesDevice(t *testing.T) {
	t.Parallel()
	appPool, rawPool := setupTestDB(t)
	_ = rawPool
	r := &repo.PushDeviceRepo{}

	tenantID := uuid.New()
	userID := uuid.New()
	fcmToken := "fcm-token-" + uuid.New().String()

	ctx := withTenantCtx(tenantID.String())
	var result domain.UpsertResult
	err := pgcommon.RunInTx(ctx, appPool, pgcommon.TxOptions{}, func(ctx context.Context, tx pgcommon.Tx) error {
		var e error
		result, e = r.Register(ctx, tx, tenantID, userID, "android", fcmToken, nil, nil)
		return e
	})
	require.NoError(t, err)
	assert.NotEqual(t, uuid.Nil, result.ID)
	assert.True(t, result.Inserted, "new device must set Inserted=true")
}

// U-7-DB-02: Register with same token returns Inserted=false (upsert)
func TestPushDeviceRepo_Register_SameToken_UpdatesExisting(t *testing.T) {
	t.Parallel()
	appPool, rawPool := setupTestDB(t)
	_ = rawPool
	r := &repo.PushDeviceRepo{}

	tenantID := uuid.New()
	userID := uuid.New()
	fcmToken := "shared-fcm-" + uuid.New().String()

	ctx := withTenantCtx(tenantID.String())
	var r1, r2 domain.UpsertResult
	_ = pgcommon.RunInTx(ctx, appPool, pgcommon.TxOptions{}, func(ctx context.Context, tx pgcommon.Tx) error {
		var e error
		r1, e = r.Register(ctx, tx, tenantID, userID, "ios", fcmToken, nil, nil)
		return e
	})
	_ = pgcommon.RunInTx(ctx, appPool, pgcommon.TxOptions{}, func(ctx context.Context, tx pgcommon.Tx) error {
		var e error
		r2, e = r.Register(ctx, tx, tenantID, userID, "ios", fcmToken, nil, nil)
		return e
	})

	assert.True(t, r1.Inserted, "first registration → Inserted=true")
	assert.False(t, r2.Inserted, "re-registration of same token → Inserted=false (upsert)")
	assert.Equal(t, r1.ID, r2.ID, "upsert must return the same ID")
}

// U-8-DB-01: Deactivate sets deactivated_at
func TestPushDeviceRepo_Deactivate_SetsDeactivatedAt(t *testing.T) {
	t.Parallel()
	appPool, rawPool := setupTestDB(t)
	_ = rawPool
	r := &repo.PushDeviceRepo{}

	tenantID := uuid.New()
	userID := uuid.New()
	fcmToken := "deactivate-token-" + uuid.New().String()

	ctx := withTenantCtx(tenantID.String())
	var deviceID uuid.UUID
	_ = pgcommon.RunInTx(ctx, appPool, pgcommon.TxOptions{}, func(ctx context.Context, tx pgcommon.Tx) error {
		result, e := r.Register(ctx, tx, tenantID, userID, "web", fcmToken, nil, nil)
		deviceID = result.ID
		return e
	})

	err := pgcommon.RunInTx(ctx, appPool, pgcommon.TxOptions{}, func(ctx context.Context, tx pgcommon.Tx) error {
		return r.Deactivate(ctx, tx, tenantID, userID, deviceID)
	})
	require.NoError(t, err)

	// ListActive must return empty after deactivation
	var devices []domain.PushDevice
	_ = pgcommon.RunInTx(ctx, appPool, pgcommon.TxOptions{}, func(ctx context.Context, tx pgcommon.Tx) error {
		var e error
		devices, e = r.ListActive(ctx, tx, tenantID, userID)
		return e
	})
	assert.Empty(t, devices, "deactivated device must not appear in ListActive")
}

// U-9-DB-01: ListActive returns active devices
func TestPushDeviceRepo_ListActive_ReturnsActiveDevices(t *testing.T) {
	t.Parallel()
	appPool, rawPool := setupTestDB(t)
	_ = rawPool
	r := &repo.PushDeviceRepo{}

	tenantID := uuid.New()
	userID := uuid.New()

	ctx := withTenantCtx(tenantID.String())
	for i := 0; i < 2; i++ {
		fcmToken := "list-active-token-" + uuid.New().String()
		_ = pgcommon.RunInTx(ctx, appPool, pgcommon.TxOptions{}, func(ctx context.Context, tx pgcommon.Tx) error {
			_, e := r.Register(ctx, tx, tenantID, userID, "android", fcmToken, nil, nil)
			return e
		})
	}

	var devices []domain.PushDevice
	err := pgcommon.RunInTx(ctx, appPool, pgcommon.TxOptions{}, func(ctx context.Context, tx pgcommon.Tx) error {
		var e error
		devices, e = r.ListActive(ctx, tx, tenantID, userID)
		return e
	})
	require.NoError(t, err)
	assert.Len(t, devices, 2)
}
