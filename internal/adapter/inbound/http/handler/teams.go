package handler

import (
	"context"
	"net/http"

	"github.com/BCBP-SOLUTIONS-FZC-LLC/notification-api/internal/adapter/inbound/http/middleware"
	"github.com/BCBP-SOLUTIONS-FZC-LLC/notification-api/internal/adapter/outbound/metrics"
	"github.com/BCBP-SOLUTIONS-FZC-LLC/notification-api/internal/adapter/outbound/postgres"
	"github.com/BCBP-SOLUTIONS-FZC-LLC/notification-api/internal/service"
	pgcommon "github.com/BCBP-SOLUTIONS-FZC-LLC/platform-pgcommon/v2/pkg/pgcommon"
	"github.com/gin-gonic/gin"
	"github.com/google/uuid"
)

// TeamsHandler covers T-8..T-11.
type TeamsHandler struct {
	pool     *pgcommon.Pool
	chatRepo *repo.ChatRepo
	svc      *service.TeamsService
}

// NewTeamsHandler creates a TeamsHandler.
func NewTeamsHandler(pool *pgcommon.Pool, svc *service.TeamsService) *TeamsHandler {
	return &TeamsHandler{pool: pool, chatRepo: &repo.ChatRepo{}, svc: svc}
}

// Install handles POST /api/v1/tenant/integrations/teams/install (T-8).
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
func (h *TeamsHandler) Callback(c *gin.Context) {
	state := c.Query("state")
	entraTeamID := c.Query("tenant")
	adminConsent := c.Query("admin_consent")

	redirectURL, err := h.svc.HandleCallback(c.Request.Context(), state, entraTeamID, adminConsent)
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
	}
	c.Redirect(http.StatusFound, redirectURL)
}

// SetDefaultChannel handles PUT /api/v1/tenant/integrations/teams/default-channel (T-10).
func (h *TeamsHandler) SetDefaultChannel(c *gin.Context) {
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
	c.Status(http.StatusNoContent)
}
