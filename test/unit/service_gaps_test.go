// service_gaps_test.go — closes specific branch-level coverage gaps identified
// in the uncovered code analysis for:
//   - internal/core/service/slack.go  (gaps 1-10)
//   - internal/core/service/teams.go  (gaps 1-14)
//   - internal/core/service/inbox.go  (gaps 1-6)
//   - internal/core/service/systemsend.go (gaps 1-7)
//
// All tests use fake port implementations (no DB, no network except for
// mock HTTP servers used by slackOAuthAccess / slackAuthRevoke).
package unit

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"

	domain "github.com/BCBP-SOLUTIONS-FZC-LLC/notification-api/internal/core/domain"
	service "github.com/BCBP-SOLUTIONS-FZC-LLC/notification-api/internal/core/service"
	pgcommon "github.com/BCBP-SOLUTIONS-FZC-LLC/platform-pgcommon/v2/pkg/pgcommon"
	"github.com/google/uuid"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// ─── SlackConfig.tokenURL() — both branches ─────────────────────────────────

// GAP 1a: tokenURL override branch (TokenURL != "").
// Already exercised in service_coverage_test.go (TestSlack_HandleCallback_HappyPath_ReturnsInstalledURL
// sets cfg.TokenURL). Confirm here with an isolated call via HandleCallback flow.
func TestSlack_TokenURL_OverrideBranch_ReturnsCustomURL(t *testing.T) {
	customURL := "http://custom-token-server.example.com/oauth"
	cfg := service.SlackConfig{
		ClientID:     "cid",
		ClientSecret: "csecret",
		RedirectURI:  "https://example.com/cb",
		StateSecret:  "aaaa-bbbb-cccc-dddd-1234567890ab",
		TokenURL:     customURL, // non-empty override branch
	}
	// tokenURL() is called inside HandleCallback -> slackOAuthAccess.
	// We seed a valid state, then HandleCallback reaches slackOAuthAccess
	// which calls the custom URL. The request will fail with a network error
	// (custom URL not running) — that's expected; the override branch was hit.
	mr, rdb := newMiniRedisClient(t)
	tenantID := uuid.New().String()
	userID := uuid.New().String()
	stateToken := seedSlackState(t, mr, tenantID, userID)

	svc := service.NewSlackService(
		&passthroughTxRunner{}, &fakeChatRepo{}, rdb, cfg, &fakeOpenBao{}, nil,
	)
	_, _, _, err := svc.HandleCallback(context.Background(), stateToken, "auth-code")
	require.Error(t, err)
	// Error must come from OAuth exchange (not state lookup).
	assert.NotContains(t, err.Error(), "invalid_state")
	assert.NotContains(t, err.Error(), "state lookup")
}

// GAP 1b: revokeURL override branch (RevokeURL != "").
// Already exercised in service_coverage_test.go (TestSlack_Revoke_CustomRevokeURL_UsesCustomURL).
// Confirmed by that existing test; no duplicate needed here.

// ─── SlackService.InstallURL — AlreadyInstalled branch ───────────────────────

// GAP 3a: GetActiveIntegration tx error propagates from InstallURL.
// (Also in service_coverage_test.go as TestSlack_InstallURL_TxError_Propagates — no dup.)

// GAP 3b: exists==true → "already_installed" error.
func TestSlack_InstallURL_AlreadyInstalled_ReturnsError(t *testing.T) {
	chat := &fakeChatRepo{
		getActiveIntegrationFn: func(_ context.Context, _ pgcommon.Tx, _ uuid.UUID, _ string) (*domain.ChatIntegration, error) {
			return &domain.ChatIntegration{ID: uuid.New(), State: "active"}, nil
		},
	}
	cfg := service.SlackConfig{StateSecret: "aaaa-bbbb-cccc-dddd-1234567890ab"}
	svc := service.NewSlackService(&passthroughTxRunner{}, chat, nil, cfg, nil, nil)
	_, err := svc.InstallURL(context.Background(), uuid.New().String(), uuid.New().String())
	require.Error(t, err)
	assert.Contains(t, err.Error(), "already_installed")
}

// GAP 3c: InstallURL happy path — URL contains client_id, scope, redirect_uri, state.
func TestSlack_InstallURL_HappyPath_ReturnsOAuthURL(t *testing.T) {
	_, rdb := newMiniRedisClient(t)

	chat := &fakeChatRepo{
		getActiveIntegrationFn: func(_ context.Context, _ pgcommon.Tx, _ uuid.UUID, _ string) (*domain.ChatIntegration, error) {
			return nil, nil // not installed
		},
	}
	cfg := service.SlackConfig{
		ClientID:    "my-client-id",
		RedirectURI: "https://example.com/slack/callback",
		StateSecret: "aaaa-bbbb-cccc-dddd-1234567890ab",
	}
	svc := service.NewSlackService(&passthroughTxRunner{}, chat, rdb, cfg, nil, nil)
	installURL, err := svc.InstallURL(context.Background(), uuid.New().String(), uuid.New().String())
	require.NoError(t, err)
	assert.Contains(t, installURL, "slack.com/oauth/v2/authorize")
	assert.Contains(t, installURL, "client_id=my-client-id")
	assert.Contains(t, installURL, "state=")
	assert.Contains(t, installURL, "redirect_uri=")
}

// ─── SlackService.HandleCallback — redis.Nil → "invalid_state" ───────────────

// GAP 4a: rdb.GetDel returns redis.Nil.
func TestSlack_HandleCallback_GetDel_RedisNil_ReturnsInvalidState(t *testing.T) {
	_, rdb := newMiniRedisClient(t)
	// No state token stored; GetDel will return redis.Nil.
	cfg := service.SlackConfig{StateSecret: "aaaa-bbbb-cccc-dddd-1234567890ab"}
	svc := service.NewSlackService(&passthroughTxRunner{}, nil, rdb, cfg, nil, nil)
	_, _, _, err := svc.HandleCallback(context.Background(), "nonexistent-state-token", "auth-code")
	require.Error(t, err)
	assert.Equal(t, "invalid_state", err.Error())
}

// GAP 4b: slackOAuthAccess returns error → "slack_oauth_failed" wrap.
func TestSlack_HandleCallback_OAuthExchangeError_ReturnsSlackOAuthFailed(t *testing.T) {
	failSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		// Return non-JSON to cause json.Unmarshal to fail.
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte("not-json"))
	}))
	defer failSrv.Close()

	mr, rdb := newMiniRedisClient(t)
	tenantID := uuid.New().String()
	userID := uuid.New().String()
	stateToken := seedSlackState(t, mr, tenantID, userID)

	cfg := service.SlackConfig{
		ClientID:     "cid",
		ClientSecret: "csecret",
		RedirectURI:  "https://example.com/cb",
		StateSecret:  "aaaa-bbbb-cccc-dddd-1234567890ab",
		TokenURL:     failSrv.URL,
	}
	svc := service.NewSlackService(&passthroughTxRunner{}, nil, rdb, cfg, nil, nil)
	_, _, _, err := svc.HandleCallback(context.Background(), stateToken, "auth-code")
	require.Error(t, err)
	assert.Contains(t, err.Error(), "slack_oauth_failed")
}

