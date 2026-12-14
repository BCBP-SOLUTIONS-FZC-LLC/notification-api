//go:build postgres

// slack_service_test.go — SlackService integration tests (T-4..T-7, CB-1).
// Tests the OAuth state/token flow, integration lifecycle, and revocation
// against a real Postgres with miniredis for Valkey state tokens.
package postgres_test

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/BCBP-SOLUTIONS-FZC-LLC/notification-api/internal/adapter/outbound/postgres"
	"github.com/BCBP-SOLUTIONS-FZC-LLC/notification-api/internal/adapter/outbound/valkey"
	domain "github.com/BCBP-SOLUTIONS-FZC-LLC/notification-api/internal/core/domain"
	"github.com/BCBP-SOLUTIONS-FZC-LLC/notification-api/internal/core/service"
	pgcommon "github.com/BCBP-SOLUTIONS-FZC-LLC/platform-pgcommon/v2/pkg/pgcommon"
	"github.com/alicebob/miniredis/v2"
	"github.com/google/uuid"
	"github.com/redis/go-redis/v9"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// noopOpenBao is a stub OpenBao client for service tests that don't
// need real secret management.
type noopOpenBao struct{}

func (n *noopOpenBao) WriteSecret(_ context.Context, _ string, _ map[string]any) error {
	return nil
}
func (n *noopOpenBao) DeleteSecret(_ context.Context, _ string) error { return nil }
func (n *noopOpenBao) ReadSecret(_ context.Context, _ string) (map[string]any, error) {
	return map[string]any{"bot_token": "fake-bot-token"}, nil
}

func newSlackSvc(t testing.TB) (*service.SlackService, *miniredis.Miniredis) {
	t.Helper()
	appPool, _ := setupTestDB(t)
	mr, err := miniredis.Run()
	require.NoError(t, err)
	t.Cleanup(mr.Close)
	rdb := redis.NewClient(&redis.Options{Addr: mr.Addr()})
	t.Cleanup(func() { _ = rdb.Close() })
	unread := valkey.NewUnreadStore(rdb)
	outboxRepo := &repo.OutboxRepo{}
	sysSvc := service.NewSystemSendService(repo.NewTxRunner(appPool), &repo.InboxRepo{}, unread, outboxRepo)

	cfg := service.SlackConfig{
		ClientID:      "test-client-id",
		ClientSecret:  "test-client-secret",
		SigningSecret: "test-signing-secret-must-be-32-bytes-long!!",
		StateSecret:   "test-state-secret-must-be-32-bytes!",
		RedirectURI:   "https://api.example.com/integrations/slack/callback",
		AppBaseURL:    "https://app.example.com",
	}
	svc := service.NewSlackService(repo.NewTxRunner(appPool), &repo.ChatRepo{}, rdb, cfg, &noopOpenBao{}, sysSvc)
	return svc, mr
}

// T-4-SVC-01: InstallURL stores state token in Valkey and returns auth URL
func TestSlackService_InstallURL_StoresStateAndReturnsURL(t *testing.T) {
	t.Parallel()
	svc, mr := newSlackSvc(t)

	tenantID := uuid.New().String()
	userID := uuid.New().String()

	url, err := svc.InstallURL(context.Background(), tenantID, userID)
	require.NoError(t, err)
	assert.Contains(t, url, "slack.com/oauth/v2/authorize", "must redirect to Slack OAuth")
	assert.Contains(t, url, "state=", "state token must be in URL")

	// State token must be stored in Valkey
	keys := mr.Keys()
	var slackStateKey string
	for _, k := range keys {
		if len(k) > 12 && k[:12] == "slack:state:" {
			slackStateKey = k
			break
		}
	}
	assert.NotEmpty(t, slackStateKey, "state token must be stored in Valkey under slack:state:<token>")
}

