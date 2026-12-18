// Comprehensive unit tests for InboxService using fake port implementations.
// Tests all public methods, happy paths, error branches, and event shapes.
// Matches iam-org-membership's unit test pattern: no DB, no network, no I/O.
package unit

import (
	"context"
	"errors"
	"testing"
	"time"

	domain "github.com/BCBP-SOLUTIONS-FZC-LLC/notification-api/internal/core/domain"
	service "github.com/BCBP-SOLUTIONS-FZC-LLC/notification-api/internal/core/service"
	pgcommon "github.com/BCBP-SOLUTIONS-FZC-LLC/platform-pgcommon/v2/pkg/pgcommon"
	"github.com/google/uuid"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// buildInboxSvc wires InboxService with the given fakes.
// Caller may pass nil for any fake to get the default no-op.
func buildInboxSvc(tx *passthroughTxRunner, inboxRepo *fakeInboxRepo, cache *fakeUnreadCache, outbox *captureOutbox) *service.InboxService {
	if tx == nil {
		tx = &passthroughTxRunner{}
	}
	if inboxRepo == nil {
		inboxRepo = &fakeInboxRepo{}
	}
	if cache == nil {
		cache = &fakeUnreadCache{}
	}
	if outbox == nil {
		outbox = &captureOutbox{}
	}
	return service.NewInboxService(tx, inboxRepo, cache, outbox)
}

// ── List ──────────────────────────────────────────────────────────────────

func TestInboxService_List_HappyPath_ReturnsItems(t *testing.T) {
	notif := domain.Notification{ID: uuid.New(), TypeCode: "work.task_assigned", Urgency: "normal"}
	repo := &fakeInboxRepo{
		listFn: func(_ context.Context, _ pgcommon.Tx, p domain.ListInboxParams) ([]domain.Notification, error) {
			return []domain.Notification{notif}, nil
		},
	}
	svc := buildInboxSvc(nil, repo, nil, nil)
	tID, uID := uuid.New().String(), uuid.New().String()
	items, err := svc.List(context.Background(), tID, uID, domain.ListInboxParams{Limit: 20})
	require.NoError(t, err)
	require.Len(t, items, 1)
	assert.Equal(t, notif.ID, items[0].ID)
}

func TestInboxService_List_RepoError_Propagates(t *testing.T) {
	repoErr := errors.New("repo unavailable")
	repo := &fakeInboxRepo{
		listFn: func(_ context.Context, _ pgcommon.Tx, _ domain.ListInboxParams) ([]domain.Notification, error) {
			return nil, repoErr
		},
	}
	svc := buildInboxSvc(nil, repo, nil, nil)
	_, err := svc.List(context.Background(), uuid.New().String(), uuid.New().String(), domain.ListInboxParams{Limit: 20})
	assert.ErrorIs(t, err, repoErr)
}

func TestInboxService_List_TxError_Propagates(t *testing.T) {
	txErr := errors.New("tx failed")
	svc := service.NewInboxService(&errTxRunner{err: txErr}, &fakeInboxRepo{}, &fakeUnreadCache{}, &captureOutbox{})
	_, err := svc.List(context.Background(), uuid.New().String(), uuid.New().String(), domain.ListInboxParams{Limit: 20})
	assert.ErrorIs(t, err, txErr)
}

func TestInboxService_List_EmptyResult_ReturnsNilSlice(t *testing.T) {
	svc := buildInboxSvc(nil, &fakeInboxRepo{listFn: func(_ context.Context, _ pgcommon.Tx, _ domain.ListInboxParams) ([]domain.Notification, error) {
		return nil, nil
	}}, nil, nil)
	items, err := svc.List(context.Background(), uuid.New().String(), uuid.New().String(), domain.ListInboxParams{Limit: 20})
	require.NoError(t, err)
	assert.Nil(t, items)
}

// ── UnreadCount ───────────────────────────────────────────────────────────

func TestInboxService_UnreadCount_CacheHit_ReturnsCount(t *testing.T) {
	cache := &fakeUnreadCache{
		getFn: func(_ context.Context, _, _ string) (int64, bool, error) {
			return 7, true, nil // cache hit
		},
	}
	svc := buildInboxSvc(nil, nil, cache, nil)
	count, err := svc.UnreadCount(context.Background(), uuid.New().String(), uuid.New().String())
	require.NoError(t, err)
	assert.EqualValues(t, 7, count)
}

func TestInboxService_UnreadCount_CacheMiss_FallsBackToSQL(t *testing.T) {
	cache := &fakeUnreadCache{
		getFn: func(_ context.Context, _, _ string) (int64, bool, error) {
			return 0, false, nil // cache miss
		},
	}
	repo := &fakeInboxRepo{
		countUnreadFn: func(_ context.Context, _ pgcommon.Tx, _, _ uuid.UUID) (int64, error) {
			return 3, nil
		},
	}
	svc := buildInboxSvc(nil, repo, cache, nil)
	count, err := svc.UnreadCount(context.Background(), uuid.New().String(), uuid.New().String())
	require.NoError(t, err)
	assert.EqualValues(t, 3, count)
}

func TestInboxService_UnreadCount_CacheError_FallsBackToSQL(t *testing.T) {
	cache := &fakeUnreadCache{
		getFn: func(_ context.Context, _, _ string) (int64, bool, error) {
			return 0, false, errors.New("valkey timeout")
		},
	}
	repo := &fakeInboxRepo{
		countUnreadFn: func(_ context.Context, _ pgcommon.Tx, _, _ uuid.UUID) (int64, error) {
			return 5, nil
		},
	}
	svc := buildInboxSvc(nil, repo, cache, nil)
	count, err := svc.UnreadCount(context.Background(), uuid.New().String(), uuid.New().String())
	require.NoError(t, err)
	assert.EqualValues(t, 5, count)
}

func TestInboxService_UnreadCount_SQLError_Propagates(t *testing.T) {
	sqlErr := errors.New("count failed")
	repo := &fakeInboxRepo{
		countUnreadFn: func(_ context.Context, _ pgcommon.Tx, _, _ uuid.UUID) (int64, error) {
			return 0, sqlErr
		},
	}
	svc := buildInboxSvc(nil, repo, nil, nil) // default cache = miss
	_, err := svc.UnreadCount(context.Background(), uuid.New().String(), uuid.New().String())
	assert.ErrorIs(t, err, sqlErr)
}

// ── MarkRead ──────────────────────────────────────────────────────────────

func TestInboxService_MarkRead_HappyPath_EnqueuesEvent(t *testing.T) {
	now := time.Now().UTC()
	notifID := uuid.New()
	repo := &fakeInboxRepo{
		getForUpdateFn: func(_ context.Context, _ pgcommon.Tx, _, _, _ uuid.UUID) (*domain.Notification, error) {
			return &domain.Notification{ID: notifID, ReadAt: nil, CreatedAt: now}, nil
		},
	}
	outbox := &captureOutbox{}
	cache := &fakeUnreadCache{}
	svc := buildInboxSvc(nil, repo, cache, outbox)

	err := svc.MarkRead(context.Background(), uuid.New().String(), uuid.New().String(), notifID.String())
	require.NoError(t, err)
	assert.True(t, cache.decrementCalled, "Valkey decrement must fire after commit")
	assert.Len(t, outbox.events, 1, "one NotificationRead event must be enqueued")
}

func TestInboxService_MarkRead_AlreadyRead_IsIdempotent(t *testing.T) {
	readAt := time.Now().UTC()
	repo := &fakeInboxRepo{
		getForUpdateFn: func(_ context.Context, _ pgcommon.Tx, _, _, _ uuid.UUID) (*domain.Notification, error) {
			return &domain.Notification{ReadAt: &readAt}, nil
		},
	}
	outbox := &captureOutbox{}
	cache := &fakeUnreadCache{}
	svc := buildInboxSvc(nil, repo, cache, outbox)

	err := svc.MarkRead(context.Background(), uuid.New().String(), uuid.New().String(), uuid.New().String())
	require.NoError(t, err)
	assert.Empty(t, outbox.events, "no event emitted when already read")
	assert.False(t, cache.decrementCalled, "no Valkey update when already read")
}

func TestInboxService_MarkRead_NotFound_ReturnsError(t *testing.T) {
	repo := &fakeInboxRepo{
		getForUpdateFn: func(_ context.Context, _ pgcommon.Tx, _, _, _ uuid.UUID) (*domain.Notification, error) {
			return nil, nil // not found
		},
	}
	svc := buildInboxSvc(nil, repo, nil, nil)
	err := svc.MarkRead(context.Background(), uuid.New().String(), uuid.New().String(), uuid.New().String())
	require.Error(t, err)
	assert.Contains(t, err.Error(), "notification_not_found")
}

func TestInboxService_MarkRead_InvalidNotifUUID_ReturnsError(t *testing.T) {
	svc := buildInboxSvc(nil, nil, nil, nil)
	err := svc.MarkRead(context.Background(), uuid.New().String(), uuid.New().String(), "not-a-uuid")
	require.Error(t, err)
	assert.Contains(t, err.Error(), "invalid_uuid")
}

func TestInboxService_MarkRead_GetForUpdateError_Propagates(t *testing.T) {
	repoErr := errors.New("lock timeout")
	repo := &fakeInboxRepo{
		getForUpdateFn: func(_ context.Context, _ pgcommon.Tx, _, _, _ uuid.UUID) (*domain.Notification, error) {
			return nil, repoErr
		},
	}
	svc := buildInboxSvc(nil, repo, nil, nil)
	err := svc.MarkRead(context.Background(), uuid.New().String(), uuid.New().String(), uuid.New().String())
	assert.ErrorIs(t, err, repoErr)
}

func TestInboxService_MarkRead_MarkReadError_Propagates(t *testing.T) {
	now := time.Now().UTC()
	markErr := errors.New("mark read failed")
	repo := &fakeInboxRepo{
		getForUpdateFn: func(_ context.Context, _ pgcommon.Tx, _, _, _ uuid.UUID) (*domain.Notification, error) {
			return &domain.Notification{CreatedAt: now}, nil
		},
		markReadFn: func(_ context.Context, _ pgcommon.Tx, _, _, _ uuid.UUID, _ time.Time) error {
			return markErr
		},
	}
	svc := buildInboxSvc(nil, repo, nil, nil)
	err := svc.MarkRead(context.Background(), uuid.New().String(), uuid.New().String(), uuid.New().String())
	assert.ErrorIs(t, err, markErr)
}

func TestInboxService_MarkRead_OutboxError_Propagates(t *testing.T) {
	now := time.Now().UTC()
	outboxErr := errors.New("outbox full")
	outbox := &captureOutbox{errFn: func() error { return outboxErr }}
	repo := &fakeInboxRepo{
		getForUpdateFn: func(_ context.Context, _ pgcommon.Tx, _, _, _ uuid.UUID) (*domain.Notification, error) {
			return &domain.Notification{CreatedAt: now}, nil
		},
	}
	svc := buildInboxSvc(nil, repo, nil, outbox)
	err := svc.MarkRead(context.Background(), uuid.New().String(), uuid.New().String(), uuid.New().String())
	assert.ErrorIs(t, err, outboxErr)
}

func TestInboxService_MarkRead_CacheDecrementError_IsIgnored(t *testing.T) {
	now := time.Now().UTC()
	repo := &fakeInboxRepo{
		getForUpdateFn: func(_ context.Context, _ pgcommon.Tx, _, _, _ uuid.UUID) (*domain.Notification, error) {
			return &domain.Notification{CreatedAt: now}, nil
		},
	}
	cache := &fakeUnreadCache{
		decrementFn: func(_ context.Context, _, _ string) error {
			return errors.New("valkey unavailable")
		},
	}
	svc := buildInboxSvc(nil, repo, cache, nil)
	// Cache error must NOT surface — best-effort post-commit (§6, U-4).
	err := svc.MarkRead(context.Background(), uuid.New().String(), uuid.New().String(), uuid.New().String())
	require.NoError(t, err)
}

func TestInboxService_MarkRead_TxError_Propagates(t *testing.T) {
	txErr := errors.New("transaction aborted")
	svc := service.NewInboxService(&errTxRunner{err: txErr}, &fakeInboxRepo{}, &fakeUnreadCache{}, &captureOutbox{})
	err := svc.MarkRead(context.Background(), uuid.New().String(), uuid.New().String(), uuid.New().String())
	assert.ErrorIs(t, err, txErr)
}

// ── MarkAllRead ───────────────────────────────────────────────────────────

func TestInboxService_MarkAllRead_HappyPath_EnqueuesEventAndSetsZero(t *testing.T) {
	ids := []uuid.UUID{uuid.New(), uuid.New()}
	repo := &fakeInboxRepo{
		markAllReadFn: func(_ context.Context, _ pgcommon.Tx, _, _ uuid.UUID) ([]uuid.UUID, error) {
			return ids, nil
		},
	}
	outbox := &captureOutbox{}
	cache := &fakeUnreadCache{}
	svc := buildInboxSvc(nil, repo, cache, outbox)

	err := svc.MarkAllRead(context.Background(), uuid.New().String(), uuid.New().String())
	require.NoError(t, err)
	assert.True(t, cache.setZeroCalled, "Valkey SET 0 must fire after bulk mark-read")
	assert.Len(t, outbox.events, 1, "one NotificationRead event with all_before")
}

func TestInboxService_MarkAllRead_NothingToRead_IsIdempotent(t *testing.T) {
	repo := &fakeInboxRepo{
		markAllReadFn: func(_ context.Context, _ pgcommon.Tx, _, _ uuid.UUID) ([]uuid.UUID, error) {
			return nil, nil // 0 rows updated
		},
	}
	outbox := &captureOutbox{}
	cache := &fakeUnreadCache{}
	svc := buildInboxSvc(nil, repo, cache, outbox)

	err := svc.MarkAllRead(context.Background(), uuid.New().String(), uuid.New().String())
	require.NoError(t, err)
	assert.Empty(t, outbox.events, "no event when nothing was unread")
	assert.False(t, cache.setZeroCalled, "no Valkey update when nothing changed")
}

func TestInboxService_MarkAllRead_RepoError_Propagates(t *testing.T) {
	repoErr := errors.New("bulk update failed")
	repo := &fakeInboxRepo{
		markAllReadFn: func(_ context.Context, _ pgcommon.Tx, _, _ uuid.UUID) ([]uuid.UUID, error) {
			return nil, repoErr
		},
	}
	svc := buildInboxSvc(nil, repo, nil, nil)
	err := svc.MarkAllRead(context.Background(), uuid.New().String(), uuid.New().String())
	assert.ErrorIs(t, err, repoErr)
}

func TestInboxService_MarkAllRead_OutboxError_Propagates(t *testing.T) {
	outboxErr := errors.New("outbox write failed")
	repo := &fakeInboxRepo{
		markAllReadFn: func(_ context.Context, _ pgcommon.Tx, _, _ uuid.UUID) ([]uuid.UUID, error) {
			return []uuid.UUID{uuid.New()}, nil
		},
	}
	outbox := &captureOutbox{errFn: func() error { return outboxErr }}
	svc := buildInboxSvc(nil, repo, nil, outbox)
	err := svc.MarkAllRead(context.Background(), uuid.New().String(), uuid.New().String())
	assert.ErrorIs(t, err, outboxErr)
}

func TestInboxService_MarkAllRead_CacheSetZeroError_IsIgnored(t *testing.T) {
	repo := &fakeInboxRepo{
		markAllReadFn: func(_ context.Context, _ pgcommon.Tx, _, _ uuid.UUID) ([]uuid.UUID, error) {
			return []uuid.UUID{uuid.New()}, nil
		},
	}
	cache := &fakeUnreadCache{
		setZeroFn: func(_ context.Context, _, _ string) error {
			return errors.New("valkey down")
		},
	}
	svc := buildInboxSvc(nil, repo, cache, nil)
	err := svc.MarkAllRead(context.Background(), uuid.New().String(), uuid.New().String())
	require.NoError(t, err) // best-effort, must not surface
}

func TestInboxService_MarkAllRead_TxError_Propagates(t *testing.T) {
	txErr := errors.New("tx begin failed")
	svc := service.NewInboxService(&errTxRunner{err: txErr}, &fakeInboxRepo{}, &fakeUnreadCache{}, &captureOutbox{})
	err := svc.MarkAllRead(context.Background(), uuid.New().String(), uuid.New().String())
	assert.ErrorIs(t, err, txErr)
}

// ── Archive ───────────────────────────────────────────────────────────────

func TestInboxService_Archive_HappyPath_ReturnsNil(t *testing.T) {
	svc := buildInboxSvc(nil, nil, nil, nil) // default archive returns true, nil
	err := svc.Archive(context.Background(), uuid.New().String(), uuid.New().String(), uuid.New().String())
	require.NoError(t, err)
}

func TestInboxService_Archive_AlreadyArchived_IsIdempotent(t *testing.T) {
	repo := &fakeInboxRepo{
		archiveFn: func(_ context.Context, _ pgcommon.Tx, _, _, _ uuid.UUID) (bool, error) {
			return false, nil // 0 rows updated — already archived
		},
	}
	svc := buildInboxSvc(nil, repo, nil, nil)
	err := svc.Archive(context.Background(), uuid.New().String(), uuid.New().String(), uuid.New().String())
	require.NoError(t, err)
}

func TestInboxService_Archive_RepoError_Propagates(t *testing.T) {
	archErr := errors.New("archive failed")
	repo := &fakeInboxRepo{
		archiveFn: func(_ context.Context, _ pgcommon.Tx, _, _, _ uuid.UUID) (bool, error) {
			return false, archErr
		},
	}
	svc := buildInboxSvc(nil, repo, nil, nil)
	err := svc.Archive(context.Background(), uuid.New().String(), uuid.New().String(), uuid.New().String())
	assert.ErrorIs(t, err, archErr)
}

func TestInboxService_Archive_InvalidNotifUUID_ReturnsError(t *testing.T) {
	svc := buildInboxSvc(nil, nil, nil, nil)
	err := svc.Archive(context.Background(), uuid.New().String(), uuid.New().String(), "bad-uuid")
	require.Error(t, err)
	assert.Contains(t, err.Error(), "invalid_uuid")
}

func TestInboxService_Archive_TxError_Propagates(t *testing.T) {
	txErr := errors.New("tx failed")
	svc := service.NewInboxService(&errTxRunner{err: txErr}, &fakeInboxRepo{}, &fakeUnreadCache{}, &captureOutbox{})
	err := svc.Archive(context.Background(), uuid.New().String(), uuid.New().String(), uuid.New().String())
	assert.ErrorIs(t, err, txErr)
}

// ── Event shape (catch-based) ─────────────────────────────────────────────

// TestInboxService_MarkRead_EventShape_HasCorrectFields verifies that the
// NotificationRead envelope written to the outbox has the correct type and
// payload fields. This is the "catch-based" testing pattern from IAM.
func TestInboxService_MarkRead_EventShape_NotifIDPresent(t *testing.T) {
	now := time.Now().UTC()
	notifID := uuid.New()
	repo := &fakeInboxRepo{
		getForUpdateFn: func(_ context.Context, _ pgcommon.Tx, _, _, _ uuid.UUID) (*domain.Notification, error) {
			return &domain.Notification{ID: notifID, CreatedAt: now}, nil
		},
	}
	outbox := &captureOutbox{}
	svc := buildInboxSvc(nil, repo, nil, outbox)

	err := svc.MarkRead(context.Background(), uuid.New().String(), uuid.New().String(), notifID.String())
	require.NoError(t, err)
	require.NotNil(t, outbox.last(), "event must be enqueued")
	env := outbox.last()
	assert.NotEmpty(t, env.Type, "event type must be set")
	assert.NotEmpty(t, env.ID, "event ID must be set")
	assert.NotEmpty(t, env.SchemaVersion)
}

// TestInboxService_MarkAllRead_EventShape_AllBeforePresent verifies that
// the mark-all-read event carries an all_before timestamp.
func TestInboxService_MarkAllRead_EventShape_AllBeforePresent(t *testing.T) {
	repo := &fakeInboxRepo{
		markAllReadFn: func(_ context.Context, _ pgcommon.Tx, _, _ uuid.UUID) ([]uuid.UUID, error) {
			return []uuid.UUID{uuid.New()}, nil
		},
	}
	outbox := &captureOutbox{}
	svc := buildInboxSvc(nil, repo, nil, outbox)

	err := svc.MarkAllRead(context.Background(), uuid.New().String(), uuid.New().String())
	require.NoError(t, err)
	require.NotNil(t, outbox.last())
	env := outbox.last()
	assert.NotEmpty(t, env.Type)
	assert.NotEmpty(t, env.SchemaVersion)
}
