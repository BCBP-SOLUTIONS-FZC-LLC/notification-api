package repo

import (
	"context"

	domain "github.com/BCBP-SOLUTIONS-FZC-LLC/notification-api/internal/core/domain"

	pgcommon "github.com/BCBP-SOLUTIONS-FZC-LLC/platform-pgcommon/v2/pkg/pgcommon"
	"github.com/google/uuid"
)

// DeliveryRepo handles database operations for notification_deliveries.
type DeliveryRepo struct{}

// GetByID fetches one delivery by its ID and tenant.
// The query does a cross-partition scan on id (acceptable for the admin O-2 path).
// Returns nil, nil when the row does not exist under RLS.
func (r *DeliveryRepo) GetByID(ctx context.Context, tx pgcommon.Tx, tenantID, deliveryID uuid.UUID) (*domain.Delivery, error) {
	const sql = `
SELECT id, tenant_id, notification_id, notification_created_at,
       channel, target_ref, status
FROM   notification_deliveries
WHERE  id = $1 AND tenant_id = $2
LIMIT  1
`
	var d domain.Delivery
	err := tx.QueryRow(ctx, sql, deliveryID, tenantID).Scan(
		&d.ID, &d.TenantID, &d.NotificationID, &d.NotificationCreatedAt,
		&d.Channel, &d.TargetRef, &d.Status,
	)
	if err == pgcommon.ErrNoRows {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return &d, nil
}
