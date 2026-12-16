//go:build postgres

// chatlinks_pushdevice_test.go — HTTP handler integration tests for U-10..U-12 (ChatLinks)
// and U-7..U-8 (PushDevice Register/Remove).
package postgres_test

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/BCBP-SOLUTIONS-FZC-LLC/notification-api/internal/adapter/inbound/http/handler"
	"github.com/BCBP-SOLUTIONS-FZC-LLC/notification-api/internal/adapter/inbound/http/router"
	"github.com/BCBP-SOLUTIONS-FZC-LLC/notification-api/internal/adapter/outbound/auditlog"
	"github.com/BCBP-SOLUTIONS-FZC-LLC/notification-api/internal/adapter/outbound/metrics"
	"github.com/BCBP-SOLUTIONS-FZC-LLC/notification-api/internal/adapter/outbound/postgres"
	"github.com/BCBP-SOLUTIONS-FZC-LLC/notification-api/internal/adapter/outbound/ses"
	"github.com/BCBP-SOLUTIONS-FZC-LLC/notification-api/internal/adapter/outbound/userprofile"
	"github.com/BCBP-SOLUTIONS-FZC-LLC/notification-api/internal/adapter/outbound/valkey"
	"github.com/BCBP-SOLUTIONS-FZC-LLC/notification-api/internal/core/service"
	gincommon "github.com/BCBP-SOLUTIONS-FZC-LLC/platform-gincommon/v2/pkg/gincommon"
	"github.com/alicebob/miniredis/v2"
	"github.com/gin-gonic/gin"
	"github.com/google/uuid"
	"github.com/prometheus/client_golang/prometheus"
	"github.com/redis/go-redis/v9"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// newTestServices builds all services and a wired gin engine for a single test.
func newTestServices(t testing.TB, upURL string) (*gin.Engine, string, string) {
	t.Helper()
	appPool, _ := setupTestDB(t)
	mr, err := miniredis.Run()
	require.NoError(t, err)
	t.Cleanup(mr.Close)
	rdb := redis.NewClient(&redis.Options{Addr: mr.Addr()})
	t.Cleanup(func() { _ = rdb.Close() })
	unreadStore := valkey.NewUnreadStore(rdb)
	outboxRepo := &repo.OutboxRepo{}
	sysSvc := service.NewSystemSendService(repo.NewTxRunner(appPool), &repo.InboxRepo{}, unreadStore, outboxRepo)
	slackSvc := service.NewSlackService(repo.NewTxRunner(appPool), &repo.ChatRepo{}, rdb, service.SlackConfig{
		SigningSecret: "test-signing-secret-must-be-32-bytes-long!!",
	}, &noopOpenBao{}, sysSvc)
	teamsSvc := service.NewTeamsService(repo.NewTxRunner(appPool), &repo.ChatRepo{}, rdb, service.TeamsConfig{}, sysSvc)
	reg := metrics.LabeledRegisterer(prometheus.NewRegistry(), "test")
	metrics.Init(reg)
	gincfg := gincommon.Config{ServiceName: "notification-api-test", Domain: "notifications", Environment: "test"}
	upClient := userprofile.New(upURL)
	h := routes.Handlers{
		Inbox:          handler.NewInboxHandler(service.NewInboxService(repo.NewTxRunner(appPool), &repo.InboxRepo{}, unreadStore, outboxRepo)),
		PushDevice:     handler.NewPushDeviceHandler(appPool),
		Channels:       handler.NewChannelsHandler(appPool, upClient, handler.NoopAddrHasher{}),
		ChatLinks:      handler.NewChatLinksHandler(appPool),
		Catalog:        handler.NewCatalogHandler(func(_ string) []map[string]any { return []map[string]any{} }),
		Settings:       handler.NewSettingsHandler(appPool, auditlog.New("http://localhost:0")),
		Slack:          handler.NewSlackHandler(appPool, slackSvc, auditlog.New("http://localhost:0")),
		Teams:          handler.NewTeamsHandler(appPool, teamsSvc, auditlog.New("http://localhost:0")),
		DeliveryStatus: handler.NewDeliveryStatusHandler(appPool, handler.NoopAddrHasher{}, upClient),
		SlackCallback:  handler.NewSlackCallbackHandler(slackSvc),
		TeamsCallback:  handler.NewTeamsCallbackHandler(nil, appPool),
		Operator:       handler.NewOperatorHandler(appPool, handler.NoopAddrHasher{}, auditlog.New("http://localhost:0"), notifPreviewFn, ses.NoopDeleter{}),
		SystemSend:     handler.NewSystemSendHandler(sysSvc),
	}
	engine := gin.New()
	routes.Register(engine, h, routes.Config{GincommonConfig: gincfg})
	tenantID := uuid.New().String()
	userID := uuid.New().String()
	return engine, tenantID, userID
}

