package repo

import (
	"context"
	"time"

	domain "github.com/BCBP-SOLUTIONS-FZC-LLC/notification-api/internal/core/domain"
	pgcommon "github.com/BCBP-SOLUTIONS-FZC-LLC/platform-pgcommon/v2/pkg/pgcommon"
	"github.com/google/uuid"
)

// InboxRepo handles database operations for the notifications inbox.
type InboxRepo struct{}

// List returns up to Limit+1 notifications so the caller can detect the next page.
// The notifications table is partitioned by created_at; the query always
// includes (tenant_id, user_id) to use idx_notif_inbox.
func (r *InboxRepo) List(ctx context.Context, tx pgcommon.Tx, p domain.ListInboxParams) ([]domain.Notification, error) {
	const baseSQL = `
SELECT id, type_code, urgency, title, body, deep_link, collapse_count,
       created_at, read_at, archived_at
FROM   notifications
WHERE  tenant_id    = $1
  AND  user_id      = $2
  AND  archived_at IS NULL
  AND  ($3::boolean = false OR read_at IS NULL)
  AND  ($4::text   = '' OR type_code LIKE $4 || '.%')
  AND  ($5::timestamptz IS NULL OR (created_at, id) < ($5, $6::uuid))
ORDER BY created_at DESC, id DESC
LIMIT  $7
`
	var cursorAt *time.Time
	var cursorID *uuid.UUID
	if p.Cursor != nil {
		cursorAt = &p.Cursor.CreatedAt
		cursorID = &p.Cursor.ID
	}

	rows, err := tx.Query(ctx, baseSQL,
		p.TenantID,
		p.UserID,
		p.UnreadOnly,
		p.Category,
		cursorAt,
		cursorID,
		p.Limit+1,
	)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var items []domain.Notification
	for rows.Next() {
		var n domain.Notification
		if err := rows.Scan(
			&n.ID, &n.TypeCode, &n.Urgency, &n.Title, &n.Body, &n.DeepLink,
			&n.CollapseCount, &n.CreatedAt, &n.ReadAt, &n.ArchivedAt,
		); err != nil {
			return nil, err
		}
		items = append(items, n)
	}
	return items, rows.Err()
}

// GetForUpdate loads a notification for update (to mark read).
// Returns nil, nil if not found.
func (r *InboxRepo) GetForUpdate(ctx context.Context, tx pgcommon.Tx, tenantID, userID, notifID uuid.UUID) (*domain.Notification, error) {
	const sql = `
SELECT id, read_at, created_at
FROM   notifications
WHERE  tenant_id = $1 AND user_id = $2 AND id = $3
FOR UPDATE
`
	var n domain.Notification
	err := tx.QueryRow(ctx, sql, tenantID, userID, notifID).Scan(&n.ID, &n.ReadAt, &n.CreatedAt)
	if err == pgcommon.ErrNoRows {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return &n, nil
}

// MarkRead sets read_at on one notification row.
// createdAt is the partition key; it must equal the row's created_at.
func (r *InboxRepo) MarkRead(ctx context.Context, tx pgcommon.Tx, tenantID, userID, notifID uuid.UUID, createdAt time.Time) error {
	const sql = `
UPDATE notifications
SET    read_at    = now()
WHERE  id         = $1
  AND  created_at = $2
  AND  tenant_id  = $3
  AND  user_id    = $4
`
	_, err := tx.Exec(ctx, sql, notifID, createdAt, tenantID, userID)
	return err
}

// MarkAllRead sets read_at on all unread rows and returns their IDs.
func (r *InboxRepo) MarkAllRead(ctx context.Context, tx pgcommon.Tx, tenantID, userID uuid.UUID) ([]uuid.UUID, error) {
	const sql = `
UPDATE notifications
SET    read_at = now()
WHERE  tenant_id = $1 AND user_id = $2 AND read_at IS NULL
RETURNING id
`
	rows, err := tx.Query(ctx, sql, tenantID, userID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var ids []uuid.UUID
	for rows.Next() {
		var id uuid.UUID
		if err := rows.Scan(&id); err != nil {
			return nil, err
		}
		ids = append(ids, id)
	}
	return ids, rows.Err()
}

// Archive sets archived_at on one notification row (idempotent).
// Returns true if the row was actually updated.
func (r *InboxRepo) Archive(ctx context.Context, tx pgcommon.Tx, tenantID, userID, notifID uuid.UUID) (bool, error) {
	const sql = `
UPDATE notifications
SET    archived_at = now()
WHERE  id          = $1
  AND  tenant_id   = $2
  AND  user_id     = $3
  AND  archived_at IS NULL
`
	tag, err := tx.Exec(ctx, sql, notifID, tenantID, userID)
	if err != nil {
		return false, err
	}
	return tag.RowsAffected() > 0, nil
}

// CountUnread is the SQL fallback used when Valkey is unavailable.
// Uses idx_notif_unread(tenant_id, user_id) WHERE read_at IS NULL.
func (r *InboxRepo) CountUnread(ctx context.Context, tx pgcommon.Tx, tenantID, userID uuid.UUID) (int64, error) {
	const sql = `
SELECT COUNT(*)
FROM   notifications
WHERE  tenant_id = $1 AND user_id = $2 AND read_at IS NULL
`
	var count int64
	err := tx.QueryRow(ctx, sql, tenantID, userID).Scan(&count)
	return count, err
}

// InsertIfNew writes one notifications row for a system-send recipient (I-1).
// Returns true if the row was actually inserted; false on ON CONFLICT DO NOTHING.
func (r *InboxRepo) InsertIfNew(ctx context.Context, tx pgcommon.Tx, p domain.InsertParams) (bool, error) {
	const sql = `
INSERT INTO notifications
    (id, tenant_id, user_id, type_code, urgency, source_event_id,
     collapse_key, title, body, deep_link, subject_ref, created_at)
VALUES ($1,$2,$3,$4,'normal',$5,$6,$7,$8,$9,'{}',$10)
ON CONFLICT (source_event_id, user_id, type_code, created_at) DO NOTHING
RETURNING id
`
	var scanID uuid.UUID
	err := tx.QueryRow(ctx, sql,
		p.ID, p.TenantID, p.UserID, p.TypeCode, p.SourceEventID,
		p.CollapseKey, p.Title, p.Body, p.DeepLink, p.CreatedAt,
	).Scan(&scanID)
	if err == pgcommon.ErrNoRows {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	return true, nil
}