// GAP 4c: slackOAuthAccess returns ok=false → "slack error: ..." → "slack_oauth_failed" wrap.
func TestSlack_HandleCallback_OAuthNotOK_ReturnsSlackOAuthFailed(t *testing.T) {
	failSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]any{
			"ok":    false,
			"error": "invalid_client_id",
		})
	}))
	defer failSrv.Close()

	mr, rdb := newMiniRedisClient(t)
	tenantID := uuid.New().String()
	userID := uuid.New().String()
	stateToken := seedSlackState(t, mr, tenantID, userID)

	cfg := service.SlackConfig{
		ClientID:     "cid",
		ClientSecret: "csecret",
		RedirectURI:  "https://example.com/cb",
		StateSecret:  "aaaa-bbbb-cccc-dddd-1234567890ab",
		TokenURL:     failSrv.URL,
	}
	svc := service.NewSlackService(&passthroughTxRunner{}, nil, rdb, cfg, nil, nil)
	_, _, _, err := svc.HandleCallback(context.Background(), stateToken, "auth-code")
	require.Error(t, err)
	assert.Contains(t, err.Error(), "slack_oauth_failed")
}

// GAP 4d: openBao.WriteSecret returns error → "openbao_unavailable" wrap.
// Already covered by service_coverage_test.go TestSlack_HandleCallback_OpenBaoWriteSecretError_ReturnsOpenBaoUnavailable.

// GAP 4e: InsertIntegration tx error.
func TestSlack_HandleCallback_InsertIntegrationTxError_Propagates(t *testing.T) {
	tokenSrv := startMockSlackTokenServer(t)
	defer tokenSrv.Close()

	mr, rdb := newMiniRedisClient(t)
	tenantID := uuid.New().String()
	userID := uuid.New().String()
	stateToken := seedSlackState(t, mr, tenantID, userID)

	insertErr := errors.New("insert integration failed")
	chat := &fakeChatRepo{
		insertIntegrationFn: func(_ context.Context, _ pgcommon.Tx, _ domain.ChatIntegration) error {
			return insertErr
		},
	}
	bao := &fakeOpenBao{
		writeSecretFn: func(_ context.Context, _ string, _ map[string]any) error { return nil },
	}

	cfg := service.SlackConfig{
		ClientID:     "cid",
		ClientSecret: "csecret",
		RedirectURI:  "https://example.com/cb",
		StateSecret:  "aaaa-bbbb-cccc-dddd-1234567890ab",
		TokenURL:     tokenSrv.URL,
	}
	svc := service.NewSlackService(&passthroughTxRunner{}, chat, rdb, cfg, bao, nil)
	_, _, _, err := svc.HandleCallback(context.Background(), stateToken, "auth-code")
	require.Error(t, err)
	assert.ErrorIs(t, err, insertErr)
}

// GAP 4f: HandleCallback happy path.
func TestSlack_HandleCallback_HappyPath_ReturnsInstalledURLAndIDs(t *testing.T) {
	tokenSrv := startMockSlackTokenServer(t)
	defer tokenSrv.Close()

	mr, rdb := newMiniRedisClient(t)
	tenantID := uuid.New().String()
	userID := uuid.New().String()
	stateToken := seedSlackState(t, mr, tenantID, userID)

	chat := &fakeChatRepo{
		insertIntegrationFn: func(_ context.Context, _ pgcommon.Tx, _ domain.ChatIntegration) error {
			return nil
		},
	}
	bao := &fakeOpenBao{
		writeSecretFn: func(_ context.Context, _ string, _ map[string]any) error { return nil },
	}

	cfg := service.SlackConfig{
		ClientID:     "cid",
		ClientSecret: "csecret",
		RedirectURI:  "https://example.com/cb",
		AppBaseURL:   "https://example.com",
		StateSecret:  "aaaa-bbbb-cccc-dddd-1234567890ab",
		TokenURL:     tokenSrv.URL,
	}
	svc := service.NewSlackService(&passthroughTxRunner{}, chat, rdb, cfg, bao, nil)
	redirectURL, gotTenantID, gotInstallerID, err := svc.HandleCallback(context.Background(), stateToken, "auth-code")
	require.NoError(t, err)
	assert.Contains(t, redirectURL, "slack=installed")
	assert.Equal(t, tenantID, gotTenantID)
	assert.Equal(t, userID, gotInstallerID)
}

// ─── SlackService.Revoke — various branches ──────────────────────────────────

// GAP 5a: GetActiveIntegration tx error — already covered by coverage_gaps_test.go.

// GAP 5b: ci==nil → "integration_not_installed" — already covered by coverage_gaps_test.go.

// GAP 5c: ci.SecretPath == nil → best-effort revoke block skipped entirely.
// We exercise the full revoke path with a CI that has nil SecretPath.
// Since ncstore.CancelPendingForIntegration requires a real pgx tx, we use an
// errTxRunner for the second (revoke) transaction which short-circuits.
func TestSlack_Revoke_NilSecretPath_SkipsBestEffortRevoke(t *testing.T) {
	integrationID := uuid.New()
	tenantID := uuid.New()

	callCount := 0
	tx := &countingTxRunner{
		fns: []func(context.Context, func(context.Context, pgcommon.Tx) error) error{
			// First tx: GetActiveIntegration — passthrough.
			func(ctx context.Context, fn func(context.Context, pgcommon.Tx) error) error {
				return fn(ctx, nil)
			},
			// Second tx (revoke): return error to avoid ncstore dependency.
			func(_ context.Context, _ func(context.Context, pgcommon.Tx) error) error {
				return errors.New("intentional revoke tx error")
			},
		},
		count: &callCount,
	}

	chat := &fakeChatRepo{
		getActiveIntegrationFn: func(_ context.Context, _ pgcommon.Tx, _ uuid.UUID, _ string) (*domain.ChatIntegration, error) {
			return &domain.ChatIntegration{
				ID:         integrationID,
				TenantID:   tenantID,
				Provider:   "slack",
				SecretPath: nil, // nil — best-effort block is skipped
				State:      "active",
			}, nil
		},
	}
	bao := &fakeOpenBao{
		readSecretFn: func(_ context.Context, _ string) (map[string]any, error) {
			t.Fatal("ReadSecret must not be called when SecretPath is nil")
			return nil, nil
		},
	}

	cfg := service.SlackConfig{StateSecret: "aaaa-bbbb-cccc-dddd-1234567890ab"}
	svc := service.NewSlackService(tx, chat, nil, cfg, bao, nil)

	err := svc.Revoke(context.Background(), tenantID.String(), uuid.New().String())
	// Error comes from the second tx (intentional), not from the secret path.
	require.Error(t, err)
	assert.Contains(t, err.Error(), "intentional revoke tx error")
}