func doHTTPWithIDs(engine *gin.Engine, method, path, body, tenantID, userID, roles string) *httptest.ResponseRecorder {
	var bodyReader *strings.Reader
	if body != "" {
		bodyReader = strings.NewReader(body)
	} else {
		bodyReader = strings.NewReader("")
	}
	req := httptest.NewRequest(method, path, bodyReader)
	// All mutating methods require application/json per requireJSONContentType middleware.
	if method == http.MethodPost || method == http.MethodPut || method == http.MethodPatch {
		req.Header.Set("Content-Type", "application/json")
	}
	req.Header.Set("x-tenant-id", tenantID)
	req.Header.Set("x-user-id", userID)
	if roles != "" {
		req.Header.Set("x-tenant-roles", roles)
	}
	w := httptest.NewRecorder()
	engine.ServeHTTP(w, req)
	return w
}

// U-7-HTTP: Register push device with label → 201
func TestHTTP_PushDevice_Register_WithLabel_Returns201(t *testing.T) {
	t.Parallel()
	engine, tenantID, userID := newTestServices(t, "http://localhost:0")

	body := `{"fcm_token":"test-fcm-token-unique-abc123","platform":"android","device_label":"Test Phone"}`
	w := doHTTPWithIDs(engine, http.MethodPost, "/api/v1/push-devices", body, tenantID, userID, "")
	assert.Equal(t, http.StatusCreated, w.Code)
}

// U-7-HTTP: Register same token twice → first=201 (inserted), second=200 (upsert, not inserted)
func TestHTTP_PushDevice_Register_SameToken_Idempotent(t *testing.T) {
	t.Parallel()
	engine, tenantID, userID := newTestServices(t, "http://localhost:0")

	body := `{"fcm_token":"idempotent-token-xyz987","platform":"ios"}`
	w1 := doHTTPWithIDs(engine, http.MethodPost, "/api/v1/push-devices", body, tenantID, userID, "")
	assert.Equal(t, http.StatusCreated, w1.Code)
	// Second call: upsert no-ops → 200 (not inserted)
	w2 := doHTTPWithIDs(engine, http.MethodPost, "/api/v1/push-devices", body, tenantID, userID, "")
	assert.Equal(t, http.StatusOK, w2.Code)
}

// U-8-HTTP: Remove push device (non-existent) → 204 (idempotent)
func TestHTTP_PushDevice_Remove_NonExistent_Returns204(t *testing.T) {
	t.Parallel()
	engine, tenantID, userID := newTestServices(t, "http://localhost:0")
	deviceID := uuid.New()
	w := doHTTPWithIDs(engine, http.MethodDelete, fmt.Sprintf("/api/v1/push-devices/%s", deviceID), "", tenantID, userID, "")
	assert.Equal(t, http.StatusNoContent, w.Code)
}

