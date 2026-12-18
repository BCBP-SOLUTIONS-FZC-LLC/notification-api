// Package unit holds unit-level tests for notification-api following the
// iam-org-membership pattern: fake implementations of every port interface so
// service methods can be tested with no I/O, no DB, no network.
//
// Every fake:
//   - implements the port interface via a function field (nil → no-op default)
//   - has a compile-time interface check (var _ port.X = (*fakeX)(nil))
//   - defaults to returning zero values and nil errors
//
// This matches iam-org-membership/test/unit's fake pattern exactly.
package unit

import (
	"context"
	"encoding/json"
	"time"

	domain "github.com/BCBP-SOLUTIONS-FZC-LLC/notification-api/internal/core/domain"
	port "github.com/BCBP-SOLUTIONS-FZC-LLC/notification-api/internal/core/port"
	events "github.com/BCBP-SOLUTIONS-FZC-LLC/platform-events/v2/pkg/events"
	pgcommon "github.com/BCBP-SOLUTIONS-FZC-LLC/platform-pgcommon/v2/pkg/pgcommon"
	"github.com/google/uuid"
)

// ── TxRunner fakes ────────────────────────────────────────────────────────

// passthroughTxRunner calls fn directly with a nil tx. Works for unit tests
// whose repos are also faked and never touch the tx.
type passthroughTxRunner struct{}

func (p *passthroughTxRunner) RunInTx(ctx context.Context, fn func(context.Context, pgcommon.Tx) error) error {
	return fn(ctx, nil)
}

var _ port.TxRunner = (*passthroughTxRunner)(nil)

// errTxRunner always returns err without calling fn.
type errTxRunner struct{ err error }

func (r *errTxRunner) RunInTx(_ context.Context, _ func(context.Context, pgcommon.Tx) error) error {
	return r.err
}

var _ port.TxRunner = (*errTxRunner)(nil)

// captureTxRunner calls fn AND stores the passed ctx for assertion.
type captureTxRunner struct {
	capturedCtx context.Context
}

func (r *captureTxRunner) RunInTx(ctx context.Context, fn func(context.Context, pgcommon.Tx) error) error {
	r.capturedCtx = ctx
	return fn(ctx, nil)
}

var _ port.TxRunner = (*captureTxRunner)(nil)

// ── Outbox / event capture ────────────────────────────────────────────────

// captureOutbox accumulates every EnqueueEvent call.
// Use in tests to verify which events were written and their shape.
// Matches iam-org-membership's captureOutbox pattern exactly.
type captureOutbox struct {
	events []events.Envelope[json.RawMessage]
	errFn  func() error // if set, returned on every call
}

func (c *captureOutbox) EnqueueEvent(_ context.Context, _ pgcommon.Tx, env events.Envelope[json.RawMessage]) error {
	if c.errFn != nil {
		return c.errFn()
	}
	c.events = append(c.events, env)
	return nil
}

func (c *captureOutbox) last() *events.Envelope[json.RawMessage] {
	if len(c.events) == 0 {
		return nil
	}
	e := c.events[len(c.events)-1]
	return &e
}

var _ port.OutboxRepository = (*captureOutbox)(nil)

// ── InboxRepository fake ──────────────────────────────────────────────────

type fakeInboxRepo struct {
	listFn         func(ctx context.Context, tx pgcommon.Tx, p domain.ListInboxParams) ([]domain.Notification, error)
	getForUpdateFn func(ctx context.Context, tx pgcommon.Tx, tenantID, userID, notifID uuid.UUID) (*domain.Notification, error)
	markReadFn     func(ctx context.Context, tx pgcommon.Tx, tenantID, userID, notifID uuid.UUID, createdAt time.Time) error
	markAllReadFn  func(ctx context.Context, tx pgcommon.Tx, tenantID, userID uuid.UUID) ([]uuid.UUID, error)
	archiveFn      func(ctx context.Context, tx pgcommon.Tx, tenantID, userID, notifID uuid.UUID) (bool, error)
	countUnreadFn  func(ctx context.Context, tx pgcommon.Tx, tenantID, userID uuid.UUID) (int64, error)
	insertIfNewFn  func(ctx context.Context, tx pgcommon.Tx, p domain.InsertParams) (bool, error)
}