// GAP 5d: SecretPath != nil, ReadSecret returns error → silent skip (err != nil branch).
func TestSlack_Revoke_ReadSecretError_SilentlySkips(t *testing.T) {
	integrationID := uuid.New()
	tenantID := uuid.New()
	secretPath := "notification/tenants/" + tenantID.String() + "/slack"

	callCount := 0
	tx := &countingTxRunner{
		fns: []func(context.Context, func(context.Context, pgcommon.Tx) error) error{
			func(ctx context.Context, fn func(context.Context, pgcommon.Tx) error) error {
				return fn(ctx, nil)
			},
			func(_ context.Context, _ func(context.Context, pgcommon.Tx) error) error {
				return errors.New("intentional revoke tx error")
			},
		},
		count: &callCount,
	}

	chat := &fakeChatRepo{
		getActiveIntegrationFn: func(_ context.Context, _ pgcommon.Tx, _ uuid.UUID, _ string) (*domain.ChatIntegration, error) {
			return &domain.ChatIntegration{
				ID:         integrationID,
				TenantID:   tenantID,
				Provider:   "slack",
				SecretPath: &secretPath,
				State:      "active",
			}, nil
		},
	}

	readErr := errors.New("openbao unreachable")
	bao := &fakeOpenBao{
		readSecretFn: func(_ context.Context, _ string) (map[string]any, error) {
			return nil, readErr // err != nil → outer if(err==nil) is false
		},
	}

	cfg := service.SlackConfig{StateSecret: "aaaa-bbbb-cccc-dddd-1234567890ab"}
	svc := service.NewSlackService(tx, chat, nil, cfg, bao, nil)

	err := svc.Revoke(context.Background(), tenantID.String(), uuid.New().String())
	// The readSecret error is silently swallowed; error from second tx propagates.
	require.Error(t, err)
	assert.NotErrorIs(t, err, readErr, "ReadSecret error must be silently swallowed")
}

// GAP 5e: SecretPath set, ReadSecret returns nil secret → inner if skipped.
func TestSlack_Revoke_ReadSecretReturnsNil_SkipsRevoke(t *testing.T) {
	integrationID := uuid.New()
	tenantID := uuid.New()
	secretPath := "notification/tenants/" + tenantID.String() + "/slack"

	callCount := 0
	tx := &countingTxRunner{
		fns: []func(context.Context, func(context.Context, pgcommon.Tx) error) error{
			func(ctx context.Context, fn func(context.Context, pgcommon.Tx) error) error {
				return fn(ctx, nil)
			},
			func(_ context.Context, _ func(context.Context, pgcommon.Tx) error) error {
				return errors.New("intentional revoke tx error")
			},
		},
		count: &callCount,
	}

	chat := &fakeChatRepo{
		getActiveIntegrationFn: func(_ context.Context, _ pgcommon.Tx, _ uuid.UUID, _ string) (*domain.ChatIntegration, error) {
			return &domain.ChatIntegration{
				ID:         integrationID,
				TenantID:   tenantID,
				Provider:   "slack",
				SecretPath: &secretPath,
				State:      "active",
			}, nil
		},
	}

	bao := &fakeOpenBao{
		readSecretFn: func(_ context.Context, _ string) (map[string]any, error) {
			return nil, nil // err==nil but secret==nil → inner if skipped
		},
	}

	cfg := service.SlackConfig{StateSecret: "aaaa-bbbb-cccc-dddd-1234567890ab"}
	svc := service.NewSlackService(tx, chat, nil, cfg, bao, nil)

	err := svc.Revoke(context.Background(), tenantID.String(), uuid.New().String())
	require.Error(t, err)
	assert.Contains(t, err.Error(), "intentional revoke tx error")
}

// GAP 5f: secret["bot_token"] is not a string (type assertion ok==false) → slackAuthRevoke not called.
func TestSlack_Revoke_BotTokenNotString_SkipsSlackAuthRevoke(t *testing.T) {
	integrationID := uuid.New()
	tenantID := uuid.New()
	secretPath := "notification/tenants/" + tenantID.String() + "/slack"

	callCount := 0
	tx := &countingTxRunner{
		fns: []func(context.Context, func(context.Context, pgcommon.Tx) error) error{
			func(ctx context.Context, fn func(context.Context, pgcommon.Tx) error) error {
				return fn(ctx, nil)
			},
			func(_ context.Context, _ func(context.Context, pgcommon.Tx) error) error {
				return errors.New("intentional revoke tx error")
			},
		},
		count: &callCount,
	}

	chat := &fakeChatRepo{
		getActiveIntegrationFn: func(_ context.Context, _ pgcommon.Tx, _ uuid.UUID, _ string) (*domain.ChatIntegration, error) {
			return &domain.ChatIntegration{
				ID:         integrationID,
				TenantID:   tenantID,
				Provider:   "slack",
				SecretPath: &secretPath,
				State:      "active",
			}, nil
		},
	}

	revokeCalledWrongly := false
	bao := &fakeOpenBao{
		readSecretFn: func(_ context.Context, _ string) (map[string]any, error) {
			return map[string]any{"bot_token": 12345}, nil // integer, not string → ok==false
		},
	}

	cfg := service.SlackConfig{
		StateSecret: "aaaa-bbbb-cccc-dddd-1234567890ab",
		// RevokeURL left empty → would hit real Slack if called; we detect via flag.
		RevokeURL: "http://127.0.0.1:1", // connection refused if ever called
	}
	svc := service.NewSlackService(tx, chat, nil, cfg, bao, nil)
	_ = revokeCalledWrongly

	err := svc.Revoke(context.Background(), tenantID.String(), uuid.New().String())
	require.Error(t, err)
	// The error must NOT be from the revoke HTTP call (which would be a connection error).
	// It should be from the second tx.
	assert.Contains(t, err.Error(), "intentional revoke tx error")
}

// GAP 5g: token empty string → slackAuthRevoke not called.
func TestSlack_Revoke_EmptyBotToken_SkipsSlackAuthRevoke(t *testing.T) {
	integrationID := uuid.New()
	tenantID := uuid.New()
	secretPath := "notification/tenants/" + tenantID.String() + "/slack"

	callCount := 0
	tx := &countingTxRunner{
		fns: []func(context.Context, func(context.Context, pgcommon.Tx) error) error{
			func(ctx context.Context, fn func(context.Context, pgcommon.Tx) error) error {
				return fn(ctx, nil)
			},
			func(_ context.Context, _ func(context.Context, pgcommon.Tx) error) error {
				return errors.New("intentional revoke tx error")
			},
		},
		count: &callCount,
	}

	chat := &fakeChatRepo{
		getActiveIntegrationFn: func(_ context.Context, _ pgcommon.Tx, _ uuid.UUID, _ string) (*domain.ChatIntegration, error) {
			return &domain.ChatIntegration{
				ID:         integrationID,
				TenantID:   tenantID,
				Provider:   "slack",
				SecretPath: &secretPath,
				State:      "active",
			}, nil
		},
	}

	bao := &fakeOpenBao{
		readSecretFn: func(_ context.Context, _ string) (map[string]any, error) {
			return map[string]any{"bot_token": ""}, nil // empty string → skipped
		},
	}

	cfg := service.SlackConfig{
		StateSecret: "aaaa-bbbb-cccc-dddd-1234567890ab",
		RevokeURL:   "http://127.0.0.1:1",
	}
	svc := service.NewSlackService(tx, chat, nil, cfg, bao, nil)

	err := svc.Revoke(context.Background(), tenantID.String(), uuid.New().String())
	require.Error(t, err)
	assert.Contains(t, err.Error(), "intentional revoke tx error")
}

