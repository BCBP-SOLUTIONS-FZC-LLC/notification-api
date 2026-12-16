package service

import (
	"bytes"
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"

	"github.com/BCBP-SOLUTIONS-FZC-LLC/notification-api/internal/adapter/outbound/logger"
	"github.com/BCBP-SOLUTIONS-FZC-LLC/notification-api/internal/adapter/outbound/metrics"
	domain "github.com/BCBP-SOLUTIONS-FZC-LLC/notification-api/internal/core/domain"
	port "github.com/BCBP-SOLUTIONS-FZC-LLC/notification-api/internal/core/port"
	ncstore "github.com/BCBP-SOLUTIONS-FZC-LLC/notification-common/pkg/store"
	pgcomdomain "github.com/BCBP-SOLUTIONS-FZC-LLC/platform-pgcommon/v2/pkg/domain"
	pgcommon "github.com/BCBP-SOLUTIONS-FZC-LLC/platform-pgcommon/v2/pkg/pgcommon"
	"github.com/google/uuid"
	"github.com/redis/go-redis/v9"
)

const (
	slackStateKeyPrefix = "slack:state:"
	slackStateTTL       = 10 * time.Minute
	slackOAuthURL       = "https://slack.com/oauth/v2/authorize"
)

const (
	slackScopes           = "chat:write im:write users:read users:read.email channels:read groups:read"
	defaultSlackTokenURL  = "https://slack.com/api/oauth.v2.access"
	defaultSlackRevokeURL = "https://slack.com/api/auth.revoke"
)

// SlackService manages the Slack OAuth install flow, token storage in OpenBao,
// and revocation handling.
type SlackService struct {
	tx        port.TxRunner
	chatRepo  port.ChatRepository
	rdb       *redis.Client
	cfg       SlackConfig
	openBao   port.OpenBaoClient
	systemSvc port.SystemSendService // for I-1 trigger on revocation
}

// SlackConfig holds Slack-specific credentials and endpoint overrides.
type SlackConfig struct {
	ClientID      string
	ClientSecret  string
	SigningSecret string
	StateSecret   string
	RedirectURI   string
	AppBaseURL    string
	// TokenURL and RevokeURL override the default Slack API endpoints.
	// Set in tests to point at a mock HTTP server; leave empty in production.
	TokenURL  string // defaults to https://slack.com/api/oauth.v2.access
	RevokeURL string // defaults to https://slack.com/api/auth.revoke
}

func (c SlackConfig) tokenURL() string {
	if c.TokenURL != "" {
		return c.TokenURL
	}
	return defaultSlackTokenURL
}

func (c SlackConfig) revokeURL() string {
	if c.RevokeURL != "" {
		return c.RevokeURL
	}
	return defaultSlackRevokeURL
}

// NewSlackService wires up a SlackService.
func NewSlackService(tx port.TxRunner, chatRepo port.ChatRepository, rdb *redis.Client, cfg SlackConfig, bao port.OpenBaoClient, systemSvc port.SystemSendService) *SlackService {
	return &SlackService{
		tx:        tx,
		chatRepo:  chatRepo,
		rdb:       rdb,
		cfg:       cfg,
		openBao:   bao,
		systemSvc: systemSvc,
	}
}

// InstallURL mints a single-use HMAC state token, stores it in Valkey,
// and returns the Slack OAuth authorize URL.
func (s *SlackService) InstallURL(ctx context.Context, tenantID, userID string) (string, error) {
	tID, _ := uuid.Parse(tenantID)
	var exists bool
	gucCtx := pgcommon.WithGUCSet(ctx, pgcomdomain.GUCSet{TenantID: tenantID})
	if err := s.tx.RunInTx(gucCtx, func(ctx context.Context, tx pgcommon.Tx) error {
		ci, err := s.chatRepo.GetActiveIntegration(ctx, tx, tID, "slack")
		if err != nil {
			return err
		}
		exists = ci != nil
		return nil
	}); err != nil {
		return "", err
	}
	if exists {
		return "", fmt.Errorf("already_installed")
	}

	token, err := s.mintStateToken(tenantID, userID)
	if err != nil {
		return "", err
	}
	key := slackStateKeyPrefix + token
	if err := s.rdb.Set(ctx, key, tenantID+":"+userID, slackStateTTL).Err(); err != nil {
		return "", fmt.Errorf("failed to store state token: %w", err)
	}

	u, _ := url.Parse(slackOAuthURL)
	q := u.Query()
	q.Set("client_id", s.cfg.ClientID)
	q.Set("scope", slackScopes)
	q.Set("redirect_uri", s.cfg.RedirectURI)
	q.Set("state", token)
	u.RawQuery = q.Encode()
	return u.String(), nil
}