func (r *fakeInboxRepo) List(ctx context.Context, tx pgcommon.Tx, p domain.ListInboxParams) ([]domain.Notification, error) {
	if r.listFn != nil {
		return r.listFn(ctx, tx, p)
	}
	return nil, nil
}
func (r *fakeInboxRepo) GetForUpdate(ctx context.Context, tx pgcommon.Tx, tenantID, userID, notifID uuid.UUID) (*domain.Notification, error) {
	if r.getForUpdateFn != nil {
		return r.getForUpdateFn(ctx, tx, tenantID, userID, notifID)
	}
	return nil, nil
}
func (r *fakeInboxRepo) MarkRead(ctx context.Context, tx pgcommon.Tx, tenantID, userID, notifID uuid.UUID, createdAt time.Time) error {
	if r.markReadFn != nil {
		return r.markReadFn(ctx, tx, tenantID, userID, notifID, createdAt)
	}
	return nil
}
func (r *fakeInboxRepo) MarkAllRead(ctx context.Context, tx pgcommon.Tx, tenantID, userID uuid.UUID) ([]uuid.UUID, error) {
	if r.markAllReadFn != nil {
		return r.markAllReadFn(ctx, tx, tenantID, userID)
	}
	return nil, nil
}
func (r *fakeInboxRepo) Archive(ctx context.Context, tx pgcommon.Tx, tenantID, userID, notifID uuid.UUID) (bool, error) {
	if r.archiveFn != nil {
		return r.archiveFn(ctx, tx, tenantID, userID, notifID)
	}
	return true, nil
}
func (r *fakeInboxRepo) CountUnread(ctx context.Context, tx pgcommon.Tx, tenantID, userID uuid.UUID) (int64, error) {
	if r.countUnreadFn != nil {
		return r.countUnreadFn(ctx, tx, tenantID, userID)
	}
	return 0, nil
}
func (r *fakeInboxRepo) InsertIfNew(ctx context.Context, tx pgcommon.Tx, p domain.InsertParams) (bool, error) {
	if r.insertIfNewFn != nil {
		return r.insertIfNewFn(ctx, tx, p)
	}
	return true, nil
}

var _ port.InboxRepository = (*fakeInboxRepo)(nil)

// ── UnreadCache fake ──────────────────────────────────────────────────────

type fakeUnreadCache struct {
	getFn        func(ctx context.Context, tenantID, userID string) (int64, bool, error)
	incrementFn  func(ctx context.Context, tenantID, userID string) error
	decrementFn  func(ctx context.Context, tenantID, userID string) error
	setZeroFn    func(ctx context.Context, tenantID, userID string) error
	invalidateFn func(ctx context.Context, tenantID, userID string) error

	decrementCalled bool
	setZeroCalled   bool
	incrementCalled bool
}

func (c *fakeUnreadCache) Get(ctx context.Context, tenantID, userID string) (int64, bool, error) {
	if c.getFn != nil {
		return c.getFn(ctx, tenantID, userID)
	}
	return 0, false, nil // cache miss by default
}
func (c *fakeUnreadCache) Increment(ctx context.Context, tenantID, userID string) error {
	c.incrementCalled = true
	if c.incrementFn != nil {
		return c.incrementFn(ctx, tenantID, userID)
	}
	return nil
}
func (c *fakeUnreadCache) Decrement(ctx context.Context, tenantID, userID string) error {
	c.decrementCalled = true
	if c.decrementFn != nil {
		return c.decrementFn(ctx, tenantID, userID)
	}
	return nil
}
func (c *fakeUnreadCache) SetZero(ctx context.Context, tenantID, userID string) error {
	c.setZeroCalled = true
	if c.setZeroFn != nil {
		return c.setZeroFn(ctx, tenantID, userID)
	}
	return nil
}
func (c *fakeUnreadCache) Invalidate(ctx context.Context, tenantID, userID string) error {
	if c.invalidateFn != nil {
		return c.invalidateFn(ctx, tenantID, userID)
	}
	return nil
}