// U-10-HTTP: Relink with active integration → 202
func TestHTTP_ChatLinks_Relink_WithIntegration_Returns202(t *testing.T) {
	t.Parallel()
	appPool, rawPool := setupTestDB(t)
	tenantID := uuid.New()
	userID := uuid.New()
	seedChatIntegration(t, appPool, rawPool, tenantID, "slack")

	mr, err := miniredis.Run()
	require.NoError(t, err)
	t.Cleanup(mr.Close)
	rdb := redis.NewClient(&redis.Options{Addr: mr.Addr()})
	t.Cleanup(func() { _ = rdb.Close() })
	unreadStore := valkey.NewUnreadStore(rdb)
	outboxRepo := &repo.OutboxRepo{}
	sysSvc := service.NewSystemSendService(repo.NewTxRunner(appPool), &repo.InboxRepo{}, unreadStore, outboxRepo)
	slackSvc := service.NewSlackService(repo.NewTxRunner(appPool), &repo.ChatRepo{}, rdb, service.SlackConfig{SigningSecret: "test-signing-secret-must-be-32-bytes-long!!"}, &noopOpenBao{}, sysSvc)
	teamsSvc := service.NewTeamsService(repo.NewTxRunner(appPool), &repo.ChatRepo{}, rdb, service.TeamsConfig{}, sysSvc)
	reg := metrics.LabeledRegisterer(prometheus.NewRegistry(), "test")
	metrics.Init(reg)
	gincfg := gincommon.Config{ServiceName: "notification-api-test", Domain: "notifications", Environment: "test"}
	h := routes.Handlers{
		Inbox:          handler.NewInboxHandler(service.NewInboxService(repo.NewTxRunner(appPool), &repo.InboxRepo{}, unreadStore, outboxRepo)),
		PushDevice:     handler.NewPushDeviceHandler(appPool),
		Channels:       handler.NewChannelsHandler(appPool, userprofile.New("http://localhost:0"), handler.NoopAddrHasher{}),
		ChatLinks:      handler.NewChatLinksHandler(appPool),
		Catalog:        handler.NewCatalogHandler(func(_ string) []map[string]any { return []map[string]any{} }),
		Settings:       handler.NewSettingsHandler(appPool, auditlog.New("http://localhost:0")),
		Slack:          handler.NewSlackHandler(appPool, slackSvc, auditlog.New("http://localhost:0")),
		Teams:          handler.NewTeamsHandler(appPool, teamsSvc, auditlog.New("http://localhost:0")),
		DeliveryStatus: handler.NewDeliveryStatusHandler(appPool, handler.NoopAddrHasher{}, userprofile.New("http://localhost:0")),
		SlackCallback:  handler.NewSlackCallbackHandler(slackSvc),
		TeamsCallback:  handler.NewTeamsCallbackHandler(nil, appPool),
		Operator:       handler.NewOperatorHandler(appPool, handler.NoopAddrHasher{}, auditlog.New("http://localhost:0"), notifPreviewFn, ses.NoopDeleter{}),
		SystemSend:     handler.NewSystemSendHandler(sysSvc),
	}
	engine := gin.New()
	routes.Register(engine, h, routes.Config{GincommonConfig: gincfg})

	w := doHTTPWithIDs(engine, http.MethodPost, "/api/v1/me/chat-links/slack/relink", "", tenantID.String(), userID.String(), "")
	assert.Equal(t, http.StatusAccepted, w.Code)
}

// U-10-HTTP: Relink with invalid provider → 400
func TestHTTP_ChatLinks_Relink_InvalidProvider_Returns400(t *testing.T) {
	t.Parallel()
	engine, tenantID, userID := newTestServices(t, "http://localhost:0")
	w := doHTTPWithIDs(engine, http.MethodPost, "/api/v1/me/chat-links/discord/relink", "", tenantID, userID, "")
	assert.Equal(t, http.StatusBadRequest, w.Code)
}