// HandleCallback validates the OAuth state token, exchanges the code,
// writes the token to OpenBao, and inserts the chat_integrations row.
// Returns the redirect URL for the response.
func (s *SlackService) HandleCallback(ctx context.Context, state, code string) (redirectURL, tenantID, installerID string, err error) {
	// 1. Consume the state token (single-use DEL).
	key := slackStateKeyPrefix + state
	tenantUserRaw, err := s.rdb.GetDel(ctx, key).Result()
	if err == redis.Nil {
		return "", "", "", fmt.Errorf("invalid_state")
	}
	if err != nil {
		return "", "", "", fmt.Errorf("state lookup: %w", err)
	}

	// Parse both tenant ID and installer user ID from the stored value.
	var installerUserID string
	tenantID, installerUserID, _ = parseTenantUser(tenantUserRaw)
	installerUUID, _ := uuid.Parse(installerUserID)
	installerID = installerUUID.String()

	// 2. Exchange code for a bot token.
	resp, err := slackOAuthAccess(s.cfg.ClientID, s.cfg.ClientSecret, code, s.cfg.RedirectURI, s.cfg.tokenURL())
	if err != nil {
		return "", tenantID, installerID, fmt.Errorf("slack_oauth_failed: %w", err)
	}

	// 3. Write bot token to OpenBao.
	secretPath := fmt.Sprintf("notification/tenants/%s/slack", tenantID)
	if err := s.openBao.WriteSecret(ctx, secretPath, map[string]any{
		"bot_token": resp.AccessToken,
	}); err != nil {
		return "", tenantID, installerID, fmt.Errorf("openbao_unavailable: %w", err)
	}

	// 4. Insert chat_integrations row.
	tID, _ := uuid.Parse(tenantID)
	ci := domain.ChatIntegration{
		ID:               uuid.New(),
		TenantID:         tID,
		Provider:         "slack",
		ExternalTenantID: resp.Team.ID,
		SecretPath:       &secretPath,
		State:            "active",
		InstalledBy:      installerUUID,
	}

	gucCtx := pgcommon.WithGUCSet(ctx, pgcomdomain.GUCSet{TenantID: tenantID})
	if err = s.tx.RunInTx(gucCtx, func(ctx context.Context, tx pgcommon.Tx) error {
		return s.chatRepo.InsertIntegration(ctx, tx, ci)
	}); err != nil {
		return "", tenantID, installerID, err
	}

	return s.cfg.AppBaseURL + "/settings/integrations?slack=installed", tenantID, installerID, nil
}