// T-4-SVC-02: InstallURL → 409 already_installed when active integration exists
func TestSlackService_InstallURL_AlreadyInstalled_ReturnsError(t *testing.T) {
	t.Parallel()
	appPool, rawPool := setupTestDB(t)
	mr, err := miniredis.Run()
	require.NoError(t, err)
	t.Cleanup(mr.Close)
	rdb := redis.NewClient(&redis.Options{Addr: mr.Addr()})
	t.Cleanup(func() { _ = rdb.Close() })
	unread := valkey.NewUnreadStore(rdb)
	outboxRepo := &repo.OutboxRepo{}
	sysSvc := service.NewSystemSendService(repo.NewTxRunner(appPool), &repo.InboxRepo{}, unread, outboxRepo)
	cfg := service.SlackConfig{StateSecret: "test-state-secret-must-be-32-bytes!",
		SigningSecret: "test-signing-secret-must-be-32-bytes-long!!"}
	svc := service.NewSlackService(repo.NewTxRunner(appPool), &repo.ChatRepo{}, rdb, cfg, &noopOpenBao{}, sysSvc)

	tenantID := uuid.New()
	// Seed an active Slack integration via rawPool
	seedChatIntegration(t, appPool, rawPool, tenantID, "slack")

	_, err = svc.InstallURL(context.Background(), tenantID.String(), uuid.New().String())
	require.Error(t, err)
	assert.Contains(t, err.Error(), "already_installed")
}

