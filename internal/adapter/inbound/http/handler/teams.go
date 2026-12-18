package handler

import (
	"context"
	"net/http"

	"github.com/BCBP-SOLUTIONS-FZC-LLC/notification-api/internal/adapter/inbound/http/middleware"
	"github.com/BCBP-SOLUTIONS-FZC-LLC/notification-api/internal/adapter/outbound/auditlog"
	"github.com/BCBP-SOLUTIONS-FZC-LLC/notification-api/internal/adapter/outbound/logger"
	"github.com/BCBP-SOLUTIONS-FZC-LLC/notification-api/internal/adapter/outbound/metrics"
	"github.com/BCBP-SOLUTIONS-FZC-LLC/notification-api/internal/adapter/outbound/postgres"
	"github.com/BCBP-SOLUTIONS-FZC-LLC/notification-api/internal/core/port"
	pgcommon "github.com/BCBP-SOLUTIONS-FZC-LLC/platform-pgcommon/v2/pkg/pgcommon"
	"github.com/gin-gonic/gin"
	"github.com/google/uuid"
)

// TeamsHandler covers T-8..T-11.
type TeamsHandler struct {
	pool        *pgcommon.Pool
	chatRepo    *repo.ChatRepo
	svc         port.TeamsService
	auditClient *auditlog.Client
}

// NewTeamsHandler creates a TeamsHandler.
func NewTeamsHandler(pool *pgcommon.Pool, svc port.TeamsService, auditClient *auditlog.Client) *TeamsHandler {
	return &TeamsHandler{pool: pool, chatRepo: &repo.ChatRepo{}, svc: svc, auditClient: auditClient}
}

// Install handles POST /api/v1/tenant/integrations/teams/install (T-8).
//
// @Summary      Start Microsoft Teams OAuth installation
// @Description  Generates a Teams admin consent URL with an HMAC-signed state token and redirects the caller to the Microsoft identity platform. Returns 409 if Teams is already installed for the tenant. Requires x-tenant-id and x-user-id headers and tenant_admin or tenant_owner role.
// @Tags         integrations
// @Accept       json
// @Produce      json
// @Success      302  "redirects to Teams OAuth URL"
// @Failure      401  {object}  map[string]string
// @Failure      409  {object}  map[string]string
// @Failure      500  {object}  map[string]string
// @Security     UserID
// @Security     TenantID
// @Security     TenantRoles
// @Router       /api/v1/tenant/integrations/teams/install [post]
func (h *TeamsHandler) Install(c *gin.Context) {
	tenantID := middleware.TenantID(c)
	userID := middleware.UserID(c)
	if tenantID == "" || userID == "" {
		problemJSON(c, http.StatusUnauthorized, "missing_identity_headers", "")
		return
	}

	redirectURL, err := h.svc.InstallURL(c.Request.Context(), tenantID, userID)
	if err != nil {
		if err.Error() == "already_installed" {
			problemJSON(c, http.StatusConflict, "already_installed", "Teams is already installed for this tenant")
			return
		}
		problemJSON(c, http.StatusInternalServerError, "internal_error", err.Error())
		return
	}
	c.Redirect(http.StatusFound, redirectURL)
}

