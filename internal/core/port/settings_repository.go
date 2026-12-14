package port

import (
	"context"
	"time"

	domain "github.com/BCBP-SOLUTIONS-FZC-LLC/notification-api/internal/core/domain"
	pgcommon "github.com/BCBP-SOLUTIONS-FZC-LLC/platform-pgcommon/v2/pkg/pgcommon"
	"github.com/google/uuid"
)

// SettingsRepository owns tenant_notification_settings (LLD §4.3.6, TS-1–TS-2).
type SettingsRepository interface {
	// Get returns the settings row or defaults when no row exists.
	Get(ctx context.Context, tx pgcommon.Tx, tenantID uuid.UUID) (*domain.TenantNotificationSettings, error)

	// Upsert writes settings with optimistic concurrency on record_version (TS-1).
	// Returns (false, 0, zero, nil) on version_conflict (409 to caller).
	Upsert(ctx context.Context, tx pgcommon.Tx, tenantID, updatedBy uuid.UUID,
		allowedChannels []string, externalContentLevel *string,
		expectedVersion int64) (updated bool, newVersion int64, updatedAt time.Time, err error)
}