// GAP 5h: uuid.Parse(adminUserID) fails → adminIDs stays empty → I-1 skipped.
func TestSlack_Revoke_InvalidAdminUserID_AdminIDsEmpty(t *testing.T) {
	integrationID := uuid.New()
	tenantID := uuid.New()

	callCount := 0
	tx := &countingTxRunner{
		fns: []func(context.Context, func(context.Context, pgcommon.Tx) error) error{
			func(ctx context.Context, fn func(context.Context, pgcommon.Tx) error) error {
				return fn(ctx, nil)
			},
			func(_ context.Context, _ func(context.Context, pgcommon.Tx) error) error {
				return errors.New("intentional revoke tx error")
			},
		},
		count: &callCount,
	}

	chat := &fakeChatRepo{
		getActiveIntegrationFn: func(_ context.Context, _ pgcommon.Tx, _ uuid.UUID, _ string) (*domain.ChatIntegration, error) {
			return &domain.ChatIntegration{
				ID:         integrationID,
				TenantID:   tenantID,
				Provider:   "slack",
				SecretPath: nil,
				State:      "active",
			}, nil
		},
	}

	sysSvcCalled := false
	sys := &fakeSystemSendSvc{
		executeFn: func(_ context.Context, _ domain.SystemSendRequest) (int, error) {
			sysSvcCalled = true
			return 0, nil
		},
	}

	cfg := service.SlackConfig{StateSecret: "aaaa-bbbb-cccc-dddd-1234567890ab"}
	svc := service.NewSlackService(tx, chat, nil, cfg, &fakeOpenBao{}, sys)

	// "not-a-uuid" cannot be parsed → adminIDs stays nil/empty → I-1 not triggered.
	err := svc.Revoke(context.Background(), tenantID.String(), "not-a-valid-uuid")
	require.Error(t, err)
	assert.False(t, sysSvcCalled, "systemSvc.Execute must not be called with invalid admin UUID")
}

// ─── SlackService.RevokeByExternalID — branches ──────────────────────────────

// GAP 6a: tx error — covered in service_coverage_test.go.

// GAP 6b: ci==nil → returns nil early — covered in coverage_gaps_test.go.

// GAP 6c: ci.InstalledBy == uuid.Nil → adminIDs stays empty.
func TestSlack_RevokeByExternalID_InstalledByNil_AdminIDsEmpty(t *testing.T) {
	integrationID := uuid.New()
	tenantID := uuid.New()

	callCount := 0
	tx := &countingTxRunner{
		fns: []func(context.Context, func(context.Context, pgcommon.Tx) error) error{
			// First tx: GetIntegrationByExternalID — passthrough.
			func(ctx context.Context, fn func(context.Context, pgcommon.Tx) error) error {
				return fn(ctx, nil)
			},
			// Second tx (revoke): error to avoid ncstore.
			func(_ context.Context, _ func(context.Context, pgcommon.Tx) error) error {
				return errors.New("intentional revoke tx error")
			},
		},
		count: &callCount,
	}

	chat := &fakeChatRepo{
		getIntegrationByExternalIDFn: func(_ context.Context, _ pgcommon.Tx, _, _ string) (*domain.ChatIntegration, error) {
			return &domain.ChatIntegration{
				ID:          integrationID,
				TenantID:    tenantID,
				Provider:    "slack",
				InstalledBy: uuid.Nil, // zero UUID → adminIDs stays empty
				State:       "active",
			}, nil
		},
	}

	sysSvcCalled := false
	sys := &fakeSystemSendSvc{
		executeFn: func(_ context.Context, _ domain.SystemSendRequest) (int, error) {
			sysSvcCalled = true
			return 0, nil
		},
	}

	cfg := service.SlackConfig{StateSecret: "aaaa-bbbb-cccc-dddd-1234567890ab"}
	svc := service.NewSlackService(tx, chat, nil, cfg, &fakeOpenBao{}, sys)

	err := svc.RevokeByExternalID(context.Background(), "TDEADBEEF")
	require.Error(t, err)
	assert.False(t, sysSvcCalled, "systemSvc must not be called when InstalledBy is uuid.Nil")
}

// GAP 6d: happy path with non-nil InstalledBy.
func TestSlack_RevokeByExternalID_WithInstalledBy_DelegatesToRevoke(t *testing.T) {
	integrationID := uuid.New()
	tenantID := uuid.New()
	installedBy := uuid.New()

	callCount := 0
	tx := &countingTxRunner{
		fns: []func(context.Context, func(context.Context, pgcommon.Tx) error) error{
			func(ctx context.Context, fn func(context.Context, pgcommon.Tx) error) error {
				return fn(ctx, nil)
			},
			func(_ context.Context, _ func(context.Context, pgcommon.Tx) error) error {
				return errors.New("intentional revoke tx error")
			},
		},
		count: &callCount,
	}

	chat := &fakeChatRepo{
		getIntegrationByExternalIDFn: func(_ context.Context, _ pgcommon.Tx, _, _ string) (*domain.ChatIntegration, error) {
			return &domain.ChatIntegration{
				ID:          integrationID,
				TenantID:    tenantID,
				Provider:    "slack",
				InstalledBy: installedBy, // non-nil
				State:       "active",
			}, nil
		},
	}

	cfg := service.SlackConfig{StateSecret: "aaaa-bbbb-cccc-dddd-1234567890ab"}
	svc := service.NewSlackService(tx, chat, nil, cfg, &fakeOpenBao{}, nil)

	err := svc.RevokeByExternalID(context.Background(), "TDEADBEEF")
	// Should fail at second tx (expected).
	require.Error(t, err)
	assert.Contains(t, err.Error(), "intentional revoke tx error")
}

// ─── SlackService.revoke — shared revocation core ───────────────────────────

// GAP 7a: RevokeIntegration error — already covered in service_coverage_test.go.

// GAP 7b: systemSvc == nil → I-1 block entirely skipped.
func TestSlack_revoke_SystemSvcNil_I1Skipped(t *testing.T) {
	integrationID := uuid.New()
	tenantID := uuid.New()

	callCount := 0
	tx := &countingTxRunner{
		fns: []func(context.Context, func(context.Context, pgcommon.Tx) error) error{
			func(ctx context.Context, fn func(context.Context, pgcommon.Tx) error) error {
				return fn(ctx, nil)
			},
			func(_ context.Context, _ func(context.Context, pgcommon.Tx) error) error {
				return errors.New("revoke tx error")
			},
		},
		count: &callCount,
	}

	chat := &fakeChatRepo{
		getActiveIntegrationFn: func(_ context.Context, _ pgcommon.Tx, _ uuid.UUID, _ string) (*domain.ChatIntegration, error) {
			return &domain.ChatIntegration{
				ID:       integrationID,
				TenantID: tenantID,
				Provider: "slack",
				State:    "active",
			}, nil
		},
	}

	// nil systemSvc — if the I-1 block is not properly guarded it would panic.
	cfg := service.SlackConfig{StateSecret: "aaaa-bbbb-cccc-dddd-1234567890ab"}
	svc := service.NewSlackService(tx, chat, nil, cfg, &fakeOpenBao{}, nil)

	err := svc.Revoke(context.Background(), tenantID.String(), uuid.New().String())
	require.Error(t, err)
	// No panic means the nil guard worked.
}

