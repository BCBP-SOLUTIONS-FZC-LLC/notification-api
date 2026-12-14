package port

import (
	"context"

	domain "github.com/BCBP-SOLUTIONS-FZC-LLC/notification-api/internal/core/domain"
	pgcommon "github.com/BCBP-SOLUTIONS-FZC-LLC/platform-pgcommon/v2/pkg/pgcommon"
	"github.com/google/uuid"
)

// DeliveryRepository owns notification_deliveries for the operator resend path
// (LLD §4.3.2, DL-1–DL-3). Only the O-2 fields are projected here.
type DeliveryRepository interface {
	// GetByID fetches one delivery by ID and tenant (cross-partition, O-2 path).
	// Returns nil, nil when not found under RLS.
	GetByID(ctx context.Context, tx pgcommon.Tx, tenantID, deliveryID uuid.UUID) (*domain.Delivery, error)
}
