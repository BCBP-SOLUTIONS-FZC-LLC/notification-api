package domain

import "github.com/google/uuid"

// SystemSendRequest is the validated payload for the I-1 system-send route.
// At MVP only type_code = "tenant.integration_broken" is accepted (system_send:true in catalog).
type SystemSendRequest struct {
	TypeCode   string
	TenantID   uuid.UUID
	Recipients []uuid.UUID
	Data       map[string]any
}