var _ port.UnreadCache = (*fakeUnreadCache)(nil)

// ── ChatRepository fake ───────────────────────────────────────────────────

type fakeChatRepo struct {
	getActiveIntegrationFn       func(ctx context.Context, tx pgcommon.Tx, tenantID uuid.UUID, provider string) (*domain.ChatIntegration, error)
	getIntegrationByExternalIDFn func(ctx context.Context, tx pgcommon.Tx, provider, externalTenantID string) (*domain.ChatIntegration, error)
	listIntegrationsFn           func(ctx context.Context, tx pgcommon.Tx, tenantID uuid.UUID) ([]domain.ChatIntegration, error)
	insertIntegrationFn          func(ctx context.Context, tx pgcommon.Tx, ci domain.ChatIntegration) error
	revokeIntegrationFn          func(ctx context.Context, tx pgcommon.Tx, integrationID uuid.UUID) error
	setDefaultChannelFn          func(ctx context.Context, tx pgcommon.Tx, tenantID uuid.UUID, provider, channelRef string) (bool, error)
	getUserLinkFn                func(ctx context.Context, tx pgcommon.Tx, tenantID, userID uuid.UUID, provider string) (*domain.ChatUserLink, error)
	getUserLinksByTenantUserFn   func(ctx context.Context, tx pgcommon.Tx, tenantID, userID uuid.UUID) ([]domain.ChatUserLink, error)
	upsertUserLinkStatusFn       func(ctx context.Context, tx pgcommon.Tx, tenantID, userID, integrationID uuid.UUID, status string) error
	confirmUserLinkFn            func(ctx context.Context, tx pgcommon.Tx, tenantID, userID, integrationID uuid.UUID) (bool, error)
	unlinkUserFn                 func(ctx context.Context, tx pgcommon.Tx, tenantID, userID, integrationID uuid.UUID) error
	unlinkAllForIntegrationFn    func(ctx context.Context, tx pgcommon.Tx, integrationID uuid.UUID) error
	upsertConversationRefFn      func(ctx context.Context, tx pgcommon.Tx, integrationID uuid.UUID, externalUserID string, conversationRef []byte) error
}

