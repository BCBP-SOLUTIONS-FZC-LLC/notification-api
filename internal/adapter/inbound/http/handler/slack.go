package handler

import (
	"context"
	"net/http"

	"github.com/BCBP-SOLUTIONS-FZC-LLC/notification-api/internal/adapter/inbound/http/middleware"
	"github.com/BCBP-SOLUTIONS-FZC-LLC/notification-api/internal/adapter/outbound/metrics"
	"github.com/BCBP-SOLUTIONS-FZC-LLC/notification-api/internal/adapter/outbound/postgres"
	domain "github.com/BCBP-SOLUTIONS-FZC-LLC/notification-api/internal/core/domain"
	"github.com/BCBP-SOLUTIONS-FZC-LLC/notification-api/internal/core/port"
	pgcommon "github.com/BCBP-SOLUTIONS-FZC-LLC/platform-pgcommon/v2/pkg/pgcommon"
	"github.com/gin-gonic/gin"
	"github.com/google/uuid"
)

// SlackHandler covers T-3..T-7 (integrations list, install, callback, default channel, uninstall).
type SlackHandler struct {
	pool     *pgcommon.Pool
	chatRepo *repo.ChatRepo
	svc      port.SlackService
}

// NewSlackHandler creates a SlackHandler.
func NewSlackHandler(pool *pgcommon.Pool, svc port.SlackService) *SlackHandler {
	return &SlackHandler{pool: pool, chatRepo: &repo.ChatRepo{}, svc: svc}
}

// ListIntegrations handles GET /api/v1/tenant/integrations (T-3).
func (h *SlackHandler) ListIntegrations(c *gin.Context) {
	tenantID := middleware.TenantID(c)
	if tenantID == "" {
		problemJSON(c, http.StatusUnauthorized, "missing_identity_headers", "")
		return
	}

	tID, _ := uuid.Parse(tenantID)
	ctx := c.Request.Context()

	var integrations []domain.ChatIntegration
	if err := runInTxTenantOnly(ctx, h.pool, tenantID, func(ctx context.Context, tx pgcommon.Tx) error {
		var err error
		integrations, err = h.chatRepo.ListIntegrations(ctx, tx, tID)
		return err
	}); err != nil {
		problemJSON(c, http.StatusInternalServerError, "internal_error", err.Error())
		return
	}

	type providerEntry struct {
		State             string  `json:"state"`
		InstalledBy       *string `json:"installed_by,omitempty"`
		InstalledAt       *string `json:"installed_at,omitempty"`
		RevokedAt         *string `json:"revoked_at,omitempty"`
		DefaultChannelRef *string `json:"default_channel_ref,omitempty"`
	}

	result := map[string]providerEntry{
		"slack": {State: "not_installed"},
		"teams": {State: "not_installed"},
	}
	for _, ci := range integrations {
		e := providerEntry{State: ci.State}
		if ci.State != "not_installed" {
			s := ci.InstalledBy.String()
			e.InstalledBy = &s
			t := ci.InstalledAt.Format(rfc3339)
			e.InstalledAt = &t
		}
		if ci.RevokedAt != nil {
			s := ci.RevokedAt.Format(rfc3339)
			e.RevokedAt = &s
		}
		e.DefaultChannelRef = ci.DefaultChannelRef
		result[ci.Provider] = e
	}

	c.JSON(http.StatusOK, result)
}

// Install handles POST /api/v1/tenant/integrations/slack/install (T-4).
func (h *SlackHandler) Install(c *gin.Context) {
	tenantID := middleware.TenantID(c)
	userID := middleware.UserID(c)
	if tenantID == "" || userID == "" {
		problemJSON(c, http.StatusUnauthorized, "missing_identity_headers", "")
		return
	}

	redirectURL, err := h.svc.InstallURL(c.Request.Context(), tenantID, userID)
	if err != nil {
		if err.Error() == "already_installed" {
			problemJSON(c, http.StatusConflict, "already_installed", "Slack is already installed for this tenant")
			return
		}
		problemJSON(c, http.StatusInternalServerError, "internal_error", err.Error())
		return
	}
	c.Redirect(http.StatusFound, redirectURL)
}