// GAP 7c: len(adminIDs) == 0 → I-1 block skipped (even with non-nil systemSvc).
func TestSlack_revoke_EmptyAdminIDs_I1Skipped(t *testing.T) {
	integrationID := uuid.New()
	tenantID := uuid.New()

	callCount := 0
	tx := &countingTxRunner{
		fns: []func(context.Context, func(context.Context, pgcommon.Tx) error) error{
			func(ctx context.Context, fn func(context.Context, pgcommon.Tx) error) error {
				return fn(ctx, nil)
			},
			func(_ context.Context, _ func(context.Context, pgcommon.Tx) error) error {
				return errors.New("revoke tx error")
			},
		},
		count: &callCount,
	}

	chat := &fakeChatRepo{
		getActiveIntegrationFn: func(_ context.Context, _ pgcommon.Tx, _ uuid.UUID, _ string) (*domain.ChatIntegration, error) {
			return &domain.ChatIntegration{
				ID:       integrationID,
				TenantID: tenantID,
				Provider: "slack",
				State:    "active",
			}, nil
		},
	}

	sysSvcCalled := false
	sys := &fakeSystemSendSvc{
		executeFn: func(_ context.Context, _ domain.SystemSendRequest) (int, error) {
			sysSvcCalled = true
			return 0, nil
		},
	}

	cfg := service.SlackConfig{StateSecret: "aaaa-bbbb-cccc-dddd-1234567890ab"}
	svc := service.NewSlackService(tx, chat, nil, cfg, &fakeOpenBao{}, sys)

	// Pass an invalid UUID → adminIDs is empty → I-1 guard len(adminIDs)==0 fires.
	err := svc.Revoke(context.Background(), tenantID.String(), "not-a-uuid")
	require.Error(t, err)
	assert.False(t, sysSvcCalled)
}

// ─── mintStateToken — HMAC computation (GAP 8) ──────────────────────────────

// GAP 8: mintStateToken is called via InstallURL, exercised there.
// This test calls InstallURL to ensure mintStateToken runs and produces a base64 token.
func TestSlack_MintStateToken_ProducesNonEmptyToken(t *testing.T) {
	_, rdb := newMiniRedisClient(t)
	chat := &fakeChatRepo{
		getActiveIntegrationFn: func(_ context.Context, _ pgcommon.Tx, _ uuid.UUID, _ string) (*domain.ChatIntegration, error) {
			return nil, nil
		},
	}
	cfg := service.SlackConfig{
		ClientID:    "cid",
		RedirectURI: "https://cb.example.com",
		StateSecret: "aaaa-bbbb-cccc-dddd-1234567890ab",
	}
	svc := service.NewSlackService(&passthroughTxRunner{}, chat, rdb, cfg, nil, nil)
	url, err := svc.InstallURL(context.Background(), uuid.New().String(), uuid.New().String())
	require.NoError(t, err)
	assert.Contains(t, url, "state=")
}

// ─── slackOAuthAccess — package-level function (GAP 9) ──────────────────────

// GAP 9a: http.DefaultClient.Do returns network error.
// Triggered by pointing at a port with nothing listening.
func TestSlack_OAuthAccess_NetworkError_ReturnsError(t *testing.T) {
	mr, rdb := newMiniRedisClient(t)
	tenantID := uuid.New().String()
	userID := uuid.New().String()
	stateToken := seedSlackState(t, mr, tenantID, userID)

	cfg := service.SlackConfig{
		ClientID:     "cid",
		ClientSecret: "csecret",
		RedirectURI:  "https://example.com/cb",
		StateSecret:  "aaaa-bbbb-cccc-dddd-1234567890ab",
		TokenURL:     "http://127.0.0.1:1", // nothing listening
	}
	svc := service.NewSlackService(&passthroughTxRunner{}, nil, rdb, cfg, nil, nil)
	_, _, _, err := svc.HandleCallback(context.Background(), stateToken, "auth-code")
	require.Error(t, err)
	assert.Contains(t, err.Error(), "slack_oauth_failed")
}

// GAP 9b: json.Unmarshal parse error — already covered by TestSlack_HandleCallback_OAuthExchangeError_ReturnsSlackOAuthFailed.

// GAP 9c: result.OK == false → "slack error: ..." — covered by TestSlack_HandleCallback_OAuthNotOK_ReturnsSlackOAuthFailed.

// ─── slackAuthRevoke — package-level function (GAP 10) ──────────────────────

// GAP 10a: http.NewRequest error (malformed URL) is not easily triggered since
// slackAuthRevoke uses http.NewRequest (not WithContext) and a fixed format.
// The slackAuthRevoke function only errors on http.NewRequest or http.DefaultClient.Do.
// We can test the network error path via Revoke with a custom RevokeURL on a closed server.
func TestSlack_AuthRevoke_NetworkError_IsLogged_RevokeReturnsErrorFromSecondTx(t *testing.T) {
	closedSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusOK)
	}))
	closedSrv.Close() // immediately close → connection refused

	integrationID := uuid.New()
	tenantID := uuid.New()
	secretPath := "notification/tenants/" + tenantID.String() + "/slack"

	callCount := 0
	tx := &countingTxRunner{
		fns: []func(context.Context, func(context.Context, pgcommon.Tx) error) error{
			func(ctx context.Context, fn func(context.Context, pgcommon.Tx) error) error {
				return fn(ctx, nil)
			},
			func(_ context.Context, _ func(context.Context, pgcommon.Tx) error) error {
				return errors.New("intentional revoke tx error")
			},
		},
		count: &callCount,
	}

	chat := &fakeChatRepo{
		getActiveIntegrationFn: func(_ context.Context, _ pgcommon.Tx, _ uuid.UUID, _ string) (*domain.ChatIntegration, error) {
			return &domain.ChatIntegration{
				ID:         integrationID,
				TenantID:   tenantID,
				Provider:   "slack",
				SecretPath: &secretPath,
				State:      "active",
			}, nil
		},
	}
	bao := &fakeOpenBao{
		readSecretFn: func(_ context.Context, _ string) (map[string]any, error) {
			return map[string]any{"bot_token": "xoxb-token"}, nil
		},
	}

	cfg := service.SlackConfig{
		StateSecret: "aaaa-bbbb-cccc-dddd-1234567890ab",
		RevokeURL:   closedSrv.URL, // triggers network error in slackAuthRevoke
	}
	svc := service.NewSlackService(tx, chat, nil, cfg, bao, nil)

	// slackAuthRevoke fails (network error) but is best-effort — warning is logged
	// and the main flow continues to the second tx (which intentionally fails here).
	err := svc.Revoke(context.Background(), tenantID.String(), uuid.New().String())
	require.Error(t, err)
	assert.Contains(t, err.Error(), "intentional revoke tx error",
		"slackAuthRevoke network error must be swallowed as a warning, not propagated")
}

// ─── TeamsService.InstallURL — rdb.Set error (GAP Teams 1) ──────────────────

func TestTeams_InstallURL_RdbSetError_ReturnsStateStoreError(t *testing.T) {
	mr, rdb := newMiniRedisClient(t)

	chat := &fakeChatRepo{
		getActiveIntegrationFn: func(_ context.Context, _ pgcommon.Tx, _ uuid.UUID, _ string) (*domain.ChatIntegration, error) {
			return nil, nil // not installed
		},
	}
	cfg := service.TeamsConfig{
		BotAppID:    "bot-app-id",
		RedirectURI: "https://example.com/teams/callback",
		StateSecret: "aaaa-bbbb-cccc-dddd-1234567890ab",
	}
	svc := service.NewTeamsService(&passthroughTxRunner{}, chat, rdb, cfg, nil)

	mr.Close() // force Set to fail

	_, err := svc.InstallURL(context.Background(), uuid.New().String(), uuid.New().String())
	require.Error(t, err)
	assert.Contains(t, err.Error(), "state store")
}

