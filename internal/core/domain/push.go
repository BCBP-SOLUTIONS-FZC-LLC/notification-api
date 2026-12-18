package domain

import (
	"time"

	"github.com/google/uuid"
)

// PushDevice is a row from push_devices (LLD §4.3.3).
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

// UpsertResult is returned by the push device Register operation (U-7).
type UpsertResult struct {
	ID       uuid.UUID
	Inserted bool // true = new row; false = updated existing (for 201 vs 200 response)
}