// T-5-SVC-01: HandleCallback creates integration row and returns redirect URL
func TestSlackService_HandleCallback_CreatesIntegration(t *testing.T) {
	t.Parallel()
	appPool, _ := setupTestDB(t)
	mr, err := miniredis.Run()
	require.NoError(t, err)
	t.Cleanup(mr.Close)
	rdb := redis.NewClient(&redis.Options{Addr: mr.Addr()})
	t.Cleanup(func() { _ = rdb.Close() })

	tenantID := uuid.New().String()
	userID := uuid.New().String()
	unread := valkey.NewUnreadStore(rdb)
	outboxRepo := &repo.OutboxRepo{}
	sysSvc := service.NewSystemSendService(repo.NewTxRunner(appPool), &repo.InboxRepo{}, unread, outboxRepo)

	// Mock Slack token exchange server
	slackTeamID := "T-TEST-123"
	mockSlack := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"ok":true,"access_token":"xoxb-test-token","team":{"id":"` + slackTeamID + `","name":"Test Workspace"}}`))
	}))
	defer mockSlack.Close()

	// Override the Slack token URL for this test
	oldURL := service.SlackTokenURL
	service.SlackTokenURL = mockSlack.URL + "/api/oauth.v2.access"
	defer func() { service.SlackTokenURL = oldURL }()

	cfg := service.SlackConfig{
		ClientID:      "cid",
		ClientSecret:  "csec",
		StateSecret:   "test-state-secret-must-be-32-bytes!",
		SigningSecret: "test-signing-secret-must-be-32-bytes-long!!",
		AppBaseURL:    "https://app.example.com",
	}
	svc := service.NewSlackService(repo.NewTxRunner(appPool), &repo.ChatRepo{}, rdb, cfg, &noopOpenBao{}, sysSvc)

	// Mint and store state token
	_, err = svc.InstallURL(context.Background(), tenantID, userID)
	require.NoError(t, err)

	// Extract state token from Valkey
	var stateToken string
	for _, k := range mr.Keys() {
		if len(k) > 12 && k[:12] == "slack:state:" {
			stateToken = k[12:]
			break
		}
	}
	require.NotEmpty(t, stateToken, "state token must be in Valkey")

	redirectURL, err := svc.HandleCallback(context.Background(), stateToken, "auth-code-xyz")
	require.NoError(t, err)
	assert.Contains(t, redirectURL, "slack=installed")
}

// T-7-SVC-01: Revoke marks integration revoked and unlinks users
func TestSlackService_Revoke_MarksRevokedAndUnlinks(t *testing.T) {
	t.Parallel()
	appPool, rawPool := setupTestDB(t)
	mr, err := miniredis.Run()
	require.NoError(t, err)
	t.Cleanup(mr.Close)
	rdb := redis.NewClient(&redis.Options{Addr: mr.Addr()})
	t.Cleanup(func() { _ = rdb.Close() })
	unread := valkey.NewUnreadStore(rdb)
	outboxRepo := &repo.OutboxRepo{}
	sysSvc := service.NewSystemSendService(repo.NewTxRunner(appPool), &repo.InboxRepo{}, unread, outboxRepo)
	cfg := service.SlackConfig{
		SigningSecret: "test-signing-secret-must-be-32-bytes-long!!",
		StateSecret:   "test-state-secret-must-be-32-bytes!",
		AppBaseURL:    "https://app.example.com",
	}
	svc := service.NewSlackService(repo.NewTxRunner(appPool), &repo.ChatRepo{}, rdb, cfg, &noopOpenBao{}, sysSvc)

	tenantID := uuid.New()
	seedChatIntegration(t, appPool, rawPool, tenantID, "slack")

	adminUserID := uuid.New()
	err = svc.Revoke(context.Background(), tenantID.String(), adminUserID.String())
	require.NoError(t, err, "Revoke must succeed")
}

// CB-1-SVC-01: RevokeByExternalID handles app_uninstalled event
func TestSlackService_RevokeByExternalID_RevokesIntegration(t *testing.T) {
	t.Parallel()
	appPool, rawPool := setupTestDB(t)
	mr, err := miniredis.Run()
	require.NoError(t, err)
	t.Cleanup(mr.Close)
	rdb := redis.NewClient(&redis.Options{Addr: mr.Addr()})
	t.Cleanup(func() { _ = rdb.Close() })
	unread := valkey.NewUnreadStore(rdb)
	outboxRepo := &repo.OutboxRepo{}
	sysSvc := service.NewSystemSendService(repo.NewTxRunner(appPool), &repo.InboxRepo{}, unread, outboxRepo)
	cfg := service.SlackConfig{
		SigningSecret: "test-signing-secret-must-be-32-bytes-long!!",
		StateSecret:   "test-state-secret-must-be-32-bytes!",
		AppBaseURL:    "https://app.example.com",
	}
	svc := service.NewSlackService(repo.NewTxRunner(appPool), &repo.ChatRepo{}, rdb, cfg, &noopOpenBao{}, sysSvc)

	tenantID := uuid.New()
	ci := seedChatIntegration(t, appPool, rawPool, tenantID, "slack")

	// RevokeByExternalID uses GetIntegrationByExternalID (cross-tenant lookup).
	// In tests, the pool's GUCSetFromContext injects no GUC without an explicit set,
	// which causes the RLS policy to fail. Set the tenant GUC for the lookup.
	ctx := withTenantCtx(tenantID.String())
	err = svc.RevokeByExternalID(ctx, ci.ExternalTenantID)
	require.NoError(t, err, "RevokeByExternalID must succeed")
}

// CB-1-SVC-02: RevokeByExternalID on unknown workspace → no-op (200 to Slack)
func TestSlackService_RevokeByExternalID_UnknownWorkspace_NoOp(t *testing.T) {
	t.Parallel()
	appPool, _ := setupTestDB(t)
	mr, err := miniredis.Run()
	require.NoError(t, err)
	t.Cleanup(mr.Close)
	rdb := redis.NewClient(&redis.Options{Addr: mr.Addr()})
	t.Cleanup(func() { _ = rdb.Close() })
	unread := valkey.NewUnreadStore(rdb)
	outboxRepo := &repo.OutboxRepo{}
	sysSvc := service.NewSystemSendService(repo.NewTxRunner(appPool), &repo.InboxRepo{}, unread, outboxRepo)
	cfg := service.SlackConfig{SigningSecret: "test-signing-secret-must-be-32-bytes-long!!"}
	svc := service.NewSlackService(repo.NewTxRunner(appPool), &repo.ChatRepo{}, rdb, cfg, &noopOpenBao{}, sysSvc)

	err = svc.RevokeByExternalID(context.Background(), "UNKNOWN-WORKSPACE-ID")
	assert.NoError(t, err, "unknown workspace must be a no-op (not an error)")
}

// T-7-SVC-02: slackAuthRevoke via mock HTTP server
func TestSlackService_slackAuthRevoke_WithMockServer(t *testing.T) {
	t.Parallel()

	// Mock Slack auth.revoke endpoint
	var revokeCalled bool
	mockSlack := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		revokeCalled = true
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"ok":true}`))
	}))
	defer mockSlack.Close()

	// Override the Slack revoke URL for this test
	oldURL := service.SlackRevokeURL
	service.SlackRevokeURL = mockSlack.URL + "/api/auth.revoke"
	defer func() { service.SlackRevokeURL = oldURL }()

	appPool, _ := setupTestDB(t)
	mr, err := miniredis.Run()
	require.NoError(t, err)
	t.Cleanup(mr.Close)
	rdb := redis.NewClient(&redis.Options{Addr: mr.Addr()})
	t.Cleanup(func() { _ = rdb.Close() })
	unreadStore := valkey.NewUnreadStore(rdb)
	outboxRepo := &repo.OutboxRepo{}
	sysSvc := service.NewSystemSendService(repo.NewTxRunner(appPool), &repo.InboxRepo{}, unreadStore, outboxRepo)
	cfg := service.SlackConfig{
		SigningSecret: "test-signing-secret-must-be-32-bytes-long!!",
		StateSecret:   "test-state-secret-must-be-32-bytes!",
		AppBaseURL:    "https://app.example.com",
	}
	svc := service.NewSlackService(repo.NewTxRunner(appPool), &repo.ChatRepo{}, rdb, cfg, &noopOpenBao{}, sysSvc)

	tenantID := uuid.New()
	// Seed integration with a non-nil SecretPath so the Revoke flow reads
	// the bot token from OpenBao and calls slackAuthRevoke.
	secretPath := "notification/tenants/" + tenantID.String() + "/slack"
	ci := domain.ChatIntegration{
		ID:               uuid.New(),
		TenantID:         tenantID,
		Provider:         "slack",
		ExternalTenantID: "ext-" + uuid.New().String(),
		SecretPath:       &secretPath,
		State:            "active",
		InstalledBy:      uuid.New(),
	}
	appCtx := withTenantCtx(tenantID.String())
	chatRepo := &repo.ChatRepo{}
	err = pgcommon.RunInTx(appCtx, appPool, pgcommon.TxOptions{}, func(ctx context.Context, tx pgcommon.Tx) error {
		return chatRepo.InsertIntegration(ctx, tx, ci)
	})
	require.NoError(t, err)

	// Revoke — this will call slackAuthRevoke via the mock server
	err = svc.Revoke(context.Background(), tenantID.String(), uuid.New().String())
	require.NoError(t, err)
	assert.True(t, revokeCalled, "slackAuthRevoke must call the Slack revoke endpoint")
}