// Callback handles GET /integrations/slack/callback (T-5).
// No RequireAuth — identity is proven by the HMAC state token.
func (h *SlackHandler) Callback(c *gin.Context) {
	if errParam := c.Query("error"); errParam != "" {
		// User denied Slack consent.
		metrics.SlackInstall.WithLabelValues("failed").Inc()
		c.Redirect(http.StatusFound, "/settings/integrations?slack=consent_denied")
		return
	}

	code := c.Query("code")
	state := c.Query("state")

	redirectURL, err := h.svc.HandleCallback(c.Request.Context(), state, code)
	if err != nil {
		metrics.SlackInstall.WithLabelValues("failed").Inc()
		switch err.Error() {
		case "invalid_state":
			problemJSON(c, http.StatusBadRequest, "invalid_state", "")
		case "already_installed":
			problemJSON(c, http.StatusConflict, "already_installed", "")
		default:
			if len(err.Error()) > len("slack_oauth_failed") &&
				err.Error()[:len("slack_oauth_failed")] == "slack_oauth_failed" {
				problemJSON(c, http.StatusBadGateway, "slack_oauth_failed", err.Error())
				return
			}
			if len(err.Error()) > len("openbao_unavailable") &&
				err.Error()[:len("openbao_unavailable")] == "openbao_unavailable" {
				problemJSON(c, http.StatusBadGateway, "openbao_unavailable", err.Error())
				return
			}
			problemJSON(c, http.StatusInternalServerError, "internal_error", err.Error())
		}
		return
	}
	metrics.SlackInstall.WithLabelValues("success").Inc()
	c.Redirect(http.StatusFound, redirectURL)
}

// SetDefaultChannel handles PUT /api/v1/tenant/integrations/slack/default-channel (T-6).
func (h *SlackHandler) SetDefaultChannel(c *gin.Context) {
	tenantID := middleware.TenantID(c)
	if tenantID == "" {
		problemJSON(c, http.StatusUnauthorized, "missing_identity_headers", "")
		return
	}

	var body struct {
		ChannelRef string `json:"channel_ref"`
	}
	if err := c.ShouldBindJSON(&body); err != nil {
		problemJSON(c, http.StatusBadRequest, "invalid_body", err.Error())
		return
	}
	if body.ChannelRef == "" {
		problemJSON(c, http.StatusBadRequest, "missing_field", "channel_ref is required")
		return
	}

	ctx := c.Request.Context()
	tID, _ := uuid.Parse(tenantID)

	var updated bool
	if err := runInTxTenantOnly(ctx, h.pool, tenantID, func(ctx context.Context, tx pgcommon.Tx) error {
		var err error
		updated, err = h.chatRepo.SetDefaultChannel(ctx, tx, tID, "slack", body.ChannelRef)
		return err
	}); err != nil {
		problemJSON(c, http.StatusInternalServerError, "internal_error", err.Error())
		return
	}
	if !updated {
		problemJSON(c, http.StatusConflict, "integration_not_installed", "no active Slack integration")
		return
	}
	c.Status(http.StatusOK)
}

// Uninstall handles DELETE /api/v1/tenant/integrations/slack (T-7).
func (h *SlackHandler) Uninstall(c *gin.Context) {
	tenantID := middleware.TenantID(c)
	userID := middleware.UserID(c)
	if tenantID == "" {
		problemJSON(c, http.StatusUnauthorized, "missing_identity_headers", "")
		return
	}

	// Revoke looks up by platform tenant ID (not Slack team ID), revokes the bot
	// token at Slack, cancels pending deliveries (ST-5), and triggers I-1.
	if err := h.svc.Revoke(c.Request.Context(), tenantID, userID); err != nil {
		if err.Error() == "integration_not_installed" {
			problemJSON(c, http.StatusConflict, "integration_not_installed", "")
			return
		}
		problemJSON(c, http.StatusInternalServerError, "internal_error", err.Error())
		return
	}
	c.Status(http.StatusNoContent)
}