// Revoke uninstalls Slack for the given platform tenant ID (T-7, admin-initiated).
// Reads the bot token from OpenBao, revokes it at Slack (best-effort), then executes
// the shared revocation flow: ST-5 cancel-pending, unlink users, delete secret, I-1.
func (s *SlackService) Revoke(ctx context.Context, tenantID, adminUserID string) error {
	tID, _ := uuid.Parse(tenantID)

	var ci *domain.ChatIntegration
	gucCtx := pgcommon.WithGUCSet(ctx, pgcomdomain.GUCSet{TenantID: tenantID})
	if err := s.tx.RunInTx(gucCtx, func(ctx context.Context, tx pgcommon.Tx) error {
		found, err := s.chatRepo.GetActiveIntegration(ctx, tx, tID, "slack")
		if err != nil {
			return err
		}
		ci = found
		return nil
	}); err != nil {
		return err
	}
	if ci == nil {
		return fmt.Errorf("integration_not_installed")
	}

	// Best-effort: read bot token from OpenBao and call Slack auth.revoke.
	if ci.SecretPath != nil {
		if secret, err := s.openBao.ReadSecret(ctx, *ci.SecretPath); err == nil && secret != nil {
			if token, ok := secret["bot_token"].(string); ok && token != "" {
				if err := slackAuthRevoke(token, s.cfg.revokeURL()); err != nil {
					logger.FromContext(ctx).Warn("Slack auth.revoke failed",
						map[string]interface{}{"error": err.Error()})
				}
			}
		}
	}

	var adminIDs []uuid.UUID
	if uid, err := uuid.Parse(adminUserID); err == nil {
		adminIDs = []uuid.UUID{uid}
	}
	return s.revoke(ctx, ci, adminIDs, "admin")
}

// RevokeByExternalID handles Slack app_uninstalled / tokens_revoked events (CB-1).
// Looks up the integration by Slack team ID and executes the shared revocation flow.
func (s *SlackService) RevokeByExternalID(ctx context.Context, slackTeamID string) error {
	var ci *domain.ChatIntegration
	// No GUC here — tenant not known until we look up by external ID.
	if err := s.tx.RunInTx(ctx, func(ctx context.Context, tx pgcommon.Tx) error {
		found, err := s.chatRepo.GetIntegrationByExternalID(ctx, tx, "slack", slackTeamID)
		if err != nil {
			return err
		}
		ci = found
		return nil
	}); err != nil {
		return err
	}
	if ci == nil {
		return nil // already revoked or unknown workspace; return 200 to Slack
	}

	// Use the installer as the notification recipient (stored at install time).
	var adminIDs []uuid.UUID
	if ci.InstalledBy != uuid.Nil {
		adminIDs = []uuid.UUID{ci.InstalledBy}
	}
	return s.revoke(ctx, ci, adminIDs, "callback")
}

// revoke executes the shared revocation flow for a Slack integration.
// In one transaction: marks integration revoked, cancels pending/held deliveries
// via store.CancelPendingForIntegration (ST-5), and unlinks all users.
// On commit: increments notification_api_integration_revocations_total{provider="slack",trigger=trigger}.
// Best-effort after commit: deletes the OpenBao secret and triggers I-1.
//
// trigger must be "admin" (T-7) or "callback" (CB-1) — the approved label
// values per the Enterprise Platform Observability Standard.
func (s *SlackService) revoke(ctx context.Context, ci *domain.ChatIntegration, adminIDs []uuid.UUID, trigger string) error {
	tenantIDStr := ci.TenantID.String()

	gucCtx := pgcommon.WithGUCSet(ctx, pgcomdomain.GUCSet{TenantID: tenantIDStr})
	if err := s.tx.RunInTx(gucCtx, func(ctx context.Context, tx pgcommon.Tx) error {
		if err := s.chatRepo.RevokeIntegration(ctx, tx, ci.ID); err != nil {
			return err
		}
		if _, err := ncstore.CancelPendingForIntegration(ctx, tx, ci.ID); err != nil {
			return err
		}
		return s.chatRepo.UnlinkAllForIntegration(ctx, tx, ci.ID)
	}); err != nil {
		return err
	}

	// Increment Tier 3 revocation counter after the transaction commits.
	// trigger="admin" for T-7 (tenant admin uninstall).
	// trigger="callback" for CB-1 (Slack app_uninstalled / tokens_revoked).
	metrics.IntegrationRevocations.WithLabelValues("slack", trigger).Inc()

	// Best-effort: delete OpenBao secret.
	if ci.SecretPath != nil {
		if err := s.openBao.DeleteSecret(ctx, *ci.SecretPath); err != nil {
			// Log the KV mount path; never log the secret value itself (§11.4).
			logger.FromContext(ctx).Warn("OpenBao secret delete failed",
				map[string]interface{}{"secret_path": *ci.SecretPath, "error": err.Error()})
		}
	}

	// Best-effort: trigger I-1 (tenant.integration_broken) to notify admins.
	if s.systemSvc != nil && len(adminIDs) > 0 {
		req := domain.SystemSendRequest{
			TypeCode:   "tenant.integration_broken",
			TenantID:   ci.TenantID,
			Recipients: adminIDs,
			Data:       map[string]any{"provider": "slack"},
		}
		if _, err := s.systemSvc.Execute(ctx, req); err != nil {
			logger.FromContext(ctx).Warn("I-1 trigger failed for Slack revocation",
				map[string]interface{}{"tenant_id": tenantIDStr, "error": err.Error()})
		}
	}

	return nil
}

