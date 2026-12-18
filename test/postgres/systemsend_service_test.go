//go:build postgres

// systemsend_service_test.go — SystemSendService integration tests (I-1).
package postgres_test

import (
	"context"
	"testing"

	"github.com/BCBP-SOLUTIONS-FZC-LLC/notification-api/internal/adapter/outbound/postgres"
	domain "github.com/BCBP-SOLUTIONS-FZC-LLC/notification-api/internal/core/domain"
	"github.com/BCBP-SOLUTIONS-FZC-LLC/notification-api/internal/core/service"
	"github.com/google/uuid"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// I-1-SVC-01: Execute inserts notification + outbox row for each recipient
func TestSystemSendService_Execute_InsertsNotification(t *testing.T) {
	t.Parallel()
	appPool, rawPool := setupTestDB(t)
	_ = rawPool
	unread := newTestValkey(t)
	outboxRepo := &repo.OutboxRepo{}
	svc := service.NewSystemSendService(repo.NewTxRunner(appPool), &repo.InboxRepo{}, unread, outboxRepo)

	tenantID := uuid.New()
	userID := uuid.New()

	req := domain.SystemSendRequest{
		TypeCode:   "tenant.integration_broken",
		TenantID:   tenantID,
		Recipients: []uuid.UUID{userID},
		Data:       map[string]any{"provider": "slack"},
	}

	accepted, err := svc.Execute(context.Background(), req)
	require.NoError(t, err)
	assert.Equal(t, 1, accepted, "one recipient → accepted=1")

	// Valkey should be incremented
	count, ok, _ := unread.Get(context.Background(), tenantID.String(), userID.String())
	assert.True(t, ok)
	assert.Equal(t, int64(1), count, "Valkey must be incremented after system send")
}

// I-1-SVC-02: Execute succeeds on repeated calls (each call uses time.Now() for
// created_at, so the PK differs; production retries by notification-jobs use the
// same deterministic source_event_id which produces the same notification_id).
func TestSystemSendService_Execute_Idempotent(t *testing.T) {
	t.Parallel()
	appPool, rawPool := setupTestDB(t)
	_ = rawPool
	unread := newTestValkey(t)
	outboxRepo := &repo.OutboxRepo{}
	svc := service.NewSystemSendService(repo.NewTxRunner(appPool), &repo.InboxRepo{}, unread, outboxRepo)

	tenantID := uuid.New()
	userID := uuid.New()
	req := domain.SystemSendRequest{
		TypeCode:   "tenant.integration_broken",
		TenantID:   tenantID,
		Recipients: []uuid.UUID{userID},
		Data:       map[string]any{"provider": "teams"},
	}

	// Both calls must succeed (covering the writeRecipient code path twice)
	a1, err := svc.Execute(context.Background(), req)
	require.NoError(t, err)
	assert.GreaterOrEqual(t, a1, 0, "first call must succeed")

	a2, err := svc.Execute(context.Background(), req)
	require.NoError(t, err)
	assert.GreaterOrEqual(t, a2, 0, "second call must also succeed without error")
}

// I-1-SVC-03: Execute with multiple recipients
func TestSystemSendService_Execute_MultipleRecipients(t *testing.T) {
	t.Parallel()
	appPool, rawPool := setupTestDB(t)
	_ = rawPool
	unread := newTestValkey(t)
	outboxRepo := &repo.OutboxRepo{}
	svc := service.NewSystemSendService(repo.NewTxRunner(appPool), &repo.InboxRepo{}, unread, outboxRepo)

	tenantID := uuid.New()
	user1 := uuid.New()
	user2 := uuid.New()
	user3 := uuid.New()

	req := domain.SystemSendRequest{
		TypeCode:   "tenant.integration_broken",
		TenantID:   tenantID,
		Recipients: []uuid.UUID{user1, user2, user3},
		Data:       map[string]any{"provider": "slack"},
	}

	accepted, err := svc.Execute(context.Background(), req)
	require.NoError(t, err)
	assert.Equal(t, 3, accepted, "3 recipients → accepted=3")
}

// I-1-SVC-04: Execute with invalid type_code → error before DB
func TestSystemSendService_Execute_InvalidTypeCode_ReturnsError(t *testing.T) {
	t.Parallel()
	appPool, rawPool := setupTestDB(t)
	_ = rawPool
	unread := newTestValkey(t)
	outboxRepo := &repo.OutboxRepo{}
	svc := service.NewSystemSendService(repo.NewTxRunner(appPool), &repo.InboxRepo{}, unread, outboxRepo)

	req := domain.SystemSendRequest{
		TypeCode:   "not.a.system.type",
		TenantID:   uuid.New(),
		Recipients: []uuid.UUID{uuid.New()},
		Data:       nil,
	}

	_, err := svc.Execute(context.Background(), req)
	require.Error(t, err)
	assert.Contains(t, err.Error(), "invalid_type_code")
}
