package service

import (
	"context"
	"fmt"
	"time"

	"github.com/BCBP-SOLUTIONS-FZC-LLC/notification-api/internal/adapter/outbound/metrics"
	"github.com/BCBP-SOLUTIONS-FZC-LLC/notification-api/internal/adapter/outbound/postgres"
	"github.com/BCBP-SOLUTIONS-FZC-LLC/notification-api/internal/adapter/outbound/valkey"
	domain "github.com/BCBP-SOLUTIONS-FZC-LLC/notification-api/internal/core/domain"
	notifevents "github.com/BCBP-SOLUTIONS-FZC-LLC/notification-common/pkg/notifevents"
	pgcomdomain "github.com/BCBP-SOLUTIONS-FZC-LLC/platform-pgcommon/v2/pkg/domain"
	pgcommon "github.com/BCBP-SOLUTIONS-FZC-LLC/platform-pgcommon/v2/pkg/pgcommon"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
)

// InboxService handles the business logic for inbox operations.
// Mark-read and mark-all-read combine a DB mutation, an outbox write (via
// notifevents constructors + OutboxRepo), and a Valkey update in the correct
// order per LLD §8.1.
type InboxService struct {
	pool       *pgcommon.Pool
	inboxRepo  *repo.InboxRepo
	outboxRepo *repo.OutboxRepo
	unread     valkey.UnreadStore
}

// NewInboxService wires up an InboxService.
func NewInboxService(pool *pgcommon.Pool, unread valkey.UnreadStore, outboxRepo *repo.OutboxRepo) *InboxService {
	return &InboxService{
		pool:       pool,
		inboxRepo:  &repo.InboxRepo{},
		outboxRepo: outboxRepo,
		unread:     unread,
	}
}

// List returns a paginated inbox list. It runs inside a short transaction so
// that RLS (app.tenant_id GUC) is enforced even on reads.
func (s *InboxService) List(ctx context.Context, tenantID, userID string, p domain.ListInboxParams) ([]domain.Notification, error) {
	var items []domain.Notification
	tID, _ := uuid.Parse(tenantID)
	uID, _ := uuid.Parse(userID)
	gucCtx := pgcommon.WithGUCSet(ctx, pgcomdomain.GUCSet{TenantID: tID.String(), UserID: uID.String()})
	err := pgcommon.RunInTx(gucCtx, s.pool, pgx.TxOptions{}, func(ctx context.Context, tx pgx.Tx) error {
		var err error
		items, err = s.inboxRepo.List(ctx, tx, p)
		return err
	})
	return items, err
}

// UnreadCount returns the unread badge count.
// Primary path: Valkey. Fallback: SQL (count not written back to Valkey — drift corrected by job).
func (s *InboxService) UnreadCount(ctx context.Context, tenantID, userID string) (int64, error) {
	metrics.UnreadCacheLookups.Inc()
	count, ok, err := s.unread.Get(ctx, tenantID, userID)
	if err == nil && ok {
		metrics.UnreadCacheHits.Inc()
		return count, nil
	}
	// Valkey miss or error — fall back to SQL.
	tID, _ := uuid.Parse(tenantID)
	uID, _ := uuid.Parse(userID)
	gucCtx := pgcommon.WithGUCSet(ctx, pgcomdomain.GUCSet{TenantID: tID.String(), UserID: uID.String()})
	var sqlCount int64
	txErr := pgcommon.RunInTx(gucCtx, s.pool, pgx.TxOptions{}, func(ctx context.Context, tx pgx.Tx) error {
		var e error
		sqlCount, e = s.inboxRepo.CountUnread(ctx, tx, tID, uID)
		return e
	})
	return sqlCount, txErr
}

