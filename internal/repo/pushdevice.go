package repo

import (
	"context"
	"time"

	pgcommon "github.com/BCBP-SOLUTIONS-FZC-LLC/platform-pgcommon/v2/pkg/pgcommon"
	"github.com/google/uuid"
)

// PushDevice is a row from the push_devices table.
type PushDevice struct {
	ID            uuid.UUID
	TenantID      uuid.UUID
	UserID        uuid.UUID
	Platform      string
	FCMToken      string
	DeviceLabel   *string
	AppVersion    *string
	LastSuccessAt *time.Time
	DeactivatedAt *time.Time
	CreatedAt     time.Time
}

// PushDeviceRepo handles database operations for the push_devices table.
type PushDeviceRepo struct{}

// UpsertResult is returned by Register.
type UpsertResult struct {
	ID       uuid.UUID
	Inserted bool // true = new row; false = updated existing
}

// Register upserts a push device token.
// If the same active fcm_token already exists (even for another user),
// it transfers ownership to the current (tenantID, userID).
// Returns whether the row was newly created.
func (r *PushDeviceRepo) Register(
	ctx context.Context, tx pgcommon.Tx,
	tenantID, userID uuid.UUID,
	platform, fcmToken string,
	appVersion, deviceLabel *string,
) (UpsertResult, error) {
	const sql = `
INSERT INTO push_devices (id, tenant_id, user_id, platform, fcm_token, device_label, app_version)
VALUES ($1, $2, $3, $4, $5, $6, $7)
ON CONFLICT (fcm_token) WHERE deactivated_at IS NULL
DO UPDATE SET
    tenant_id      = EXCLUDED.tenant_id,
    user_id        = EXCLUDED.user_id,
    platform       = EXCLUDED.platform,
    device_label   = EXCLUDED.device_label,
    app_version    = EXCLUDED.app_version,
    deactivated_at = NULL
RETURNING id, (xmax = 0) AS inserted
`
	newID := uuid.New()
	var res UpsertResult
	err := tx.QueryRow(ctx, sql,
		newID, tenantID, userID, platform, fcmToken, deviceLabel, appVersion,
	).Scan(&res.ID, &res.Inserted)
	return res, err
}

// Deactivate soft-deletes a push device (idempotent).
// Only deactivates rows owned by the given user.
func (r *PushDeviceRepo) Deactivate(ctx context.Context, tx pgcommon.Tx, tenantID, userID, deviceID uuid.UUID) error {
	const sql = `
UPDATE push_devices
SET    deactivated_at = now()
WHERE  id             = $1
  AND  tenant_id      = $2
  AND  user_id        = $3
  AND  deactivated_at IS NULL
`
	_, err := tx.Exec(ctx, sql, deviceID, tenantID, userID)
	return err
}

// ListActive returns all active push devices for a user.
// Used by U-9 channel status.
func (r *PushDeviceRepo) ListActive(ctx context.Context, tx pgcommon.Tx, tenantID, userID uuid.UUID) ([]PushDevice, error) {
	const sql = `
SELECT id, tenant_id, user_id, platform, fcm_token, device_label, app_version,
       last_success_at, deactivated_at, created_at
FROM   push_devices
WHERE  tenant_id      = $1
  AND  user_id        = $2
  AND  deactivated_at IS NULL
`
	rows, err := tx.Query(ctx, sql, tenantID, userID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var devices []PushDevice
	for rows.Next() {
		var d PushDevice
		if err := rows.Scan(
			&d.ID, &d.TenantID, &d.UserID, &d.Platform, &d.FCMToken,
			&d.DeviceLabel, &d.AppVersion, &d.LastSuccessAt,
			&d.DeactivatedAt, &d.CreatedAt,
		); err != nil {
			return nil, err
		}
		devices = append(devices, d)
	}
	return devices, rows.Err()
}
