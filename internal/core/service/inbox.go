package service

import (
	"context"
	"fmt"
	"time"

	"github.com/BCBP-SOLUTIONS-FZC-LLC/notification-api/internal/adapter/outbound/metrics"
	domain "github.com/BCBP-SOLUTIONS-FZC-LLC/notification-api/internal/core/domain"
	port "github.com/BCBP-SOLUTIONS-FZC-LLC/notification-api/internal/core/port"
	notifevents "github.com/BCBP-SOLUTIONS-FZC-LLC/notification-common/pkg/notifevents"
	pgcomdomain "github.com/BCBP-SOLUTIONS-FZC-LLC/platform-pgcommon/v2/pkg/domain"
	pgcommon "github.com/BCBP-SOLUTIONS-FZC-LLC/platform-pgcommon/v2/pkg/pgcommon"
	"github.com/google/uuid"
)

// InboxService handles the business logic for inbox operations (U-1, U-3–U-6).
// Mark-read and mark-all-read combine a DB mutation, an outbox write, and a Valkey
// update atomically via port.TxRunner. Services depend only on port interfaces —
// no concrete adapter types (IAM org-membership clean architecture pattern).
type InboxService struct {
	tx         port.TxRunner
	inboxRepo  port.InboxRepository
	outboxRepo port.OutboxRepository
	unread     port.UnreadCache
}

// NewInboxService wires up an InboxService. All dependencies are port interfaces;
// concrete implementations are injected by cmd/server/wiring.go.
func NewInboxService(tx port.TxRunner, inboxRepo port.InboxRepository, unread port.UnreadCache, outboxRepo port.OutboxRepository) *InboxService {
	return &InboxService{
		tx:         tx,
		inboxRepo:  inboxRepo,
		outboxRepo: outboxRepo,
		unread:     unread,
	}
}

// List returns a paginated inbox list. Runs inside a short transaction so that
// RLS (app.tenant_id GUC) is enforced even on reads.
func (s *InboxService) List(ctx context.Context, tenantID, userID string, p domain.ListInboxParams) ([]domain.Notification, error) {
	var items []domain.Notification
	tID, _ := uuid.Parse(tenantID)
	uID, _ := uuid.Parse(userID)
	gucCtx := pgcommon.WithGUCSet(ctx, pgcomdomain.GUCSet{TenantID: tID.String(), UserID: uID.String()})
	err := s.tx.RunInTx(gucCtx, func(ctx context.Context, tx pgcommon.Tx) error {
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
	tID, _ := uuid.Parse(tenantID)
	uID, _ := uuid.Parse(userID)
	gucCtx := pgcommon.WithGUCSet(ctx, pgcomdomain.GUCSet{TenantID: tID.String(), UserID: uID.String()})
	var sqlCount int64
	txErr := s.tx.RunInTx(gucCtx, func(ctx context.Context, tx pgcommon.Tx) error {
		var e error
		sqlCount, e = s.inboxRepo.CountUnread(ctx, tx, tID, uID)
		return e
	})
	return sqlCount, txErr
}

// MarkRead marks one notification as read.
// In one transaction: DB update + NotificationRead outbox event (OB-1, EVT-1).
// After commit: Valkey floor-decrement (best-effort; drift corrected by unread-reconcile job).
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
	err = s.tx.RunInTx(gucCtx, func(ctx context.Context, tx pgcommon.Tx) error {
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
	if vErr := s.unread.Decrement(ctx, tenantID, userID); vErr != nil {
		_ = vErr
	}
	return nil
}

// MarkAllRead marks every unread notification as read for the user.
// In one transaction: bulk UPDATE + NotificationRead outbox event with all_before (OB-1).
// After commit: Valkey SET 0 (best-effort).
func (s *InboxService) MarkAllRead(ctx context.Context, tenantID, userID string) error {
	tID, _ := uuid.Parse(tenantID)
	uID, _ := uuid.Parse(userID)
	now := time.Now().UTC()

	var updated bool

	gucCtx := pgcommon.WithGUCSet(ctx, pgcomdomain.GUCSet{TenantID: tID.String(), UserID: uID.String()})
	err := s.tx.RunInTx(gucCtx, func(ctx context.Context, tx pgcommon.Tx) error {
		ids, err := s.inboxRepo.MarkAllRead(ctx, tx, tID, uID)
		if err != nil {
			return err
		}
		if len(ids) == 0 {
			return nil
		}
		updated = true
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

// Archive sets archived_at on one notification (U-6).
func (s *InboxService) Archive(ctx context.Context, tenantID, userID, notifID string) error {
	tID, _ := uuid.Parse(tenantID)
	uID, _ := uuid.Parse(userID)
	nID, err := uuid.Parse(notifID)
	if err != nil {
		return fmt.Errorf("invalid_uuid")
	}
	gucCtx := pgcommon.WithGUCSet(ctx, pgcomdomain.GUCSet{TenantID: tID.String(), UserID: uID.String()})
	return s.tx.RunInTx(gucCtx, func(ctx context.Context, tx pgcommon.Tx) error {
		_, err := s.inboxRepo.Archive(ctx, tx, tID, uID, nID)
		return err
	})
}
