package domain

import (
	"time"

	"github.com/google/uuid"
)

// ChatIntegration is a row from chat_integrations (LLD §4.3.4).
type ChatIntegration struct {
	ID                uuid.UUID
	TenantID          uuid.UUID
	Provider          string // "slack" or "teams"
	ExternalTenantID  string
	SecretPath        *string
	DefaultChannelRef *string
	State             string // "active", "revoked", "error"
	InstalledBy       uuid.UUID
	InstalledAt       time.Time
	RevokedAt         *time.Time
}

// ChatUserLink is a row from chat_user_links (LLD §4.3.5).
type ChatUserLink struct {
	ID              uuid.UUID
	TenantID        uuid.UUID
	UserID          uuid.UUID
	IntegrationID   uuid.UUID
	ExternalUserID  string
	ConversationRef []byte // raw JSONB — Bot Framework ConversationReference for Teams
	Status          string // "matched","confirmed","unlinked","unavailable"
	UpdatedAt       time.Time
}