// Callback handles GET /integrations/teams/callback (T-9).
//
// @Summary      Microsoft Teams OAuth callback
// @Description  Handles the Teams admin consent redirect. Verifies the HMAC state token, records the Entra tenant ID, and redirects to the settings page. If admin_consent is not "True" the install is counted as failed. No gateway auth — identity is proven by the HMAC-signed state parameter. Emits AL-5 audit event on successful consent.
// @Tags         integrations
// @Accept       json
// @Produce      json
// @Param        state          query  string  false  "HMAC-signed state token"
// @Param        tenant         query  string  false  "Entra tenant ID returned by Microsoft"
// @Param        admin_consent  query  string  false  "True if admin consent was granted"
// @Success      302  "redirects to settings page"
// @Failure      400  {object}  map[string]string
// @Failure      409  {object}  map[string]string
// @Failure      500  {object}  map[string]string
// @Router       /integrations/teams/callback [get]
func (h *TeamsHandler) Callback(c *gin.Context) {
	state := c.Query("state")
	entraTeamID := c.Query("tenant")
	adminConsent := c.Query("admin_consent")

	redirectURL, tenantID, installerID, err := h.svc.HandleCallback(c.Request.Context(), state, entraTeamID, adminConsent)
	if err != nil {
		metrics.TeamsInstall.WithLabelValues("failed").Inc()
		if err.Error() == "invalid_state" {
			problemJSON(c, http.StatusBadRequest, "invalid_state", "")
			return
		}
		if err.Error() == "already_installed" {
			problemJSON(c, http.StatusConflict, "already_installed", "")
			return
		}
		problemJSON(c, http.StatusInternalServerError, "internal_error", err.Error())
		return
	}
	// consent_denied redirects still count as "failed" (admin denied admin consent).
	if adminConsent != "True" {
		metrics.TeamsInstall.WithLabelValues("failed").Inc()
	} else {
		metrics.TeamsInstall.WithLabelValues("success").Inc()
		// Best-effort AL-5 audit write for T-9. Fail-open: redirect never gated on audit.
		if h.auditClient != nil {
			if auditErr := h.auditClient.WriteIntegrationInstalled(c.Request.Context(), "teams", tenantID, installerID); auditErr != nil {
				logger.FromGin(c).Warn("audit log AL-5 failed for teams installed",
					map[string]interface{}{"tenant_id": tenantID, "error": auditErr.Error()})
				metrics.AuditLogFailures.Inc()
			}
		}
	}
	c.Redirect(http.StatusFound, redirectURL)
}

// SetDefaultChannel handles PUT /api/v1/tenant/integrations/teams/default-channel (T-10).
//
// @Summary      Set Teams default channel
// @Description  Sets the default Microsoft Teams channel reference for the tenant's Teams integration. The channel_ref is stored and used for broadcast notifications when no user-specific conversation reference exists. Returns 409 if no active Teams integration is found. Requires x-tenant-id header and tenant_admin or tenant_owner role.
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
// @Router       /api/v1/tenant/integrations/teams/default-channel [put]
func (h *TeamsHandler) SetDefaultChannel(c *gin.Context) {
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
		updated, err = h.chatRepo.SetDefaultChannel(ctx, tx, tID, "teams", body.ChannelRef)
		return err
	}); err != nil {
		problemJSON(c, http.StatusInternalServerError, "internal_error", err.Error())
		return
	}
	if !updated {
		problemJSON(c, http.StatusConflict, "integration_not_installed", "no active Teams integration")
		return
	}
	c.Status(http.StatusOK)
}

// Uninstall handles DELETE /api/v1/tenant/integrations/teams (T-11).
//
// @Summary      Uninstall Teams integration
// @Description  Revokes the tenant's Teams integration, cancels pending deliveries, and marks the integration as revoked. Returns 409 if no active Teams integration exists. Emits AL-5 audit event on success. Requires x-tenant-id and x-user-id headers and tenant_admin or tenant_owner role.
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
// @Router       /api/v1/tenant/integrations/teams [delete]
func (h *TeamsHandler) Uninstall(c *gin.Context) {
	tenantID := middleware.TenantID(c)
	userID := middleware.UserID(c)
	if tenantID == "" {
		problemJSON(c, http.StatusUnauthorized, "missing_identity_headers", "")
		return
	}

	if err := h.svc.Uninstall(c.Request.Context(), tenantID, userID); err != nil {
		if err.Error() == "integration_not_installed" {
			problemJSON(c, http.StatusConflict, "integration_not_installed", "")
			return
		}
		problemJSON(c, http.StatusInternalServerError, "internal_error", err.Error())
		return
	}
	// Best-effort AL-5 audit write for T-11. Fail-open: 204 never gated on audit.
	if h.auditClient != nil {
		if auditErr := h.auditClient.WriteIntegrationUninstalled(c.Request.Context(), "teams", tenantID, userID); auditErr != nil {
			logger.FromGin(c).Warn("audit log AL-5 failed for teams uninstalled",
				map[string]interface{}{"tenant_id": tenantID, "error": auditErr.Error()})
			metrics.AuditLogFailures.Inc()
		}
	}
	c.Status(http.StatusNoContent)
}
