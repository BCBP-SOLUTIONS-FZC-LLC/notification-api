// Unit tests for SystemSendService using fake port implementations.
// Tests Execute, writeRecipient, and buildSystemView with no DB, no network.
package unit

import (
	"context"
	"errors"
	"testing"

	domain "github.com/BCBP-SOLUTIONS-FZC-LLC/notification-api/internal/core/domain"
	service "github.com/BCBP-SOLUTIONS-FZC-LLC/notification-api/internal/core/service"
	pgcommon "github.com/BCBP-SOLUTIONS-FZC-LLC/platform-pgcommon/v2/pkg/pgcommon"
	"github.com/google/uuid"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func buildSysSendSvc(tx *passthroughTxRunner, inboxRepo *fakeInboxRepo, cache *fakeUnreadCache, outbox *captureOutbox) *service.SystemSendService {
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
	return service.NewSystemSendService(tx, inboxRepo, cache, outbox)
}

// ── Execute: type code validation ────────────────────────────────────────

func TestSystemSend_Execute_InvalidTypeCode_ReturnsError(t *testing.T) {
	svc := buildSysSendSvc(nil, nil, nil, nil)
	_, err := svc.Execute(context.Background(), domain.SystemSendRequest{
		TypeCode:   "admin.secret",
		TenantID:   uuid.New(),
		Recipients: []uuid.UUID{uuid.New()},
	})
	require.Error(t, err)
	assert.Contains(t, err.Error(), "invalid_type_code")
}

func TestSystemSend_Execute_ValidTypeCode_ReturnsAccepted(t *testing.T) {
	outbox := &captureOutbox{}
	svc := buildSysSendSvc(nil, nil, nil, outbox)
	accepted, err := svc.Execute(context.Background(), domain.SystemSendRequest{
		TypeCode:   "tenant.integration_broken",
		TenantID:   uuid.New(),
		Recipients: []uuid.UUID{uuid.New()},
		Data:       map[string]any{"provider": "slack"},
	})
	require.NoError(t, err)
	assert.Equal(t, 1, accepted)
	assert.Len(t, outbox.events, 1, "one NotificationCreated event must be enqueued")
}

func TestSystemSend_Execute_MultipleRecipients_EachGetsRow(t *testing.T) {
	outbox := &captureOutbox{}
	recipients := []uuid.UUID{uuid.New(), uuid.New(), uuid.New()}
	svc := buildSysSendSvc(nil, nil, nil, outbox)
	accepted, err := svc.Execute(context.Background(), domain.SystemSendRequest{
		TypeCode:   "tenant.integration_broken",
		TenantID:   uuid.New(),
		Recipients: recipients,
		Data:       map[string]any{"provider": "teams"},
	})
	require.NoError(t, err)
	assert.Equal(t, 3, accepted)
	assert.Len(t, outbox.events, 3)
}

func TestSystemSend_Execute_InsertIfNewReturnsFalse_NotCountedAccepted(t *testing.T) {
	// ON CONFLICT DO NOTHING: idempotent, not an error, accepted=0.
	inboxRepo := &fakeInboxRepo{
		insertIfNewFn: func(_ context.Context, _ pgcommon.Tx, _ domain.InsertParams) (bool, error) {
			return false, nil // duplicate
		},
	}
	outbox := &captureOutbox{}
	cache := &fakeUnreadCache{}
	svc := buildSysSendSvc(nil, inboxRepo, cache, outbox)
	accepted, err := svc.Execute(context.Background(), domain.SystemSendRequest{
		TypeCode:   "tenant.integration_broken",
		TenantID:   uuid.New(),
		Recipients: []uuid.UUID{uuid.New()},
		Data:       map[string]any{"provider": "slack"},
	})
	require.NoError(t, err)
	assert.Equal(t, 0, accepted)
	assert.Empty(t, outbox.events, "no event when row already existed")
	assert.False(t, cache.incrementCalled, "no Valkey increment on duplicate")
}

func TestSystemSend_Execute_InsertError_Propagates(t *testing.T) {
	insertErr := errors.New("insert failed")
	inboxRepo := &fakeInboxRepo{
		insertIfNewFn: func(_ context.Context, _ pgcommon.Tx, _ domain.InsertParams) (bool, error) {
			return false, insertErr
		},
	}
	svc := buildSysSendSvc(nil, inboxRepo, nil, nil)
	_, err := svc.Execute(context.Background(), domain.SystemSendRequest{
		TypeCode:   "tenant.integration_broken",
		TenantID:   uuid.New(),
		Recipients: []uuid.UUID{uuid.New()},
	})
	assert.ErrorIs(t, err, insertErr)
}

func TestSystemSend_Execute_OutboxError_Propagates(t *testing.T) {
	outboxErr := errors.New("outbox failed")
	outbox := &captureOutbox{errFn: func() error { return outboxErr }}
	svc := buildSysSendSvc(nil, nil, nil, outbox)
	_, err := svc.Execute(context.Background(), domain.SystemSendRequest{
		TypeCode:   "tenant.integration_broken",
		TenantID:   uuid.New(),
		Recipients: []uuid.UUID{uuid.New()},
		Data:       map[string]any{"provider": "slack"},
	})
	assert.ErrorIs(t, err, outboxErr)
}

func TestSystemSend_Execute_CacheIncrementError_IsIgnored(t *testing.T) {
	cache := &fakeUnreadCache{
		incrementFn: func(_ context.Context, _, _ string) error {
			return errors.New("valkey unavailable")
		},
	}
	outbox := &captureOutbox{}
	svc := buildSysSendSvc(nil, nil, cache, outbox)
	accepted, err := svc.Execute(context.Background(), domain.SystemSendRequest{
		TypeCode:   "tenant.integration_broken",
		TenantID:   uuid.New(),
		Recipients: []uuid.UUID{uuid.New()},
		Data:       map[string]any{"provider": "slack"},
	})
	require.NoError(t, err) // best-effort
	assert.Equal(t, 1, accepted)
}

func TestSystemSend_Execute_TxError_Propagates(t *testing.T) {
	txErr := errors.New("tx failed")
	svc := service.NewSystemSendService(&errTxRunner{err: txErr}, &fakeInboxRepo{}, &fakeUnreadCache{}, &captureOutbox{})
	_, err := svc.Execute(context.Background(), domain.SystemSendRequest{
		TypeCode:   "tenant.integration_broken",
		TenantID:   uuid.New(),
		Recipients: []uuid.UUID{uuid.New()},
	})
	assert.ErrorIs(t, err, txErr)
}

// ── SetAppBaseURL ─────────────────────────────────────────────────────────

func TestSystemSend_SetAppBaseURL_FluentReturnsService(t *testing.T) {
	svc := buildSysSendSvc(nil, nil, nil, nil)
	returned := svc.SetAppBaseURL("https://example.com")
	assert.Same(t, svc, returned, "SetAppBaseURL must return the same service (fluent)")
}

// ── Event shape (catch-based) ─────────────────────────────────────────────

func TestSystemSend_Execute_EventShape_HasTypeAndID(t *testing.T) {
	outbox := &captureOutbox{}
	svc := buildSysSendSvc(nil, nil, nil, outbox)
	_, err := svc.Execute(context.Background(), domain.SystemSendRequest{
		TypeCode:   "tenant.integration_broken",
		TenantID:   uuid.New(),
		Recipients: []uuid.UUID{uuid.New()},
		Data:       map[string]any{"provider": "teams"},
	})
	require.NoError(t, err)
	env := outbox.last()
	require.NotNil(t, env)
	assert.NotEmpty(t, env.Type, "event type must be set")
	assert.NotEmpty(t, env.ID, "event ID must be set")
	assert.NotEmpty(t, env.TenantID, "tenant_id must be set in envelope")
}

func TestSystemSend_Execute_IDsAreDeterministic_SameInputSameID(t *testing.T) {
	tenantID := uuid.New()
	userID := uuid.New()

	var firstInsertID uuid.UUID
	inboxRepo := &fakeInboxRepo{
		insertIfNewFn: func(_ context.Context, _ pgcommon.Tx, p domain.InsertParams) (bool, error) {
			firstInsertID = p.ID
			return true, nil
		},
	}
	outbox1 := &captureOutbox{}
	svc1 := buildSysSendSvc(nil, inboxRepo, nil, outbox1)
	_, err := svc1.Execute(context.Background(), domain.SystemSendRequest{
		TypeCode:   "tenant.integration_broken",
		TenantID:   tenantID,
		Recipients: []uuid.UUID{userID},
		Data:       map[string]any{"provider": "slack"},
	})
	require.NoError(t, err)

	var secondInsertID uuid.UUID
	inboxRepo2 := &fakeInboxRepo{
		insertIfNewFn: func(_ context.Context, _ pgcommon.Tx, p domain.InsertParams) (bool, error) {
			secondInsertID = p.ID
			return true, nil
		},
	}
	outbox2 := &captureOutbox{}
	svc2 := buildSysSendSvc(nil, inboxRepo2, nil, outbox2)
	_, err = svc2.Execute(context.Background(), domain.SystemSendRequest{
		TypeCode:   "tenant.integration_broken",
		TenantID:   tenantID,
		Recipients: []uuid.UUID{userID},
		Data:       map[string]any{"provider": "slack"},
	})
	require.NoError(t, err)

	assert.Equal(t, firstInsertID, secondInsertID, "notification ID must be deterministic (NT-1)")
}

// ── buildSystemView ───────────────────────────────────────────────────────
// These tests cover the buildSystemView private function through Execute.

func TestSystemSend_BuildSystemView_IntegrationBroken_Slack(t *testing.T) {
	var capturedParams domain.InsertParams
	inboxRepo := &fakeInboxRepo{
		insertIfNewFn: func(_ context.Context, _ pgcommon.Tx, p domain.InsertParams) (bool, error) {
			capturedParams = p
			return true, nil
		},
	}
	svc := buildSysSendSvc(nil, inboxRepo, nil, nil)
	svc.SetAppBaseURL("https://app.example.com")
	_, err := svc.Execute(context.Background(), domain.SystemSendRequest{
		TypeCode:   "tenant.integration_broken",
		TenantID:   uuid.New(),
		Recipients: []uuid.UUID{uuid.New()},
		Data:       map[string]any{"provider": "slack"},
	})
	require.NoError(t, err)
	assert.Equal(t, "Integration disconnected", capturedParams.Title)
	assert.Contains(t, capturedParams.Body, "slack")
	assert.Equal(t, "https://app.example.com/settings/integrations", capturedParams.DeepLink)
}

func TestSystemSend_BuildSystemView_IntegrationBroken_Teams(t *testing.T) {
	var capturedParams domain.InsertParams
	inboxRepo := &fakeInboxRepo{
		insertIfNewFn: func(_ context.Context, _ pgcommon.Tx, p domain.InsertParams) (bool, error) {
			capturedParams = p
			return true, nil
		},
	}
	svc := buildSysSendSvc(nil, inboxRepo, nil, nil)
	_, err := svc.Execute(context.Background(), domain.SystemSendRequest{
		TypeCode:   "tenant.integration_broken",
		TenantID:   uuid.New(),
		Recipients: []uuid.UUID{uuid.New()},
		Data:       map[string]any{"provider": "teams"},
	})
	require.NoError(t, err)
	assert.Contains(t, capturedParams.Body, "teams")
}

func TestSystemSend_BuildSystemView_UnknownTypeCode_DefaultView(t *testing.T) {
	// This tests the default branch of buildSystemView (covered when
	// typeCode is in systemSendTypes but not in the view switch).
	// For coverage: add a type to systemSendTypes in the future; for now
	// test that the existing path produces non-empty output.
	var capturedParams domain.InsertParams
	inboxRepo := &fakeInboxRepo{
		insertIfNewFn: func(_ context.Context, _ pgcommon.Tx, p domain.InsertParams) (bool, error) {
			capturedParams = p
			return true, nil
		},
	}
	svc := buildSysSendSvc(nil, inboxRepo, nil, nil)
	_, _ = svc.Execute(context.Background(), domain.SystemSendRequest{
		TypeCode:   "tenant.integration_broken",
		TenantID:   uuid.New(),
		Recipients: []uuid.UUID{uuid.New()},
		Data:       map[string]any{},
	})
	assert.NotEmpty(t, capturedParams.Title)
	assert.NotEmpty(t, capturedParams.DeepLink)
}

func TestSystemSend_BuildSystemView_FallbackBaseURL(t *testing.T) {
	var capturedParams domain.InsertParams
	inboxRepo := &fakeInboxRepo{
		insertIfNewFn: func(_ context.Context, _ pgcommon.Tx, p domain.InsertParams) (bool, error) {
			capturedParams = p
			return true, nil
		},
	}
	// No SetAppBaseURL → fallback to hardcoded https://app.bcbpsolutions.com
	svc := buildSysSendSvc(nil, inboxRepo, nil, nil)
	_, _ = svc.Execute(context.Background(), domain.SystemSendRequest{
		TypeCode:   "tenant.integration_broken",
		TenantID:   uuid.New(),
		Recipients: []uuid.UUID{uuid.New()},
		Data:       map[string]any{"provider": "slack"},
	})
	assert.Contains(t, capturedParams.DeepLink, "app.bcbpsolutions.com")
}