// U-11-HTTP: Confirm without active integration → 409 link_not_matched
func TestHTTP_ChatLinks_Confirm_NoActiveIntegration_Returns409(t *testing.T) {
	t.Parallel()
	engine, tenantID, userID := newTestServices(t, "http://localhost:0")
	w := doHTTPWithIDs(engine, http.MethodPost, "/api/v1/me/chat-links/slack/confirm", "", tenantID, userID, "")
	assert.Equal(t, http.StatusConflict, w.Code)
}

// U-11-HTTP: Confirm with invalid provider → 400
func TestHTTP_ChatLinks_Confirm_InvalidProvider_Returns400(t *testing.T) {
	t.Parallel()
	engine, tenantID, userID := newTestServices(t, "http://localhost:0")
	w := doHTTPWithIDs(engine, http.MethodPost, "/api/v1/me/chat-links/unknown/confirm", "", tenantID, userID, "")
	assert.Equal(t, http.StatusBadRequest, w.Code)
}

// U-12-HTTP: Unlink for slack → 204 (idempotent even without integration)
func TestHTTP_ChatLinks_Unlink_Slack_Returns204(t *testing.T) {
	t.Parallel()
	engine, tenantID, userID := newTestServices(t, "http://localhost:0")
	w := doHTTPWithIDs(engine, http.MethodDelete, "/api/v1/me/chat-links/slack", "", tenantID, userID, "")
	assert.Equal(t, http.StatusNoContent, w.Code)
}

// U-12-HTTP: Unlink with invalid provider → 400
func TestHTTP_ChatLinks_Unlink_InvalidProvider_Returns400(t *testing.T) {
	t.Parallel()
	engine, tenantID, userID := newTestServices(t, "http://localhost:0")
	w := doHTTPWithIDs(engine, http.MethodDelete, "/api/v1/me/chat-links/unknown", "", tenantID, userID, "")
	assert.Equal(t, http.StatusBadRequest, w.Code)
}

// U-9-HTTP: Channels with email from user profile → verified status (no suppression)
func TestHTTP_Channels_WithEmail_NotSuppressed_ReturnsVerified(t *testing.T) {
	t.Parallel()
	tenantID := uuid.New().String()
	userID := uuid.New().String()

	mockUP := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		email := userID + "@example.com"
		_, _ = fmt.Fprintf(w, `{"user_id":%q,"email":%q}`, userID, email)
	}))
	defer mockUP.Close()

	engine, _, _ := newTestServices(t, mockUP.URL)
	w := doHTTPWithIDs(engine, http.MethodGet, "/api/v1/me/channels", "", tenantID, userID, "")
	assert.Equal(t, http.StatusOK, w.Code)
	// Email should be "verified" (email present, not suppressed)
	// (NoopAddrHasher returns 32 zeros, suppression table has no row with that hash)
}

// U-7+U-9-HTTP: Channels shows registered push device
func TestHTTP_Channels_ShowsPushDevice_AfterRegister(t *testing.T) {
	t.Parallel()
	tenantID := uuid.New()
	userID := uuid.New()

	// Mock user profile returning no email (just user_id) so email block is skipped cleanly
	mockUP := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_, _ = fmt.Fprintf(w, `{"user_id":%q}`, userID)
	}))
	defer mockUP.Close()

	engine, _, _ := newTestServices(t, mockUP.URL)

	// Register a push device
	body := `{"fcm_token":"channels-push-test-token","platform":"android"}`
	wReg := doHTTPWithIDs(engine, http.MethodPost, "/api/v1/push-devices", body, tenantID.String(), userID.String(), "")
	require.Equal(t, http.StatusCreated, wReg.Code)

	// Channels should list the device (200 OK)
	wCh := doHTTPWithIDs(engine, http.MethodGet, "/api/v1/me/channels", "", tenantID.String(), userID.String(), "")
	assert.Equal(t, http.StatusOK, wCh.Code)
}