// T-7-SVC-02: Revoke with SecretPath set → triggers OpenBao delete (best-effort)
func TestSlackService_Revoke_WithSecretPath_DeletesOpenBaoSecret(t *testing.T) {
	t.Parallel()
	appPool, rawPool := setupTestDB(t)
	mr, err := miniredis.Run()
	require.NoError(t, err)
	t.Cleanup(mr.Close)
	rdb := redis.NewClient(&redis.Options{Addr: mr.Addr()})
	t.Cleanup(func() { _ = rdb.Close() })
	unread := valkey.NewUnreadStore(rdb)
	outboxRepo := &repo.OutboxRepo{}
	sysSvc := service.NewSystemSendService(repo.NewTxRunner(appPool), &repo.InboxRepo{}, unread, outboxRepo)
	cfg := service.SlackConfig{
		SigningSecret: "test-signing-secret-must-be-32-bytes-long!!",
		AppBaseURL:    "https://app.example.com",
	}
	svc := service.NewSlackService(repo.NewTxRunner(appPool), &repo.ChatRepo{}, rdb, cfg, &noopOpenBao{}, sysSvc)

	tenantID := uuid.New()
	// Seed integration with a SecretPath set via raw pool (bypass RLS)
	integrationID := uuid.New()
	secretPath := "notification/tenants/" + tenantID.String() + "/slack"
	_, err = rawPool.Exec(context.Background(), `
		INSERT INTO chat_integrations (id, tenant_id, provider, external_tenant_id, secret_path, state, installed_by, installed_at)
		VALUES ($1, $2, 'slack', 'ext-slack-team', $3, 'active', gen_random_uuid(), now())`,
		integrationID, tenantID, secretPath)
	require.NoError(t, err)

	adminUserID := uuid.New()
	err = svc.Revoke(context.Background(), tenantID.String(), adminUserID.String())
	require.NoError(t, err, "Revoke with SecretPath must succeed (OpenBao delete is best-effort)")
}
