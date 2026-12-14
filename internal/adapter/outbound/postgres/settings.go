package repo

import (
	"context"
	"time"

	pgcommon "github.com/BCBP-SOLUTIONS-FZC-LLC/platform-pgcommon/v2/pkg/pgcommon"
	"github.com/google/uuid"
)

// TenantNotificationSettings mirrors the tenant_notification_settings row.
type TenantNotificationSettings struct {
	TenantID             uuid.UUID
	AllowedChannels      []string
	ExternalContentLevel *string
	RecordVersion        int64
	UpdatedBy            *uuid.UUID
	UpdatedAt            time.Time
}

// DefaultAllowedChannels are the channels enabled for a new tenant that has
// never changed its settings (D-78). The in_app channel is always required.
var DefaultAllowedChannels = []string{"email", "in_app", "push", "slack", "teams"}

// SettingsRepo handles database operations for tenant_notification_settings.
type SettingsRepo struct{}

// Get returns the tenant settings row, or the defaults when no row exists.
func (r *SettingsRepo) Get(ctx context.Context, tx pgcommon.Tx, tenantID uuid.UUID) (*TenantNotificationSettings, error) {
	const sql = `
SELECT tenant_id, allowed_channels, external_content_level,
       record_version, updated_by, updated_at
FROM   tenant_notification_settings
WHERE  tenant_id = $1
`
	var s TenantNotificationSettings
	err := tx.QueryRow(ctx, sql, tenantID).Scan(
		&s.TenantID, &s.AllowedChannels, &s.ExternalContentLevel,
		&s.RecordVersion, &s.UpdatedBy, &s.UpdatedAt,
	)
	if err == pgcommon.ErrNoRows {
		return &TenantNotificationSettings{
			TenantID:        tenantID,
			AllowedChannels: DefaultAllowedChannels,
			RecordVersion:   0,
			UpdatedAt:       time.Time{},
		}, nil
	}
	if err != nil {
		return nil, err
	}
	return &s, nil
}

// Upsert inserts or updates tenant settings with optimistic concurrency.
// Returns false when the record_version does not match (409 version_conflict).
func (r *SettingsRepo) Upsert(
	ctx context.Context, tx pgcommon.Tx,
	tenantID uuid.UUID, updatedBy uuid.UUID,
	allowedChannels []string, externalContentLevel *string,
	expectedVersion int64,
) (updated bool, newVersion int64, updatedAt time.Time, err error) {
	const sql = `
INSERT INTO tenant_notification_settings
    (tenant_id, allowed_channels, external_content_level, record_version, updated_by, updated_at)
VALUES ($1,$2,$3,1,$4,now())
ON CONFLICT (tenant_id) DO UPDATE
SET allowed_channels      = EXCLUDED.allowed_channels,
    external_content_level= EXCLUDED.external_content_level,
    record_version        = tenant_notification_settings.record_version + 1,
    updated_by            = EXCLUDED.updated_by,
    updated_at            = now()
WHERE tenant_notification_settings.record_version = $5
RETURNING record_version, updated_at
`
	err = tx.QueryRow(ctx, sql,
		tenantID, allowedChannels, externalContentLevel, updatedBy, expectedVersion,
	).Scan(&newVersion, &updatedAt)
	if err == pgcommon.ErrNoRows {
		return false, 0, time.Time{}, nil
	}
	if err != nil {
		return false, 0, time.Time{}, err
	}
	return true, newVersion, updatedAt, nil
}
