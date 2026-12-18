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

// T-1-DB-01: Get with no existing row returns defaults
func TestSettingsRepo_Get_NoRow_ReturnsDefaults(t *testing.T) {
	t.Parallel()
	appPool, rawPool := setupTestDB(t)
	_ = rawPool
	r := &repo.SettingsRepo{}

	tenantID := uuid.New()
	ctx := withTenantCtx(tenantID.String())

	var settings *domain.TenantNotificationSettings
	err := pgcommon.RunInTx(ctx, appPool, pgcommon.TxOptions{}, func(ctx context.Context, tx pgcommon.Tx) error {
		var e error
		settings, e = r.Get(ctx, tx, tenantID)
		return e
	})
	require.NoError(t, err)
	require.NotNil(t, settings)
	assert.Equal(t, domain.DefaultAllowedChannels, settings.AllowedChannels)
	assert.Nil(t, settings.ExternalContentLevel)
}

// T-2-DB-01: Upsert inserts a new row, returns updated=true
func TestSettingsRepo_Upsert_Insert_ReturnsUpdatedTrue(t *testing.T) {
	t.Parallel()
	appPool, rawPool := setupTestDB(t)
	_ = rawPool
	r := &repo.SettingsRepo{}

	tenantID := uuid.New()
	adminID := uuid.New()
	ctx := withTenantCtx(tenantID.String())

	channels := []string{"email", "in_app", "push"}
	var updated bool
	var newVersion int64
	err := pgcommon.RunInTx(ctx, appPool, pgcommon.TxOptions{}, func(ctx context.Context, tx pgcommon.Tx) error {
		var e error
		updated, newVersion, _, e = r.Upsert(ctx, tx, tenantID, adminID, channels, nil, 0)
		return e
	})
	require.NoError(t, err)
	assert.True(t, updated, "first upsert (insert) must return updated=true")
	assert.Equal(t, int64(1), newVersion, "first upsert → record_version = 1")
}

// T-2-DB-02: Upsert with wrong record_version returns updated=false (409)
func TestSettingsRepo_Upsert_WrongVersion_ReturnsFalse(t *testing.T) {
	t.Parallel()
	appPool, rawPool := setupTestDB(t)
	_ = rawPool
	r := &repo.SettingsRepo{}

	tenantID := uuid.New()
	adminID := uuid.New()
	ctx := withTenantCtx(tenantID.String())
	channels := []string{"email", "in_app"}

	// First upsert: creates row with version=1
	_ = pgcommon.RunInTx(ctx, appPool, pgcommon.TxOptions{}, func(ctx context.Context, tx pgcommon.Tx) error {
		_, _, _, e := r.Upsert(ctx, tx, tenantID, adminID, channels, nil, 0)
		return e
	})

	// Second upsert with stale version=0 → conflict
	var updated bool
	err := pgcommon.RunInTx(ctx, appPool, pgcommon.TxOptions{}, func(ctx context.Context, tx pgcommon.Tx) error {
		var e error
		updated, _, _, e = r.Upsert(ctx, tx, tenantID, adminID, channels, nil, 0 /* stale */)
		return e
	})
	require.NoError(t, err)
	assert.False(t, updated, "stale record_version → updated=false (409 version_conflict)")
}

// T-2-DB-03: Upsert updates existing row, increments version
func TestSettingsRepo_Upsert_Update_IncrementsVersion(t *testing.T) {
	t.Parallel()
	appPool, rawPool := setupTestDB(t)
	_ = rawPool
	r := &repo.SettingsRepo{}

	tenantID := uuid.New()
	adminID := uuid.New()
	ctx := withTenantCtx(tenantID.String())
	channels := []string{"email", "in_app"}

	var ver1 int64
	_ = pgcommon.RunInTx(ctx, appPool, pgcommon.TxOptions{}, func(ctx context.Context, tx pgcommon.Tx) error {
		_, ver1, _, _ = r.Upsert(ctx, tx, tenantID, adminID, channels, nil, 0)
		return nil
	})

	var updated bool
	var ver2 int64
	err := pgcommon.RunInTx(ctx, appPool, pgcommon.TxOptions{}, func(ctx context.Context, tx pgcommon.Tx) error {
		var e error
		updated, ver2, _, e = r.Upsert(ctx, tx, tenantID, adminID, channels, nil, ver1)
		return e
	})
	require.NoError(t, err)
	assert.True(t, updated)
	assert.Greater(t, ver2, ver1, "version must increment on successful update")
}
