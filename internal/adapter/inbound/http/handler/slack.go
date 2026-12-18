package handler

import (
	"context"
	"net/http"
	"strings"

	"github.com/BCBP-SOLUTIONS-FZC-LLC/notification-api/internal/adapter/inbound/http/middleware"
	"github.com/BCBP-SOLUTIONS-FZC-LLC/notification-api/internal/adapter/outbound/auditlog"
	"github.com/BCBP-SOLUTIONS-FZC-LLC/notification-api/internal/adapter/outbound/logger"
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
	pool        *pgcommon.Pool
	chatRepo    *repo.ChatRepo
	svc         port.SlackService
	auditClient *auditlog.Client
}

// NewSlackHandler creates a SlackHandler.
func NewSlackHandler(pool *pgcommon.Pool, svc port.SlackService, auditClient *auditlog.Client) *SlackHandler {
	return &SlackHandler{pool: pool, chatRepo: &repo.ChatRepo{}, svc: svc, auditClient: auditClient}
}

// ListIntegrations handles GET /api/v1/tenant/integrations (T-3).
//
// @Summary      List tenant integrations
// @Description  Returns the installation state for all supported chat integrations (Slack, Teams) for the tenant. Each entry includes state, installer, timestamps, and default channel reference. Requires x-tenant-id header and tenant_admin or tenant_owner role.
// @Tags         integrations
// @Accept       json
// @Produce      json
// @Success      200  {object}  map[string]interface{}
// @Failure      401  {object}  map[string]string
// @Failure      500  {object}  map[string]string
// @Security     UserID
// @Security     TenantID
// @Security     TenantRoles
// @Router       /api/v1/tenant/integrations [get]
func (h *SlackHandler) ListIntegrations(c *gin.Context) {
	tenantID := middleware.TenantID(c)
	if tenantID == "" {
		problemJSON(c, http.StatusUnauthorized, "missing_identity_headers", "")
		return
	}

	tID, err := uuid.Parse(tenantID)
	if err != nil {
		problemJSON(c, http.StatusBadRequest, "invalid_uuid", "tenant_id is not a valid UUID")
		return
	}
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
//
// @Summary      Start Slack OAuth installation
// @Description  Generates a Slack OAuth URL with an HMAC-signed state token and redirects the caller to Slack's authorization page. Returns 409 if Slack is already installed for the tenant. Requires x-tenant-id and x-user-id headers and tenant_admin or tenant_owner role.
// @Tags         integrations
// @Accept       json
// @Produce      json
// @Success      302  "redirects to Slack OAuth URL"
// @Failure      401  {object}  map[string]string
// @Failure      409  {object}  map[string]string
// @Failure      500  {object}  map[string]string
// @Security     UserID
// @Security     TenantID
// @Security     TenantRoles
// @Router       /api/v1/tenant/integrations/slack/install [post]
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
//
// @Summary      Slack OAuth callback
// @Description  Handles the Slack OAuth redirect after user consent. Verifies the HMAC state token, exchanges the authorization code for a bot token, stores credentials in OpenBao, and redirects to the settings page. No gateway auth — identity is proven by the HMAC-signed state parameter. Emits AL-5 audit event on success.
// @Tags         integrations
// @Accept       json
// @Produce      json
// @Param        code   query  string  false  "Slack authorization code"
// @Param        state  query  string  false  "HMAC-signed state token"
// @Param        error  query  string  false  "Error from Slack (e.g. access_denied)"
// @Success      302  "redirects to settings page"
// @Failure      400  {object}  map[string]string
// @Failure      409  {object}  map[string]string
// @Failure      500  {object}  map[string]string
// @Failure      502  {object}  map[string]string
// @Router       /integrations/slack/callback [get]
func (h *SlackHandler) Callback(c *gin.Context) {
	if errParam := c.Query("error"); errParam != "" {
		// User denied Slack consent.
		metrics.SlackInstall.WithLabelValues("failed").Inc()
		c.Redirect(http.StatusFound, "/settings/integrations?slack=consent_denied")
		return
	}

	code := c.Query("code")
	state := c.Query("state")

	redirectURL, tenantID, installerID, err := h.svc.HandleCallback(c.Request.Context(), state, code)
	if err != nil {
		metrics.SlackInstall.WithLabelValues("failed").Inc()
		switch err.Error() {
		case "invalid_state":
			problemJSON(c, http.StatusBadRequest, "invalid_state", "")
		case "already_installed":
			problemJSON(c, http.StatusConflict, "already_installed", "")
		default:
			if strings.HasPrefix(err.Error(), "slack_oauth_failed") {
				// Log the full upstream error server-side; never forward it to the client
				// — it may contain Slack API error strings or internal endpoint details.
				logger.FromGin(c).Warn("slack OAuth exchange failed",
					map[string]interface{}{"error": err.Error()})
				problemJSON(c, http.StatusBadGateway, "slack_oauth_failed", "Slack OAuth exchange failed")
				return
			}
			if strings.HasPrefix(err.Error(), "openbao_unavailable") {
				// Log the full upstream error server-side; never forward it to the client
				// — it may contain OpenBao KV paths that reveal tenant identity structure.
				logger.FromGin(c).Warn("credential store unavailable during Slack callback",
					map[string]interface{}{"error": err.Error()})
				problemJSON(c, http.StatusBadGateway, "openbao_unavailable", "credential store unavailable")
				return
			}
			problemJSON(c, http.StatusInternalServerError, "internal_error", err.Error())
		}
		return
	}
	metrics.SlackInstall.WithLabelValues("success").Inc()
	// Best-effort AL-5 audit write for T-5. Fail-open: redirect is never gated on audit.
	if h.auditClient != nil {
		if auditErr := h.auditClient.WriteIntegrationInstalled(c.Request.Context(), "slack", tenantID, installerID); auditErr != nil {
			logger.FromGin(c).Warn("audit log AL-5 failed for slack installed",
				map[string]interface{}{"tenant_id": tenantID, "error": auditErr.Error()})
			metrics.AuditLogFailures.Inc()
		}
	}
	c.Redirect(http.StatusFound, redirectURL)
}

// SetDefaultChannel handles PUT /api/v1/tenant/integrations/slack/default-channel (T-6).
//
// @Summary      Set Slack default channel
// @Description  Sets the default Slack channel reference for the tenant's Slack integration. The channel_ref is stored and used for broadcast notifications when no user-specific link exists. Returns 409 if no active Slack integration is found. Requires x-tenant-id header and tenant_admin or tenant_owner role.
// @Tags         integrations
// @Accept       json
// @Produce      json
// @Param        body  body  object  true  "request body"
// @Success      200  {object}  map[string]interface{}
// @Failure      400  {object}  map[string]string
// @Failure      401  {object}  map[string]string
// @Failure      409  {object}  map[string]string
// @Failure      500  {object}  map[string]string
// @Security     UserID
// @Security     TenantID
// @Security     TenantRoles
// @Router       /api/v1/tenant/integrations/slack/default-channel [put]
func (h *SlackHandler) SetDefaultChannel(c *gin.Context) {
	tenantID := middleware.TenantID(c)
	if tenantID == "" {
		problemJSON(c, http.StatusUnauthorized, "missing_identity_headers", "")
		return
	}

	var body struct {
		ChannelRef string `json:"channel_ref"`
	}
	if !bindJSON(c, &body) {
		return
	}
	if body.ChannelRef == "" {
		problemJSON(c, http.StatusBadRequest, "missing_field", "channel_ref is required")
		return
	}

	ctx := c.Request.Context()
	tID, err := uuid.Parse(tenantID)
	if err != nil {
		problemJSON(c, http.StatusBadRequest, "invalid_uuid", "tenant_id is not a valid UUID")
		return
	}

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
//
// @Summary      Uninstall Slack integration
// @Description  Revokes the tenant's Slack bot token at Slack, cancels pending deliveries, and marks the integration as revoked. Returns 409 if no active Slack integration exists. Emits AL-5 audit event on success. Requires x-tenant-id and x-user-id headers and tenant_admin or tenant_owner role.
// @Tags         integrations
// @Accept       json
// @Produce      json
// @Success      204  "no content"
// @Failure      401  {object}  map[string]string
// @Failure      409  {object}  map[string]string
// @Failure      500  {object}  map[string]string
// @Security     UserID
// @Security     TenantID
// @Security     TenantRoles
// @Router       /api/v1/tenant/integrations/slack [delete]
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
	// Best-effort AL-5 audit write for T-7. Fail-open: 204 never gated on audit.
	if h.auditClient != nil {
		if auditErr := h.auditClient.WriteIntegrationUninstalled(c.Request.Context(), "slack", tenantID, userID); auditErr != nil {
			logger.FromGin(c).Warn("audit log AL-5 failed for slack uninstalled",
				map[string]interface{}{"tenant_id": tenantID, "error": auditErr.Error()})
			metrics.AuditLogFailures.Inc()
		}
	}
	c.Status(http.StatusNoContent)
}
