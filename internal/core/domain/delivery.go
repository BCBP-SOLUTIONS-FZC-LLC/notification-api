package domain

import (
	"time"

	"github.com/google/uuid"
)

// Delivery is a row from notification_deliveries needed for the O-2 resend path (LLD §4.3.2).
// Only the fields the operator handler reads are projected here.
type Delivery struct {
	ID                    uuid.UUID
	TenantID              uuid.UUID
	NotificationID        uuid.UUID
	NotificationCreatedAt time.Time // partition key — required in all UPDATE WHERE clauses (DL-3)
	Channel               string
	TargetRef             string
	Status                string // "pending","held","sent","delivered","failed","suppressed","cancelled"
}