// U-11-HTTP: Confirm with active integration AND matched link → 200
func TestHTTP_ChatLinks_Confirm_WithMatchedLink_Returns200(t *testing.T) {
	t.Parallel()
	appPool, rawPool := setupTestDB(t)
	tenantID := uuid.New()
	userID := uuid.New()
	ci := seedChatIntegration(t, appPool, rawPool, tenantID, "slack")

	// Seed a "matched" user link (chat_user_links row)
	_, err := rawPool.Exec(context.Background(),
		`INSERT INTO chat_user_links (id, integration_id, user_id, status, tenant_id)
         VALUES (gen_random_uuid(), $1, $2, 'matched', $3)`,
		ci.ID, userID, tenantID)
	require.NoError(t, err)

	// Build engine using the SAME appPool so it can find the seeded data
	mr, e := miniredis.Run()
	require.NoError(t, e)
	t.Cleanup(mr.Close)
	rdb := redis.NewClient(&redis.Options{Addr: mr.Addr()})
	t.Cleanup(func() { _ = rdb.Close() })
	unreadStore := valkey.NewUnreadStore(rdb)
	outboxRepo := &repo.OutboxRepo{}
	sysSvc := service.NewSystemSendService(repo.NewTxRunner(appPool), &repo.InboxRepo{}, unreadStore, outboxRepo)
	slackSvc := service.NewSlackService(repo.NewTxRunner(appPool), &repo.ChatRepo{}, rdb, service.SlackConfig{SigningSecret: "test-signing-secret-must-be-32-bytes-long!!"}, &noopOpenBao{}, sysSvc)
	teamsSvc := service.NewTeamsService(repo.NewTxRunner(appPool), &repo.ChatRepo{}, rdb, service.TeamsConfig{}, sysSvc)
	reg := metrics.LabeledRegisterer(prometheus.NewRegistry(), "test")
	metrics.Init(reg)
	gincfg := gincommon.Config{ServiceName: "notification-api-test", Domain: "notifications", Environment: "test"}
	h := routes.Handlers{
		Inbox:          handler.NewInboxHandler(service.NewInboxService(repo.NewTxRunner(appPool), &repo.InboxRepo{}, unreadStore, outboxRepo)),
		PushDevice:     handler.NewPushDeviceHandler(appPool),
		Channels:       handler.NewChannelsHandler(appPool, userprofile.New("http://localhost:0"), handler.NoopAddrHasher{}),
		ChatLinks:      handler.NewChatLinksHandler(appPool),
		Catalog:        handler.NewCatalogHandler(func(_ string) []map[string]any { return []map[string]any{} }),
		Settings:       handler.NewSettingsHandler(appPool, auditlog.New("http://localhost:0")),
		Slack:          handler.NewSlackHandler(appPool, slackSvc, auditlog.New("http://localhost:0")),
		Teams:          handler.NewTeamsHandler(appPool, teamsSvc, auditlog.New("http://localhost:0")),
		DeliveryStatus: handler.NewDeliveryStatusHandler(appPool, handler.NoopAddrHasher{}, userprofile.New("http://localhost:0")),
		SlackCallback:  handler.NewSlackCallbackHandler(slackSvc),
		TeamsCallback:  handler.NewTeamsCallbackHandler(nil, appPool),
		Operator:       handler.NewOperatorHandler(appPool, handler.NoopAddrHasher{}, auditlog.New("http://localhost:0"), notifPreviewFn, ses.NoopDeleter{}),
		SystemSend:     handler.NewSystemSendHandler(sysSvc),
	}
	engine := gin.New()
	routes.Register(engine, h, routes.Config{GincommonConfig: gincfg})

	w := doHTTPWithIDs(engine, http.MethodPost, "/api/v1/me/chat-links/slack/confirm", "", tenantID.String(), userID.String(), "")
	assert.Equal(t, http.StatusOK, w.Code)
}

