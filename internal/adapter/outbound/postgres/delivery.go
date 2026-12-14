package repo

import (
	"context"
	"time"

	pgcommon "github.com/BCBP-SOLUTIONS-FZC-LLC/platform-pgcommon/v2/pkg/pgcommon"
	"github.com/google/uuid"
)

// Delivery is a row from notification_deliveries needed for the O-2 resend path.
type Delivery struct {
	ID                    uuid.UUID
	TenantID              uuid.UUID
	NotificationID        uuid.UUID
	NotificationCreatedAt time.Time // partition key — required in all UPDATE WHERE clauses
	Channel               string
	TargetRef             string
	Status                string
}

// DeliveryRepo handles database operations for notification_deliveries.
type DeliveryRepo struct{}

// GetByID fetches one delivery by its ID and tenant.
// The query does a cross-partition scan on id (acceptable for the admin O-2 path).
// Returns nil, nil when the row does not exist under RLS.
func (r *DeliveryRepo) GetByID(ctx context.Context, tx pgcommon.Tx, tenantID, deliveryID uuid.UUID) (*Delivery, error) {
	const sql = `
SELECT id, tenant_id, notification_id, notification_created_at,
       channel, target_ref, status
FROM   notification_deliveries
WHERE  id = $1 AND tenant_id = $2
LIMIT  1
`
	var d Delivery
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
