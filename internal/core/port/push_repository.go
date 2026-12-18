package port

import (
	"context"

	domain "github.com/BCBP-SOLUTIONS-FZC-LLC/notification-api/internal/core/domain"
	pgcommon "github.com/BCBP-SOLUTIONS-FZC-LLC/platform-pgcommon/v2/pkg/pgcommon"
	"github.com/google/uuid"
)

// PushRepository owns push_devices (LLD §4.3.3, PD-1–PD-2).
type PushRepository interface {
	// Register upserts on uq_push_token_active; transfers ownership on shared-device (PD-1).
	Register(ctx context.Context, tx pgcommon.Tx, tenantID, userID uuid.UUID,
		platform, fcmToken string, label, version *string) (domain.UpsertResult, error)

	// Deactivate sets deactivated_at; never hard-deletes (PD-2).
	Deactivate(ctx context.Context, tx pgcommon.Tx, tenantID, userID, deviceID uuid.UUID) error

	// ListActive returns active devices for a user (U-9).
	ListActive(ctx context.Context, tx pgcommon.Tx, tenantID, userID uuid.UUID) ([]domain.PushDevice, error)
}
