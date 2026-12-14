// Package domain holds the notification-api's view types — projections of the
// notification schema used across the service, adapter and handler layers.
// These types are owned by this service (not notification-common) because they
// represent API-layer concerns: pagination cursors, partial row projections, and
// insert parameter structs that notification-common does not export.
package domain

import (
	"encoding/base64"
	"encoding/json"
	"fmt"
	"time"

	"github.com/google/uuid"
)

// Notification is the API-layer projection of a notifications table row (LLD §4.3.1).
// It carries only the fields the inbox handler and service need; full domain
// fields (source_event_id, collapse_key, subject_ref) stay in notification-common.
type Notification struct {
	ID            uuid.UUID
	TypeCode      string
	Urgency       string
	Title         string
	Body          string
	DeepLink      string
	CollapseCount int
	CreatedAt     time.Time
	ReadAt        *time.Time
	ArchivedAt    *time.Time
}

// InboxCursor is an opaque, base64url-encoded keyset pagination cursor.
type InboxCursor struct {
	CreatedAt time.Time `json:"ca"`
	ID        uuid.UUID `json:"id"`
}

// EncodeCursor base64url-encodes the cursor for the API response.
func EncodeCursor(createdAt time.Time, id uuid.UUID) string {
	raw, _ := json.Marshal(InboxCursor{CreatedAt: createdAt, ID: id})
	return base64.RawURLEncoding.EncodeToString(raw)
}

// DecodeCursor decodes a cursor from the query string.
func DecodeCursor(s string) (InboxCursor, error) {
	raw, err := base64.RawURLEncoding.DecodeString(s)
	if err != nil {
		return InboxCursor{}, fmt.Errorf("invalid_cursor")
	}
	var c InboxCursor
	if err := json.Unmarshal(raw, &c); err != nil {
		return InboxCursor{}, fmt.Errorf("invalid_cursor")
	}
	return c, nil
}

// ListInboxParams are the query parameters for the inbox list (U-1).
type ListInboxParams struct {
	TenantID   uuid.UUID
	UserID     uuid.UUID
	UnreadOnly bool
	Category   string       // empty = no filter; otherwise prefix like "work"
	Cursor     *InboxCursor // nil = first page
	Limit      int          // 1-100, default 20
}

// InsertParams holds the fields for a new notifications row written by the
// system-send path (I-1). notification-common/pkg/ids derives the ID.
type InsertParams struct {
	ID            uuid.UUID
	TenantID      uuid.UUID
	UserID        uuid.UUID
	TypeCode      string
	SourceEventID uuid.UUID
	CollapseKey   string
	Title         string
	Body          string
	DeepLink      string
	CreatedAt     time.Time
}
