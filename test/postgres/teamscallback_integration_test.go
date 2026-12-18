//go:build postgres

// teamscallback_integration_test.go — HandleMessage integration tests (CB-2).
// Uses a real RSA key pair + pre-loaded Validator to bypass Bot Framework JWT network calls.
package postgres_test

import (
	"bytes"
	"crypto/rand"
	"crypto/rsa"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/BCBP-SOLUTIONS-FZC-LLC/notification-api/internal/adapter/inbound/botframework"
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
	"github.com/golang-jwt/jwt/v5"
	"github.com/google/uuid"
	"github.com/prometheus/client_golang/prometheus"
	"github.com/redis/go-redis/v9"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

const (
	testBotAppID = "test-teams-bot-app-id"
	testKid      = "test-key-id"
	testIssuer   = "https://api.botframework.com"
)

// buildTestJWT creates a signed RS256 JWT for use in Bot Framework callback tests.
func buildTestJWT(t *testing.T, privateKey *rsa.PrivateKey, kid, iss, aud string, exp time.Time) string {
	t.Helper()
	tok := jwt.NewWithClaims(jwt.SigningMethodRS256, jwt.MapClaims{
		"iss": iss,
		"aud": jwt.ClaimStrings{aud},
		"exp": jwt.NewNumericDate(exp),
		"iat": jwt.NewNumericDate(time.Now().Add(-time.Second)),
		"nbf": jwt.NewNumericDate(time.Now().Add(-time.Second)),
	})
	tok.Header["kid"] = kid
	signed, err := tok.SignedString(privateKey)
	require.NoError(t, err)
	return signed
}

// buildTeamsCallbackEngine creates a full gin engine with a real Validator (pre-loaded keys).
func buildTeamsCallbackEngine(t testing.TB, validator *botframework.Validator) (*gin.Engine, *miniredis.Miniredis) {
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
		TeamsCallback:  handler.NewTeamsCallbackHandler(validator, appPool),
		Operator:       handler.NewOperatorHandler(appPool, handler.NoopAddrHasher{}, auditlog.New("http://localhost:0"), notifPreviewFn, ses.NoopDeleter{}),
		SystemSend:     handler.NewSystemSendHandler(sysSvc),
	}
	engine := gin.New()
	routes.Register(engine, h, routes.Config{GincommonConfig: gincfg})
	return engine, mr
}

// CB-2-HTTP: HandleMessage with valid JWT + message activity → 200
func TestHTTP_TeamsCallback_HandleMessage_ValidJWT_MessageActivity_Returns200(t *testing.T) {
	t.Parallel()
	privateKey, err := rsa.GenerateKey(rand.Reader, 2048)
	require.NoError(t, err)

	validator := botframework.NewTestValidatorWithKey(testBotAppID, testKid, &privateKey.PublicKey)
	engine, _ := buildTeamsCallbackEngine(t, validator)

	tokenStr := buildTestJWT(t, privateKey, testKid, testIssuer, testBotAppID, time.Now().Add(time.Hour))
	activity := map[string]any{
		"type": "message",
		"id":   uuid.New().String(),
		"from": map[string]any{
			"id":          "user-123",
			"aadObjectId": uuid.New().String(),
			"name":        "Test User",
		},
		"conversation": map[string]any{
			"id":       "conv-123",
			"tenantId": uuid.New().String(),
		},
		"channelId":  "msteams",
		"serviceUrl": "https://smba.trafficmanager.net/amer/",
	}
	body, _ := json.Marshal(activity)

	req := httptest.NewRequest(http.MethodPost, "/hooks/teams/messages", bytes.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Authorization", "Bearer "+tokenStr)
	w := httptest.NewRecorder()
	engine.ServeHTTP(w, req)
	assert.Equal(t, http.StatusOK, w.Code)
}

// CB-2-HTTP: HandleMessage with valid JWT + conversationUpdate → storeConversationRef (best-effort) + 200
func TestHTTP_TeamsCallback_HandleMessage_ConversationUpdate_Returns200(t *testing.T) {
	t.Parallel()
	privateKey, err := rsa.GenerateKey(rand.Reader, 2048)
	require.NoError(t, err)
	validator := botframework.NewTestValidatorWithKey(testBotAppID, testKid, &privateKey.PublicKey)
	engine, _ := buildTeamsCallbackEngine(t, validator)

	tokenStr := buildTestJWT(t, privateKey, testKid, testIssuer, testBotAppID, time.Now().Add(time.Hour))
	activity := map[string]any{
		"type": "conversationUpdate",
		"id":   uuid.New().String(),
		"from": map[string]any{
			"id":          "aad-obj-123",
			"aadObjectId": uuid.New().String(), // triggers storeConversationRef
			"name":        "Test User",
		},
		"conversation": map[string]any{
			"id":               "19:aabb@thread.tacv2",
			"tenantId":         uuid.New().String(), // random entra tenant → not found (best-effort)
			"conversationType": "personal",
		},
		"channelId":  "msteams",
		"serviceUrl": "https://smba.trafficmanager.net/amer/",
		"bot": map[string]any{
			"id":   testBotAppID,
			"name": "Test Bot",
		},
	}
	body, _ := json.Marshal(activity)

	req := httptest.NewRequest(http.MethodPost, "/hooks/teams/messages", bytes.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Authorization", "Bearer "+tokenStr)
	w := httptest.NewRecorder()
	engine.ServeHTTP(w, req)
	// Always 200 — Bot Framework requires 200 even on best-effort errors.
	assert.Equal(t, http.StatusOK, w.Code)
}

// CB-2-HTTP: HandleMessage with valid JWT + invalid JSON body → 200 (Bot Framework requires 200)
func TestHTTP_TeamsCallback_HandleMessage_ValidJWT_InvalidBody_Returns200(t *testing.T) {
	t.Parallel()
	privateKey, err := rsa.GenerateKey(rand.Reader, 2048)
	require.NoError(t, err)
	validator := botframework.NewTestValidatorWithKey(testBotAppID, testKid, &privateKey.PublicKey)
	engine, _ := buildTeamsCallbackEngine(t, validator)

	tokenStr := buildTestJWT(t, privateKey, testKid, testIssuer, testBotAppID, time.Now().Add(time.Hour))
	req := httptest.NewRequest(http.MethodPost, "/hooks/teams/messages", bytes.NewReader([]byte("not-valid-json")))
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Authorization", "Bearer "+tokenStr)
	w := httptest.NewRecorder()
	engine.ServeHTTP(w, req)
	assert.Equal(t, http.StatusOK, w.Code)
}
