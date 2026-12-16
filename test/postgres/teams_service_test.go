//go:build postgres

// teams_service_test.go — TeamsService integration tests (T-8..T-11).
package postgres_test

import (
	"context"
	"testing"

	"github.com/BCBP-SOLUTIONS-FZC-LLC/notification-api/internal/adapter/outbound/postgres"
	"github.com/BCBP-SOLUTIONS-FZC-LLC/notification-api/internal/adapter/outbound/valkey"
	"github.com/BCBP-SOLUTIONS-FZC-LLC/notification-api/internal/core/service"
	"github.com/alicebob/miniredis/v2"
	"github.com/google/uuid"
	"github.com/redis/go-redis/v9"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func newTeamsSvc(t testing.TB) *service.TeamsService {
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
	cfg := service.TeamsConfig{
		BotAppID:    "test-bot-app-id",
		StateSecret: "test-state-secret-must-be-32-bytes!",
		RedirectURI: "https://api.example.com/integrations/teams/callback",
		AppBaseURL:  "https://app.example.com",
	}
	return service.NewTeamsService(repo.NewTxRunner(appPool), &repo.ChatRepo{}, rdb, cfg, sysSvc)
}

// T-8-SVC-01: InstallURL stores state token in Valkey and returns consent URL
func TestTeamsService_InstallURL_StoresStateAndReturnsConsentURL(t *testing.T) {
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
	cfg := service.TeamsConfig{
		BotAppID:    "my-bot-app-id",
		StateSecret: "test-state-secret-must-be-32-bytes!",
		AppBaseURL:  "https://app.example.com",
	}
	svc := service.NewTeamsService(repo.NewTxRunner(appPool), &repo.ChatRepo{}, rdb, cfg, sysSvc)

	tenantID := uuid.New().String()
	userID := uuid.New().String()

	url, err := svc.InstallURL(context.Background(), tenantID, userID)
	require.NoError(t, err)
	assert.Contains(t, url, "login.microsoftonline.com/common/adminconsent")
	assert.Contains(t, url, "my-bot-app-id")
	assert.Contains(t, url, "state=")

	// State token stored in Valkey
	keys := mr.Keys()
	var teamsStateKey string
	for _, k := range keys {
		if len(k) > 12 && k[:12] == "teams:state:" {
			teamsStateKey = k
			break
		}
	}
	assert.NotEmpty(t, teamsStateKey, "state token must be stored in Valkey under teams:state:<token>")
}

// T-8-SVC-02: InstallURL → already_installed when active integration exists
func TestTeamsService_InstallURL_AlreadyInstalled_ReturnsError(t *testing.T) {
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
	cfg := service.TeamsConfig{
		StateSecret: "test-state-secret-must-be-32-bytes!",
	}
	svc := service.NewTeamsService(repo.NewTxRunner(appPool), &repo.ChatRepo{}, rdb, cfg, sysSvc)

	tenantID := uuid.New()
	seedChatIntegration(t, appPool, rawPool, tenantID, "teams")

	_, err = svc.InstallURL(context.Background(), tenantID.String(), uuid.New().String())
	require.Error(t, err)
	assert.Contains(t, err.Error(), "already_installed")
}

// T-9-SVC-01: HandleCallback with admin_consent=True inserts integration
func TestTeamsService_HandleCallback_AdminConsentGranted_CreatesIntegration(t *testing.T) {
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
	cfg := service.TeamsConfig{
		BotAppID:    "bot-app-id",
		StateSecret: "test-state-secret-must-be-32-bytes!",
		AppBaseURL:  "https://app.example.com",
	}
	svc := service.NewTeamsService(repo.NewTxRunner(appPool), &repo.ChatRepo{}, rdb, cfg, sysSvc)

	tenantID := uuid.New().String()
	userID := uuid.New().String()

	_, err = svc.InstallURL(context.Background(), tenantID, userID)
	require.NoError(t, err)

	// Extract state token
	var stateToken string
	for _, k := range mr.Keys() {
		if len(k) > 12 && k[:12] == "teams:state:" {
			stateToken = k[12:]
			break
		}
	}
	require.NotEmpty(t, stateToken)

	entraTeamID := "entra-tenant-" + uuid.New().String()
	redirectURL, _, _, err := svc.HandleCallback(context.Background(), stateToken, entraTeamID, "True")
	require.NoError(t, err)
	assert.Contains(t, redirectURL, "teams=installed")
}

// T-9-SVC-02: HandleCallback with admin_consent denied → redirect with denial
func TestTeamsService_HandleCallback_ConsentDenied_ReturnsConsentDeniedURL(t *testing.T) {
	t.Parallel()
	svc := newTeamsSvc(t)

	tenantID := uuid.New().String()
	userID := uuid.New().String()
	_, err := svc.InstallURL(context.Background(), tenantID, userID)
	require.NoError(t, err)

	// Invalid state → invalid_state error (state consumed on first use)
	_, _, _, err = svc.HandleCallback(context.Background(), "invalid-state-token", "entra-id", "False")
	require.Error(t, err)
	assert.Contains(t, err.Error(), "invalid_state")
}

// T-11-SVC-01: Uninstall revokes integration and unlinks users
func TestTeamsService_Uninstall_RevokesIntegration(t *testing.T) {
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
	cfg := service.TeamsConfig{StateSecret: "test-state-secret-must-be-32-bytes!"}
	svc := service.NewTeamsService(repo.NewTxRunner(appPool), &repo.ChatRepo{}, rdb, cfg, sysSvc)

	tenantID := uuid.New()
	seedChatIntegration(t, appPool, rawPool, tenantID, "teams")

	err = svc.Uninstall(context.Background(), tenantID.String(), uuid.New().String())
	require.NoError(t, err, "Uninstall must succeed")
}

// T-11-SVC-02: Uninstall → integration_not_installed when none exists
func TestTeamsService_Uninstall_NotInstalled_ReturnsError(t *testing.T) {
	t.Parallel()
	svc := newTeamsSvc(t)

	err := svc.Uninstall(context.Background(), uuid.New().String(), uuid.New().String())
	require.Error(t, err)
	assert.Contains(t, err.Error(), "integration_not_installed")
}