func (r *fakeChatRepo) GetActiveIntegration(ctx context.Context, tx pgcommon.Tx, tenantID uuid.UUID, provider string) (*domain.ChatIntegration, error) {
	if r.getActiveIntegrationFn != nil {
		return r.getActiveIntegrationFn(ctx, tx, tenantID, provider)
	}
	return nil, nil
}
func (r *fakeChatRepo) GetIntegrationByExternalID(ctx context.Context, tx pgcommon.Tx, provider, externalTenantID string) (*domain.ChatIntegration, error) {
	if r.getIntegrationByExternalIDFn != nil {
		return r.getIntegrationByExternalIDFn(ctx, tx, provider, externalTenantID)
	}
	return nil, nil
}
func (r *fakeChatRepo) ListIntegrations(ctx context.Context, tx pgcommon.Tx, tenantID uuid.UUID) ([]domain.ChatIntegration, error) {
	if r.listIntegrationsFn != nil {
		return r.listIntegrationsFn(ctx, tx, tenantID)
	}
	return nil, nil
}
func (r *fakeChatRepo) InsertIntegration(ctx context.Context, tx pgcommon.Tx, ci domain.ChatIntegration) error {
	if r.insertIntegrationFn != nil {
		return r.insertIntegrationFn(ctx, tx, ci)
	}
	return nil
}
func (r *fakeChatRepo) RevokeIntegration(ctx context.Context, tx pgcommon.Tx, integrationID uuid.UUID) error {
	if r.revokeIntegrationFn != nil {
		return r.revokeIntegrationFn(ctx, tx, integrationID)
	}
	return nil
}
func (r *fakeChatRepo) SetDefaultChannel(ctx context.Context, tx pgcommon.Tx, tenantID uuid.UUID, provider, channelRef string) (bool, error) {
	if r.setDefaultChannelFn != nil {
		return r.setDefaultChannelFn(ctx, tx, tenantID, provider, channelRef)
	}
	return true, nil
}
func (r *fakeChatRepo) GetUserLink(ctx context.Context, tx pgcommon.Tx, tenantID, userID uuid.UUID, provider string) (*domain.ChatUserLink, error) {
	if r.getUserLinkFn != nil {
		return r.getUserLinkFn(ctx, tx, tenantID, userID, provider)
	}
	return nil, nil
}
func (r *fakeChatRepo) GetUserLinksByTenantUser(ctx context.Context, tx pgcommon.Tx, tenantID, userID uuid.UUID) ([]domain.ChatUserLink, error) {
	if r.getUserLinksByTenantUserFn != nil {
		return r.getUserLinksByTenantUserFn(ctx, tx, tenantID, userID)
	}
	return nil, nil
}
func (r *fakeChatRepo) UpsertUserLinkStatus(ctx context.Context, tx pgcommon.Tx, tenantID, userID, integrationID uuid.UUID, status string) error {
	if r.upsertUserLinkStatusFn != nil {
		return r.upsertUserLinkStatusFn(ctx, tx, tenantID, userID, integrationID, status)
	}
	return nil
}
func (r *fakeChatRepo) ConfirmUserLink(ctx context.Context, tx pgcommon.Tx, tenantID, userID, integrationID uuid.UUID) (bool, error) {
	if r.confirmUserLinkFn != nil {
		return r.confirmUserLinkFn(ctx, tx, tenantID, userID, integrationID)
	}
	return true, nil
}
func (r *fakeChatRepo) UnlinkUser(ctx context.Context, tx pgcommon.Tx, tenantID, userID, integrationID uuid.UUID) error {
	if r.unlinkUserFn != nil {
		return r.unlinkUserFn(ctx, tx, tenantID, userID, integrationID)
	}
	return nil
}
func (r *fakeChatRepo) UnlinkAllForIntegration(ctx context.Context, tx pgcommon.Tx, integrationID uuid.UUID) error {
	if r.unlinkAllForIntegrationFn != nil {
		return r.unlinkAllForIntegrationFn(ctx, tx, integrationID)
	}
	return nil
}
func (r *fakeChatRepo) UpsertConversationRefByExternalUser(ctx context.Context, tx pgcommon.Tx, integrationID uuid.UUID, externalUserID string, conversationRef []byte) error {
	if r.upsertConversationRefFn != nil {
		return r.upsertConversationRefFn(ctx, tx, integrationID, externalUserID, conversationRef)
	}
	return nil
}

var _ port.ChatRepository = (*fakeChatRepo)(nil)

// ── OpenBaoClient fake ────────────────────────────────────────────────────

type fakeOpenBao struct {
	writeSecretFn  func(ctx context.Context, path string, data map[string]any) error
	deleteSecretFn func(ctx context.Context, path string) error
	readSecretFn   func(ctx context.Context, path string) (map[string]any, error)
}

func (f *fakeOpenBao) WriteSecret(ctx context.Context, path string, data map[string]any) error {
	if f.writeSecretFn != nil {
		return f.writeSecretFn(ctx, path, data)
	}
	return nil
}
func (f *fakeOpenBao) DeleteSecret(ctx context.Context, path string) error {
	if f.deleteSecretFn != nil {
		return f.deleteSecretFn(ctx, path)
	}
	return nil
}
func (f *fakeOpenBao) ReadSecret(ctx context.Context, path string) (map[string]any, error) {
	if f.readSecretFn != nil {
		return f.readSecretFn(ctx, path)
	}
	return map[string]any{"bot_token": "test-token"}, nil
}

var _ port.OpenBaoClient = (*fakeOpenBao)(nil)

// ── SystemSendService fake (for slack/teams services) ─────────────────────

type fakeSystemSendSvc struct {
	executeFn func(ctx context.Context, req domain.SystemSendRequest) (int, error)
}

func (f *fakeSystemSendSvc) Execute(ctx context.Context, req domain.SystemSendRequest) (int, error) {
	if f.executeFn != nil {
		return f.executeFn(ctx, req)
	}
	return 1, nil
}

var _ port.SystemSendService = (*fakeSystemSendSvc)(nil)