// VerifySignature validates the Slack HMAC-SHA256 signature and timestamp window.
func (s *SlackService) VerifySignature(timestamp, rawBody, signature string) error {
	ts, err := strconv.ParseInt(timestamp, 10, 64)
	if err != nil || abs(time.Now().Unix()-ts) > 300 {
		return fmt.Errorf("request_too_old")
	}
	msg := fmt.Sprintf("v0:%s:%s", timestamp, rawBody)
	mac := hmac.New(sha256.New, []byte(s.cfg.SigningSecret))
	mac.Write([]byte(msg))
	want := "v0=" + hex.EncodeToString(mac.Sum(nil))
	if !hmac.Equal([]byte(want), []byte(signature)) {
		return fmt.Errorf("invalid_signature")
	}
	return nil
}

// mintStateToken returns a base64url HMAC token encoding tenantID:userID:expiry.
func (s *SlackService) mintStateToken(tenantID, userID string) (string, error) {
	expiry := time.Now().Add(slackStateTTL).Unix()
	data := fmt.Sprintf("%s:%s:%d", tenantID, userID, expiry)
	mac := hmac.New(sha256.New, []byte(s.cfg.StateSecret))
	mac.Write([]byte(data))
	raw := mac.Sum(nil)
	return base64.RawURLEncoding.EncodeToString(raw), nil
}

// slackOAuthAccess calls the Slack OAuth token exchange endpoint.
func slackOAuthAccess(clientID, clientSecret, code, redirectURI, tokenURL string) (*slackAccessResponse, error) {
	form := url.Values{}
	form.Set("code", code)
	form.Set("redirect_uri", redirectURI)

	req, _ := http.NewRequest(http.MethodPost, tokenURL, bytes.NewBufferString(form.Encode()))
	req.SetBasicAuth(clientID, clientSecret)
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")

	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		return nil, err
	}
	defer func() { _ = resp.Body.Close() }()
	body, _ := io.ReadAll(resp.Body)

	var result slackAccessResponse
	if err := json.Unmarshal(body, &result); err != nil {
		return nil, err
	}
	if !result.OK {
		return nil, fmt.Errorf("slack error: %s", result.Error)
	}
	return &result, nil
}

// slackAuthRevoke revokes a bot token at Slack (best-effort, used by T-7).
func slackAuthRevoke(token, revokeURL string) error {
	form := url.Values{}
	form.Set("token", token)
	req, err := http.NewRequest(http.MethodPost, revokeURL, strings.NewReader(form.Encode()))
	if err != nil {
		return err
	}
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		return err
	}
	defer func() { _ = resp.Body.Close() }()
	return nil
}

type slackAccessResponse struct {
	OK          bool   `json:"ok"`
	Error       string `json:"error"`
	AccessToken string `json:"access_token"`
	Team        struct {
		ID   string `json:"id"`
		Name string `json:"name"`
	} `json:"team"`
}

// parseTenantUser splits "tenantID:userID" (the value stored in Valkey for OAuth state).
func parseTenantUser(raw string) (tenantID, userID string, ok bool) {
	for i, c := range raw {
		if c == ':' {
			return raw[:i], raw[i+1:], true
		}
	}
	return "", "", false
}

func abs(n int64) int64 {
	if n < 0 {
		return -n
	}
	return n
}
