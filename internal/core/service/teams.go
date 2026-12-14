package service

import (
	"context"
	"fmt"
	"net/url"
	"time"

	"github.com/BCBP-SOLUTIONS-FZC-LLC/notification-api/internal/adapter/outbound/logger"
	"github.com/BCBP-SOLUTIONS-FZC-LLC/notification-api/internal/adapter/outbound/metrics"
	"github.com/BCBP-SOLUTIONS-FZC-LLC/notification-api/internal/adapter/outbound/postgres"
	domain "github.com/BCBP-SOLUTIONS-FZC-LLC/notification-api/internal/core/domain"
	ncstore "github.com/BCBP-SOLUTIONS-FZC-LLC/notification-common/pkg/store"
	pgcomdomain "github.com/BCBP-SOLUTIONS-FZC-LLC/platform-pgcommon/v2/pkg/domain"
	pgcommon "github.com/BCBP-SOLUTIONS-FZC-LLC/platform-pgcommon/v2/pkg/pgcommon"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/redis/go-redis/v9"
)

const (
	teamsStateKeyPrefix  = "teams:state:"
	teamsStateTTL        = 10 * time.Minute
	teamsAdminConsentURL = "https://login.microsoftonline.com/common/adminconsent"
)

// TeamsService manages the Microsoft Teams admin-consent flow.
type TeamsService struct {
	pool      *pgcommon.Pool
	chatRepo  *repo.ChatRepo
	rdb       *redis.Client
	cfg       TeamsConfig
	systemSvc *SystemSendService // for I-1 trigger on uninstall
}

// TeamsConfig holds Teams-specific credentials.
type TeamsConfig struct {
	BotAppID    string
	StateSecret string // shared with Slack
	RedirectURI string
	AppBaseURL  string
}

// NewTeamsService wires up a TeamsService.
func NewTeamsService(pool *pgcommon.Pool, rdb *redis.Client, cfg TeamsConfig, systemSvc *SystemSendService) *TeamsService {
	return &TeamsService{
		pool:      pool,
		chatRepo:  &repo.ChatRepo{},
		rdb:       rdb,
		cfg:       cfg,
		systemSvc: systemSvc,
	}
}

// InstallURL mints a single-use HMAC state token and returns the Entra
// admin-consent redirect URL.
func (s *TeamsService) InstallURL(ctx context.Context, tenantID, userID string) (string, error) {
	tID, _ := uuid.Parse(tenantID)

	var exists bool
	gucCtx := pgcommon.WithGUCSet(ctx, pgcomdomain.GUCSet{TenantID: tenantID})
	if err := pgcommon.RunInTx(gucCtx, s.pool, pgx.TxOptions{}, func(ctx context.Context, tx pgx.Tx) error {
		ci, err := s.chatRepo.GetActiveIntegration(ctx, tx, tID, "teams")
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

	// Reuse the same HMAC minting logic as Slack (same state secret).
	sl := &SlackService{cfg: SlackConfig{StateSecret: s.cfg.StateSecret}}
	token, err := sl.mintStateToken(tenantID, userID)
	if err != nil {
		return "", err
	}
	key := teamsStateKeyPrefix + token
	if err := s.rdb.Set(ctx, key, tenantID+":"+userID, teamsStateTTL).Err(); err != nil {
		return "", fmt.Errorf("state store: %w", err)
	}

	u, _ := url.Parse(teamsAdminConsentURL)
	q := u.Query()
	q.Set("client_id", s.cfg.BotAppID)
	q.Set("redirect_uri", s.cfg.RedirectURI)
	q.Set("state", token)
	u.RawQuery = q.Encode()
	return u.String(), nil
}

// HandleCallback validates the state token and inserts the chat_integrations row.
// adminConsent is "True" when the admin granted consent; any other value means denial.
func (s *TeamsService) HandleCallback(ctx context.Context, state, entraTeamID, adminConsent string) (redirectURL string, err error) {
	// 1. Consume the state token (single-use DEL regardless of consent outcome).
	key := teamsStateKeyPrefix + state
	tenantUserRaw, err := s.rdb.GetDel(ctx, key).Result()
	if err == redis.Nil {
		return "", fmt.Errorf("invalid_state")
	}
	if err != nil {
		return "", fmt.Errorf("state lookup: %w", err)
	}

	// Parse both tenant ID and installer user ID from the stored value.
	tenantID, installerUserID, _ := parseTenantUser(tenantUserRaw)
	installerID, _ := uuid.Parse(installerUserID)

	if adminConsent != "True" {
		return s.cfg.AppBaseURL + "/settings/integrations?teams=consent_denied", nil
	}

	tID, _ := uuid.Parse(tenantID)
	ci := domain.ChatIntegration{
		ID:               uuid.New(),
		TenantID:         tID,
		Provider:         "teams",
		ExternalTenantID: entraTeamID,
		State:            "active",
		InstalledBy:      installerID,
	}

	gucCtx := pgcommon.WithGUCSet(ctx, pgcomdomain.GUCSet{TenantID: tenantID})
	err = pgcommon.RunInTx(gucCtx, s.pool, pgx.TxOptions{}, func(ctx context.Context, tx pgx.Tx) error {
		return s.chatRepo.InsertIntegration(ctx, tx, ci)
	})
	if err != nil {
		return "", err
	}

	return s.cfg.AppBaseURL + "/settings/integrations?teams=installed", nil
}

// Uninstall marks the Teams integration as revoked (T-11, admin-initiated).
// In one transaction: revokes the integration, cancels pending/held deliveries
// via store.CancelPendingForIntegration (ST-5), and unlinks all users.
// Best-effort after commit: triggers I-1 (tenant.integration_broken) to the admin.
func (s *TeamsService) Uninstall(ctx context.Context, tenantID, adminUserID string) error {
	tID, _ := uuid.Parse(tenantID)

	var ci *domain.ChatIntegration
	gucCtx := pgcommon.WithGUCSet(ctx, pgcomdomain.GUCSet{TenantID: tenantID})
	if err := pgcommon.RunInTx(gucCtx, s.pool, pgx.TxOptions{}, func(ctx context.Context, tx pgx.Tx) error {
		found, err := s.chatRepo.GetActiveIntegration(ctx, tx, tID, "teams")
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

	gucCtx2 := pgcommon.WithGUCSet(ctx, pgcomdomain.GUCSet{TenantID: tenantID})
	if err := pgcommon.RunInTx(gucCtx2, s.pool, pgx.TxOptions{}, func(ctx context.Context, tx pgx.Tx) error {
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
	// trigger="admin" — Teams uninstall is always admin-initiated (T-11).
	metrics.IntegrationRevocations.WithLabelValues("teams", "admin").Inc()

	// Best-effort: trigger I-1 to notify the uninstalling admin.
	if s.systemSvc != nil && adminUserID != "" {
		if uid, err := uuid.Parse(adminUserID); err == nil {
			req := domain.SystemSendRequest{
				TypeCode:   "tenant.integration_broken",
				TenantID:   ci.TenantID,
				Recipients: []uuid.UUID{uid},
				Data:       map[string]any{"provider": "teams"},
			}
			if _, err := s.systemSvc.Execute(ctx, req); err != nil {
				logger.FromContext(ctx).Warn("I-1 trigger failed for Teams uninstall",
					map[string]interface{}{"tenant_id": tenantID, "error": err.Error()})
			}
		}
	}

	return nil
}