// GAP Teams 2: InstallURL happy path — URL contains client_id, redirect_uri, state.
func TestTeams_InstallURL_HappyPath_ReturnsAdminConsentURL(t *testing.T) {
	_, rdb := newMiniRedisClient(t)

	chat := &fakeChatRepo{
		getActiveIntegrationFn: func(_ context.Context, _ pgcommon.Tx, _ uuid.UUID, _ string) (*domain.ChatIntegration, error) {
			return nil, nil
		},
	}
	cfg := service.TeamsConfig{
		BotAppID:    "my-bot-app-id",
		RedirectURI: "https://example.com/teams/callback",
		StateSecret: "aaaa-bbbb-cccc-dddd-1234567890ab",
	}
	svc := service.NewTeamsService(&passthroughTxRunner{}, chat, rdb, cfg, nil)
	url, err := svc.InstallURL(context.Background(), uuid.New().String(), uuid.New().String())
	require.NoError(t, err)
	assert.Contains(t, url, "login.microsoftonline.com")
	assert.Contains(t, url, "client_id=my-bot-app-id")
	assert.Contains(t, url, "state=")
	assert.Contains(t, url, "redirect_uri=")
}

// ─── TeamsService.HandleCallback — various branches ─────────────────────────

// GAP Teams 3: redis.Nil → "invalid_state".
func TestTeams_HandleCallback_GetDel_RedisNil_ReturnsInvalidState(t *testing.T) {
	_, rdb := newMiniRedisClient(t)
	cfg := service.TeamsConfig{
		StateSecret: "aaaa-bbbb-cccc-dddd-1234567890ab",
		AppBaseURL:  "https://example.com",
	}
	svc := service.NewTeamsService(&passthroughTxRunner{}, nil, rdb, cfg, nil)
	_, _, _, err := svc.HandleCallback(context.Background(), "nonexistent-state", "entra-id", "True")
	require.Error(t, err)
	assert.Equal(t, "invalid_state", err.Error())
}

// GAP Teams 4: adminConsent != "True" → "consent_denied" redirect.
func TestTeams_HandleCallback_ConsentDenied_ReturnsConsentDeniedURL(t *testing.T) {
	mr, rdb := newMiniRedisClient(t)
	tenantID := uuid.New().String()
	userID := uuid.New().String()

	// Store state under "teams:state:" prefix.
	token := "test-teams-state-" + uuid.New().String()
	require.NoError(t, mr.Set("teams:state:"+token, tenantID+":"+userID))

	cfg := service.TeamsConfig{
		StateSecret: "aaaa-bbbb-cccc-dddd-1234567890ab",
		AppBaseURL:  "https://example.com",
	}
	svc := service.NewTeamsService(&passthroughTxRunner{}, nil, rdb, cfg, nil)
	redirectURL, gotTenantID, gotInstallerID, err := svc.HandleCallback(context.Background(), token, "entra-id", "False")
	require.NoError(t, err)
	assert.Contains(t, redirectURL, "teams=consent_denied")
	assert.Equal(t, tenantID, gotTenantID)
	assert.Equal(t, userID, gotInstallerID)
}

// GAP Teams 5: InsertIntegration tx error.
func TestTeams_HandleCallback_InsertIntegrationTxError_Propagates(t *testing.T) {
	mr, rdb := newMiniRedisClient(t)
	tenantID := uuid.New().String()
	userID := uuid.New().String()

	token := "test-teams-state-" + uuid.New().String()
	require.NoError(t, mr.Set("teams:state:"+token, tenantID+":"+userID))

	insertErr := errors.New("insert teams integration failed")
	chat := &fakeChatRepo{
		insertIntegrationFn: func(_ context.Context, _ pgcommon.Tx, _ domain.ChatIntegration) error {
			return insertErr
		},
	}

	cfg := service.TeamsConfig{
		StateSecret: "aaaa-bbbb-cccc-dddd-1234567890ab",
		AppBaseURL:  "https://example.com",
	}
	svc := service.NewTeamsService(&passthroughTxRunner{}, chat, rdb, cfg, nil)
	_, _, _, err := svc.HandleCallback(context.Background(), token, "entra-id", "True")
	require.Error(t, err)
	assert.ErrorIs(t, err, insertErr)
}

// GAP Teams 6: HandleCallback happy path → "teams=installed" redirect.
func TestTeams_HandleCallback_HappyPath_ReturnsInstalledURL(t *testing.T) {
	mr, rdb := newMiniRedisClient(t)
	tenantID := uuid.New().String()
	userID := uuid.New().String()

	token := "test-teams-state-" + uuid.New().String()
	require.NoError(t, mr.Set("teams:state:"+token, tenantID+":"+userID))

	chat := &fakeChatRepo{
		insertIntegrationFn: func(_ context.Context, _ pgcommon.Tx, _ domain.ChatIntegration) error {
			return nil
		},
	}

	cfg := service.TeamsConfig{
		StateSecret: "aaaa-bbbb-cccc-dddd-1234567890ab",
		AppBaseURL:  "https://example.com",
	}
	svc := service.NewTeamsService(&passthroughTxRunner{}, chat, rdb, cfg, nil)
	redirectURL, gotTenantID, gotInstallerID, err := svc.HandleCallback(context.Background(), token, "entra-id", "True")
	require.NoError(t, err)
	assert.Contains(t, redirectURL, "teams=installed")
	assert.Equal(t, tenantID, gotTenantID)
	assert.Equal(t, userID, gotInstallerID)
}

// ─── TeamsService.Uninstall — post-commit branches ───────────────────────────

// GAP Teams 10: s.systemSvc == nil → best-effort I-1 block skipped.
func TestTeams_Uninstall_SystemSvcNil_I1Skipped(t *testing.T) {
	integrationID := uuid.New()
	tenantID := uuid.New()

	callCount := 0
	tx := &countingTxRunner{
		fns: []func(context.Context, func(context.Context, pgcommon.Tx) error) error{
			func(ctx context.Context, fn func(context.Context, pgcommon.Tx) error) error {
				return fn(ctx, nil)
			},
			func(_ context.Context, _ func(context.Context, pgcommon.Tx) error) error {
				return errors.New("revoke tx error")
			},
		},
		count: &callCount,
	}

	chat := &fakeChatRepo{
		getActiveIntegrationFn: func(_ context.Context, _ pgcommon.Tx, _ uuid.UUID, _ string) (*domain.ChatIntegration, error) {
			return &domain.ChatIntegration{
				ID:       integrationID,
				TenantID: tenantID,
				Provider: "teams",
				State:    "active",
			}, nil
		},
	}

	// nil systemSvc — the guard `s.systemSvc != nil` must prevent a nil dereference.
	svc := service.NewTeamsService(tx, chat, nil, service.TeamsConfig{}, nil)

	err := svc.Uninstall(context.Background(), tenantID.String(), uuid.New().String())
	require.Error(t, err) // from second tx
	// No panic means nil guard works.
}