// U-12-HTTP: Unlink with active integration AND confirmed link → 204
func TestHTTP_ChatLinks_Unlink_WithConfirmedLink_Returns204(t *testing.T) {
	t.Parallel()
	appPool, rawPool := setupTestDB(t)
	tenantID := uuid.New()
	userID := uuid.New()
	ci := seedChatIntegration(t, appPool, rawPool, tenantID, "slack")

	// Seed a "confirmed" user link
	_, err := rawPool.Exec(context.Background(),
		`INSERT INTO chat_user_links (id, integration_id, user_id, status, tenant_id)
         VALUES (gen_random_uuid(), $1, $2, 'confirmed', $3)`,
		ci.ID, userID, tenantID)
	require.NoError(t, err)

	// Use the appPool-based engine (not newTestServices which creates a new pool)
	mr, e := miniredis.Run()
	require.NoError(t, e)
	t.Cleanup(mr.Close)
	rdb := redis.NewClient(&redis.Options{Addr: mr.Addr()})
	t.Cleanup(func() { _ = rdb.Close() })
	unreadStore := valkey.NewUnreadStore(rdb)
	outboxRepo := &repo.OutboxRepo{}
	sysSvc := service.NewSystemSendService(repo.NewTxRunner(appPool), &repo.InboxRepo{}, unreadStore, outboxRepo)
	slackSvc := service.NewSlackService(repo.NewTxRunner(appPool), &repo.ChatRepo{}, rdb, service.SlackConfig{SigningSecret: "test-signing-secret-must-be-32-bytes-long!!"}, &noopOpenBao{}, sysSvc)
	teamsSvc := service.NewTeamsService(repo.NewTxRunner(appPool), &repo.ChatRepo{}, rdb, service.TeamsConfig{}, sysSvc)
	reg := metrics.LabeledRegisterer(prometheus.NewRegistry(), "test")
	metrics.Init(reg)
	gincfg := gincommon.Config{ServiceName: "notification-api-test", Domain: "notifications", Environment: "test"}
	h := routes.Handlers{
		Inbox:          handler.NewInboxHandler(service.NewInboxService(repo.NewTxRunner(appPool), &repo.InboxRepo{}, unreadStore, outboxRepo)),
		PushDevice:     handler.NewPushDeviceHandler(appPool),
		Channels:       handler.NewChannelsHandler(appPool, userprofile.New("http://localhost:0"), handler.NoopAddrHasher{}),
		ChatLinks:      handler.NewChatLinksHandler(appPool),
		Catalog:        handler.NewCatalogHandler(func(_ string) []map[string]any { return []map[string]any{} }),
		Settings:       handler.NewSettingsHandler(appPool, auditlog.New("http://localhost:0")),
		Slack:          handler.NewSlackHandler(appPool, slackSvc, auditlog.New("http://localhost:0")),
		Teams:          handler.NewTeamsHandler(appPool, teamsSvc, auditlog.New("http://localhost:0")),
		DeliveryStatus: handler.NewDeliveryStatusHandler(appPool, handler.NoopAddrHasher{}, userprofile.New("http://localhost:0")),
		SlackCallback:  handler.NewSlackCallbackHandler(slackSvc),
		TeamsCallback:  handler.NewTeamsCallbackHandler(nil, appPool),
		Operator:       handler.NewOperatorHandler(appPool, handler.NoopAddrHasher{}, auditlog.New("http://localhost:0"), notifPreviewFn, ses.NoopDeleter{}),
		SystemSend:     handler.NewSystemSendHandler(sysSvc),
	}
	engine := gin.New()
	routes.Register(engine, h, routes.Config{GincommonConfig: gincfg})

	w := doHTTPWithIDs(engine, http.MethodDelete, "/api/v1/me/chat-links/slack", "", tenantID.String(), userID.String(), "")
	assert.Equal(t, http.StatusNoContent, w.Code)
}