// MarkRead marks one notification as read.
// In one transaction: DB update + NotificationRead outbox event.
// After commit: Valkey floor-decrement (best-effort).
//
// §7.3  Envelope: source="notification-svc", payload={tenant_id, user_id, notification_ids, all_before=nil}
// §7.4  EVT-1: outbox write is inside the same RunInTx as the DB mutation.
func (s *InboxService) MarkRead(ctx context.Context, tenantID, userID, notifID string) error {
	tID, err := uuid.Parse(tenantID)
	if err != nil {
		return fmt.Errorf("invalid_uuid")
	}
	uID, err := uuid.Parse(userID)
	if err != nil {
		return fmt.Errorf("invalid_uuid")
	}
	nID, err := uuid.Parse(notifID)
	if err != nil {
		return fmt.Errorf("invalid_uuid")
	}

	var alreadyRead bool

	gucCtx := pgcommon.WithGUCSet(ctx, pgcomdomain.GUCSet{TenantID: tID.String(), UserID: uID.String()})
	err = pgcommon.RunInTx(gucCtx, s.pool, pgx.TxOptions{}, func(ctx context.Context, tx pgx.Tx) error {
		notif, err := s.inboxRepo.GetForUpdate(ctx, tx, tID, uID, nID)
		if err != nil {
			return err
		}
		if notif == nil {
			return fmt.Errorf("notification_not_found")
		}
		if notif.ReadAt != nil {
			alreadyRead = true
			return nil
		}

		if err := s.inboxRepo.MarkRead(ctx, tx, tID, uID, nID, notif.CreatedAt); err != nil {
			return err
		}

		// Build NotificationRead envelope and enqueue it in the same transaction (EVT-1).
		env, err := notifevents.NewNotificationRead(tID, uID, []uuid.UUID{nID}, nil)
		if err != nil {
			return err
		}
		return s.outboxRepo.EnqueueEvent(ctx, tx, env)
	})
	if err != nil {
		return err
	}
	if alreadyRead {
		return nil
	}

	// Best-effort Valkey decrement after the transaction commits.
	if vErr := s.unread.Decrement(ctx, tenantID, userID); vErr != nil {
		_ = vErr // drift corrected by unread-reconcile job
	}
	return nil
}

// MarkAllRead marks every unread notification as read for the user.
// In one transaction: bulk UPDATE + NotificationRead outbox event with all_before.
// After commit: Valkey SET 0 (best-effort).
//
// §7.4  EVT-3: NotificationRead with all_before is published only once per call.
func (s *InboxService) MarkAllRead(ctx context.Context, tenantID, userID string) error {
	tID, _ := uuid.Parse(tenantID)
	uID, _ := uuid.Parse(userID)
	now := time.Now().UTC()

	var updated bool

	gucCtx := pgcommon.WithGUCSet(ctx, pgcomdomain.GUCSet{TenantID: tID.String(), UserID: uID.String()})
	err := pgcommon.RunInTx(gucCtx, s.pool, pgx.TxOptions{}, func(ctx context.Context, tx pgx.Tx) error {
		ids, err := s.inboxRepo.MarkAllRead(ctx, tx, tID, uID)
		if err != nil {
			return err
		}
		if len(ids) == 0 {
			return nil // already all-read; idempotent
		}
		updated = true

		// all_before tells the Workflow Stream Gateway to clear unread badges
		// before this timestamp across all browser tabs and devices (EVT-3).
		env, err := notifevents.NewNotificationRead(tID, uID, nil, &now)
		if err != nil {
			return err
		}
		return s.outboxRepo.EnqueueEvent(ctx, tx, env)
	})
	if err != nil {
		return err
	}
	if updated {
		if vErr := s.unread.SetZero(ctx, tenantID, userID); vErr != nil {
			_ = vErr
		}
	}
	return nil
}

// Archive sets archived_at on one notification.
func (s *InboxService) Archive(ctx context.Context, tenantID, userID, notifID string) error {
	tID, _ := uuid.Parse(tenantID)
	uID, _ := uuid.Parse(userID)
	nID, err := uuid.Parse(notifID)
	if err != nil {
		return fmt.Errorf("invalid_uuid")
	}

	gucCtx := pgcommon.WithGUCSet(ctx, pgcomdomain.GUCSet{TenantID: tID.String(), UserID: uID.String()})
	return pgcommon.RunInTx(gucCtx, s.pool, pgx.TxOptions{}, func(ctx context.Context, tx pgx.Tx) error {
		_, err := s.inboxRepo.Archive(ctx, tx, tID, uID, nID)
		return err
	})
}