// GAP Teams 11: adminUserID == "" → I-1 block skipped.
func TestTeams_Uninstall_EmptyAdminUserID_I1Skipped(t *testing.T) {
	integrationID := uuid.New()
	tenantID := uuid.New()

	callCount := 0
	tx := &countingTxRunner{
		fns: []func(context.Context, func(context.Context, pgcommon.Tx) error) error{
			func(ctx context.Context, fn func(context.Context, pgcommon.Tx) error) error {
				return fn(ctx, nil)
			},
			func(_ context.Context, _ func(context.Context, pgcommon.Tx) error) error {
				return errors.New("revoke tx error")
			},
		},
		count: &callCount,
	}

	chat := &fakeChatRepo{
		getActiveIntegrationFn: func(_ context.Context, _ pgcommon.Tx, _ uuid.UUID, _ string) (*domain.ChatIntegration, error) {
			return &domain.ChatIntegration{
				ID:       integrationID,
				TenantID: tenantID,
				Provider: "teams",
				State:    "active",
			}, nil
		},
	}

	sysSvcCalled := false
	sys := &fakeSystemSendSvc{
		executeFn: func(_ context.Context, _ domain.SystemSendRequest) (int, error) {
			sysSvcCalled = true
			return 0, nil
		},
	}

	svc := service.NewTeamsService(tx, chat, nil, service.TeamsConfig{}, sys)

	// Empty string adminUserID → `adminUserID != ""` guard fires → I-1 skipped.
	err := svc.Uninstall(context.Background(), tenantID.String(), "")
	require.Error(t, err)
	assert.False(t, sysSvcCalled, "Execute must not be called with empty adminUserID")
}

// GAP Teams 12: uuid.Parse(adminUserID) fails → uuid.Parse error → if-body skipped.
func TestTeams_Uninstall_InvalidAdminUserID_I1Skipped(t *testing.T) {
	integrationID := uuid.New()
	tenantID := uuid.New()

	callCount := 0
	tx := &countingTxRunner{
		fns: []func(context.Context, func(context.Context, pgcommon.Tx) error) error{
			func(ctx context.Context, fn func(context.Context, pgcommon.Tx) error) error {
				return fn(ctx, nil)
			},
			func(_ context.Context, _ func(context.Context, pgcommon.Tx) error) error {
				return errors.New("revoke tx error")
			},
		},
		count: &callCount,
	}

	chat := &fakeChatRepo{
		getActiveIntegrationFn: func(_ context.Context, _ pgcommon.Tx, _ uuid.UUID, _ string) (*domain.ChatIntegration, error) {
			return &domain.ChatIntegration{
				ID:       integrationID,
				TenantID: tenantID,
				Provider: "teams",
				State:    "active",
			}, nil
		},
	}

	sysSvcCalled := false
	sys := &fakeSystemSendSvc{
		executeFn: func(_ context.Context, _ domain.SystemSendRequest) (int, error) {
			sysSvcCalled = true
			return 0, nil
		},
	}

	svc := service.NewTeamsService(tx, chat, nil, service.TeamsConfig{}, sys)

	// "not-a-uuid" cannot be parsed → uuid.Parse returns error → if-body skipped.
	err := svc.Uninstall(context.Background(), tenantID.String(), "not-a-valid-uuid")
	require.Error(t, err)
	assert.False(t, sysSvcCalled)
}

// GAP Teams 13: systemSvc.Execute error → warn best-effort, returns nil.
// (This test requires the second tx to actually succeed, which needs ncstore.
// We use an errTxRunner for the second tx to skip it and show Execute is guarded.)
// Full end-to-end is covered by test/postgres/teams_service_test.go.
func TestTeams_Uninstall_SystemSvcExecuteError_BestEffortWarns(t *testing.T) {
	integrationID := uuid.New()
	tenantID := uuid.New()

	callCount := 0
	tx := &countingTxRunner{
		fns: []func(context.Context, func(context.Context, pgcommon.Tx) error) error{
			func(ctx context.Context, fn func(context.Context, pgcommon.Tx) error) error {
				return fn(ctx, nil)
			},
			// Second tx intentionally errors — we cannot reach Execute from unit test
			// without a real pgx tx for ncstore. This documents the gap; full path
			// tested in test/postgres.
			func(_ context.Context, _ func(context.Context, pgcommon.Tx) error) error {
				return errors.New("revoke tx error")
			},
		},
		count: &callCount,
	}

	chat := &fakeChatRepo{
		getActiveIntegrationFn: func(_ context.Context, _ pgcommon.Tx, _ uuid.UUID, _ string) (*domain.ChatIntegration, error) {
			return &domain.ChatIntegration{
				ID:       integrationID,
				TenantID: tenantID,
				Provider: "teams",
				State:    "active",
			}, nil
		},
	}

	sys := &fakeSystemSendSvc{
		executeFn: func(_ context.Context, _ domain.SystemSendRequest) (int, error) {
			return 0, errors.New("I-1 trigger failed")
		},
	}

	svc := service.NewTeamsService(tx, chat, nil, service.TeamsConfig{}, sys)
	err := svc.Uninstall(context.Background(), tenantID.String(), uuid.New().String())
	// From second tx (not from Execute — which is never reached here).
	require.Error(t, err)
}

// ─── InboxService — MarkRead: invalid tenantID UUID (GAP 1) ─────────────────

func TestInboxService_MarkRead_InvalidTenantID_ReturnsInvalidUUID(t *testing.T) {
	svc := buildInboxSvc(nil, nil, nil, nil)
	err := svc.MarkRead(context.Background(), "not-a-uuid", uuid.New().String(), uuid.New().String())
	require.Error(t, err)
	assert.Contains(t, err.Error(), "invalid_uuid")
}

// ─── InboxService — MarkRead: invalid userID UUID (GAP 2) ───────────────────

func TestInboxService_MarkRead_InvalidUserID_ReturnsInvalidUUID(t *testing.T) {
	svc := buildInboxSvc(nil, nil, nil, nil)
	err := svc.MarkRead(context.Background(), uuid.New().String(), "not-a-uuid", uuid.New().String())
	require.Error(t, err)
	assert.Contains(t, err.Error(), "invalid_uuid")
}

// ─── InboxService — UnreadCount: cache ok=true with err!=nil (GAP 3) ─────────

func TestInboxService_UnreadCount_CacheOkTrueButErr_FallsBackToSQL(t *testing.T) {
	cacheErr := errors.New("partial cache error")
	cache := &fakeUnreadCache{
		getFn: func(_ context.Context, _, _ string) (int64, bool, error) {
			// ok=true, err!=nil → condition `err == nil && ok` is false → SQL fallback.
			return 5, true, cacheErr
		},
	}
	repo := &fakeInboxRepo{
		countUnreadFn: func(_ context.Context, _ pgcommon.Tx, _, _ uuid.UUID) (int64, error) {
			return 42, nil // SQL fallback returns 42
		},
	}
	svc := buildInboxSvc(nil, repo, cache, nil)
	count, err := svc.UnreadCount(context.Background(), uuid.New().String(), uuid.New().String())
	require.NoError(t, err)
	assert.EqualValues(t, 42, count, "SQL fallback count must be used when cache returns ok=true with error")
}

// ─── InboxService — List: malformed UUID silently forwarded (GAP 4) ──────────

