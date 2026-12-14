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

// O-2-DB-01: DeliveryRepo.GetByID returns nil for non-existent delivery
func TestDeliveryRepo_GetByID_NotFound_ReturnsNil(t *testing.T) {
	t.Parallel()
	appPool, rawPool := setupTestDB(t)
	_ = rawPool
	r := &repo.DeliveryRepo{}

	tenantID := uuid.New()
	ctx := withTenantCtx(tenantID.String())
	var delivery *domain.Delivery
	err := pgcommon.RunInTx(ctx, appPool, pgcommon.TxOptions{}, func(ctx context.Context, tx pgcommon.Tx) error {
		var e error
		delivery, e = r.GetByID(ctx, tx, tenantID, uuid.New())
		return e
	})
	require.NoError(t, err)
	assert.Nil(t, delivery, "non-existent delivery → nil")
}

// O-2-DB-02: DeliveryRepo.GetByID returns delivery when it exists
func TestDeliveryRepo_GetByID_Found_ReturnsDelivery(t *testing.T) {
	t.Parallel()
	appPool, rawPool := setupTestDB(t)
	_ = rawPool
	r := &repo.DeliveryRepo{}

	tenantID := uuid.New()
	userID := uuid.New()
	n := seedNotification(t, rawPool, tenantID, userID)

	// Seed a delivery row
	deliveryID := uuid.New()
	now := time.Now().UTC().Truncate(time.Microsecond)
	ctx := withTenantCtx(tenantID.String())
	err := pgcommon.RunInTx(ctx, appPool, pgcommon.TxOptions{}, func(ctx context.Context, tx pgcommon.Tx) error {
		_, e := tx.Exec(ctx, `
			INSERT INTO notification_deliveries
			  (id, tenant_id, notification_id, notification_created_at, channel, target_ref, status, created_at, updated_at)
			VALUES ($1,$2,$3,$4,'email','hash-of-email','failed',$5,$5)`,
			deliveryID, tenantID, n.ID, n.CreatedAt, now)
		return e
	})
	require.NoError(t, err)

	var delivery *domain.Delivery
	err = pgcommon.RunInTx(ctx, appPool, pgcommon.TxOptions{}, func(ctx context.Context, tx pgcommon.Tx) error {
		var e error
		delivery, e = r.GetByID(ctx, tx, tenantID, deliveryID)
		return e
	})
	require.NoError(t, err)
	require.NotNil(t, delivery)
	assert.Equal(t, deliveryID, delivery.ID)
	assert.Equal(t, "failed", delivery.Status)
	assert.Equal(t, "email", delivery.Channel)
}
