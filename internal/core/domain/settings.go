package domain

import (
	"time"

	"github.com/google/uuid"
)

// TenantNotificationSettings mirrors the tenant_notification_settings row (LLD §4.3.6).
type TenantNotificationSettings struct {
	TenantID             uuid.UUID
	AllowedChannels      []string
	ExternalContentLevel *string // nil = follow residency_mode (TS-2)
	RecordVersion        int64
	UpdatedBy            *uuid.UUID
	UpdatedAt            time.Time
}

// DefaultAllowedChannels are the channels enabled for a new tenant that has
// never changed its settings (D-78). The in_app channel is always required (chk_in_app_required).
var DefaultAllowedChannels = []string{"email", "in_app", "push", "slack", "teams"}