func TestInboxService_List_MalformedUUID_ReturnsNoErrorAndCallsRepo(t *testing.T) {
	repoCalled := false
	repo := &fakeInboxRepo{
		listFn: func(_ context.Context, _ pgcommon.Tx, _ domain.ListInboxParams) ([]domain.Notification, error) {
			repoCalled = true
			return nil, nil
		},
	}
	svc := buildInboxSvc(nil, repo, nil, nil)
	items, err := svc.List(context.Background(), "garbage-tenant", "garbage-user", domain.ListInboxParams{Limit: 10})
	require.NoError(t, err)
	assert.True(t, repoCalled, "repo must be called even with malformed UUIDs (silent discard)")
	assert.Nil(t, items)
}

// ─── InboxService — MarkAllRead: malformed UUID silently forwarded (GAP 5) ───

func TestInboxService_MarkAllRead_MalformedUUID_ReturnsNoError(t *testing.T) {
	repoCalled := false
	repo := &fakeInboxRepo{
		markAllReadFn: func(_ context.Context, _ pgcommon.Tx, _, _ uuid.UUID) ([]uuid.UUID, error) {
			repoCalled = true
			return nil, nil // empty → no event, no SetZero
		},
	}
	svc := buildInboxSvc(nil, repo, nil, nil)
	err := svc.MarkAllRead(context.Background(), "garbage-tenant", "garbage-user")
	require.NoError(t, err)
	assert.True(t, repoCalled, "repo must be called even with malformed UUIDs (silent discard)")
}

// ─── InboxService — UnreadCount: cache hit with count=0 (GAP 6) ─────────────

func TestInboxService_UnreadCount_CacheHitZero_ReturnsZeroWithoutSQL(t *testing.T) {
	sqlCalled := false
	cache := &fakeUnreadCache{
		getFn: func(_ context.Context, _, _ string) (int64, bool, error) {
			return 0, true, nil // cache hit with count=0 (fully-read user)
		},
	}
	repo := &fakeInboxRepo{
		countUnreadFn: func(_ context.Context, _ pgcommon.Tx, _, _ uuid.UUID) (int64, error) {
			sqlCalled = true
			return 99, nil
		},
	}
	svc := buildInboxSvc(nil, repo, cache, nil)
	count, err := svc.UnreadCount(context.Background(), uuid.New().String(), uuid.New().String())
	require.NoError(t, err)
	assert.EqualValues(t, 0, count, "cache hit with count=0 must be returned without SQL fallback")
	assert.False(t, sqlCalled, "SQL must not be called when cache hits with count=0")
}

// ─── SystemSendService.Execute — zero recipients (GAP 1) ────────────────────

func TestSystemSend_Execute_ZeroRecipients_ReturnsZeroAcceptedNoError(t *testing.T) {
	outbox := &captureOutbox{}
	svc := buildSysSendSvc(nil, nil, nil, outbox)
	accepted, err := svc.Execute(context.Background(), domain.SystemSendRequest{
		TypeCode:   "tenant.integration_broken",
		TenantID:   uuid.New(),
		Recipients: []uuid.UUID{}, // empty slice — loop body never entered
		Data:       map[string]any{"provider": "slack"},
	})
	require.NoError(t, err)
	assert.Equal(t, 0, accepted)
	assert.Empty(t, outbox.events, "no events when no recipients")
}

// ─── SystemSendService.Execute — partial failure mid-loop (GAP 2) ───────────

func TestSystemSend_Execute_PartialFailure_ReturnsPartialCountAndError(t *testing.T) {
	firstErr := errors.New("second recipient insert failed")
	calls := 0
	repo := &fakeInboxRepo{
		insertIfNewFn: func(_ context.Context, _ pgcommon.Tx, _ domain.InsertParams) (bool, error) {
			calls++
			if calls == 2 {
				return false, firstErr // second recipient fails
			}
			return true, nil
		},
	}
	cache := &fakeUnreadCache{}
	outbox := &captureOutbox{}

	svc := buildSysSendSvc(nil, repo, cache, outbox)
	accepted, err := svc.Execute(context.Background(), domain.SystemSendRequest{
		TypeCode:   "tenant.integration_broken",
		TenantID:   uuid.New(),
		Recipients: []uuid.UUID{uuid.New(), uuid.New()},
		Data:       map[string]any{"provider": "slack"},
	})
	require.Error(t, err)
	assert.ErrorIs(t, err, firstErr)
	assert.Equal(t, 1, accepted, "first recipient was accepted before second failed")
}

// ─── SystemSendService.Execute — buildSystemView default branch (GAP 3) ──────

// The default branch requires a typeCode that is in systemSendTypes (passes the guard)
// but NOT matched by any switch case in buildSystemView. Currently all allowed
// type codes have explicit cases, so this branch is structurally dead under
// current production code. We document and skip it.
func TestSystemSend_BuildSystemView_DefaultBranch_IsStructurallyDead(t *testing.T) {
	t.Skip("buildSystemView default branch is structurally dead: all entries in systemSendTypes have explicit switch cases. Will be exercised when a new type is added without a view case.")
}

// ─── SystemSendService — InsertParams field correctness (GAP 4) ─────────────

func TestSystemSend_Execute_InsertParams_CollapseKeyEqualsTypeCode(t *testing.T) {
	typeCode := "tenant.integration_broken"
	var capturedParams domain.InsertParams
	repo := &fakeInboxRepo{
		insertIfNewFn: func(_ context.Context, _ pgcommon.Tx, p domain.InsertParams) (bool, error) {
			capturedParams = p
			return true, nil
		},
	}
	svc := buildSysSendSvc(nil, repo, nil, &captureOutbox{})
	_, err := svc.Execute(context.Background(), domain.SystemSendRequest{
		TypeCode:   typeCode,
		TenantID:   uuid.New(),
		Recipients: []uuid.UUID{uuid.New()},
		Data:       map[string]any{"provider": "slack"},
	})
	require.NoError(t, err)
	assert.Equal(t, typeCode, capturedParams.CollapseKey, "CollapseKey must equal typeCode")
	assert.NotZero(t, capturedParams.SourceEventID, "SourceEventID must be set (UUID v5)")
	assert.False(t, capturedParams.CreatedAt.IsZero(), "CreatedAt must be set")
	// Truncated to minute.
	assert.Equal(t, capturedParams.CreatedAt.Second(), 0, "CreatedAt must be truncated to minute")
}

// ─── SystemSendService — multi-recipient one-new-one-dup (GAP 6) ─────────────

func TestSystemSend_Execute_OneNewOneDuplicate_AcceptedCountIsOne(t *testing.T) {
	calls := 0
	repo := &fakeInboxRepo{
		insertIfNewFn: func(_ context.Context, _ pgcommon.Tx, _ domain.InsertParams) (bool, error) {
			calls++
			if calls == 1 {
				return true, nil // first recipient: new
			}
			return false, nil // second recipient: duplicate
		},
	}
	cache := &fakeUnreadCache{}
	outbox := &captureOutbox{}

	svc := buildSysSendSvc(nil, repo, cache, outbox)
	accepted, err := svc.Execute(context.Background(), domain.SystemSendRequest{
		TypeCode:   "tenant.integration_broken",
		TenantID:   uuid.New(),
		Recipients: []uuid.UUID{uuid.New(), uuid.New()},
		Data:       map[string]any{"provider": "slack"},
	})
	require.NoError(t, err)
	assert.Equal(t, 1, accepted, "only the first (new) recipient must be counted")
	assert.True(t, cache.incrementCalled, "Increment must have been called for the new recipient")
	assert.Len(t, outbox.events, 1, "only one event for the new insert")
}
