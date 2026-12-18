package port

import (
	"context"
	"time"

	domain "github.com/BCBP-SOLUTIONS-FZC-LLC/notification-api/internal/core/domain"
	pgcommon "github.com/BCBP-SOLUTIONS-FZC-LLC/platform-pgcommon/v2/pkg/pgcommon"
	"github.com/google/uuid"
)

// InboxRepository owns the notifications table (LLD §4.3.1, NT-1–NT-3).
// All operations are RLS-scoped; the GUC is set before RunInTx by services.
type InboxRepository interface {
	// List returns up to p.Limit+1 notifications so the caller can detect
	// the next page. Uses idx_notif_inbox (tenant_id, user_id, created_at DESC).
	List(ctx context.Context, tx pgcommon.Tx, p domain.ListInboxParams) ([]domain.Notification, error)

	// GetForUpdate loads one notification FOR UPDATE to mark it read.
	// Returns nil, nil when not found under RLS.
	GetForUpdate(ctx context.Context, tx pgcommon.Tx, tenantID, userID, notifID uuid.UUID) (*domain.Notification, error)

	// MarkRead sets read_at on one row. createdAt is the partition key (NT-2).
	MarkRead(ctx context.Context, tx pgcommon.Tx, tenantID, userID, notifID uuid.UUID, createdAt time.Time) error

	// MarkAllRead sets read_at on all unread rows and returns their IDs (U-5).
	MarkAllRead(ctx context.Context, tx pgcommon.Tx, tenantID, userID uuid.UUID) ([]uuid.UUID, error)

	// Archive sets archived_at; idempotent — 0 rows updated is not an error (U-6).
	Archive(ctx context.Context, tx pgcommon.Tx, tenantID, userID, notifID uuid.UUID) (bool, error)

	// CountUnread is the SQL fallback for U-3 when Valkey is unavailable.
	CountUnread(ctx context.Context, tx pgcommon.Tx, tenantID, userID uuid.UUID) (int64, error)

	// InsertIfNew writes one notifications row for a system-send recipient (I-1).
	// ON CONFLICT DO NOTHING makes it idempotent across retries (NT-1).
	InsertIfNew(ctx context.Context, tx pgcommon.Tx, p domain.InsertParams) (bool, error)
}
