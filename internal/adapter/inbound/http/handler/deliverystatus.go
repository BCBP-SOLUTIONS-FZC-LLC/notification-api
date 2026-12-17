package handler

import (
	"context"
	"net/http"

	"github.com/BCBP-SOLUTIONS-FZC-LLC/notification-api/internal/adapter/inbound/http/middleware"
	"github.com/BCBP-SOLUTIONS-FZC-LLC/notification-api/internal/adapter/outbound/postgres"
	"github.com/BCBP-SOLUTIONS-FZC-LLC/notification-api/internal/adapter/outbound/userprofile"
	domain "github.com/BCBP-SOLUTIONS-FZC-LLC/notification-api/internal/core/domain"
	pgcommon "github.com/BCBP-SOLUTIONS-FZC-LLC/platform-pgcommon/v2/pkg/pgcommon"
	"github.com/gin-gonic/gin"
	"github.com/google/uuid"
)

// DeliveryStatusHandler covers T-12 (GET /api/v1/tenant/users/:id/delivery-status).
type DeliveryStatusHandler struct {
	pool       *pgcommon.Pool
	suppRepo   *repo.SuppressionRepo
	chatRepo   *repo.ChatRepo
	pushRepo   *repo.PushDeviceRepo
	addrHasher addrHasher
	upClient   *userprofile.Client
}

// NewDeliveryStatusHandler creates a DeliveryStatusHandler.
func NewDeliveryStatusHandler(pool *pgcommon.Pool, hasher addrHasher, upClient *userprofile.Client) *DeliveryStatusHandler {
	return &DeliveryStatusHandler{
		pool:       pool,
		suppRepo:   &repo.SuppressionRepo{},
		chatRepo:   &repo.ChatRepo{},
		pushRepo:   &repo.PushDeviceRepo{},
		addrHasher: hasher,
		upClient:   upClient,
	}
}

// Get handles GET /api/v1/tenant/users/:id/delivery-status (T-12).
//
// Response shape (LLD §5.4 T-12):
//
//	{user_id, email:{status}, push:{active_device_count}, slack:{status}, teams:{status}}
//
// @Summary      Get delivery status for a user
// @Description  Returns the notification delivery channel status for the specified user within the tenant: email (ok/suppressed/none), active push device count, and Slack/Teams chat-link status. Calls User Profile service to resolve the email address. Requires x-tenant-id header and tenant_admin or tenant_owner role.
// @Tags         integrations
// @Accept       json
// @Produce      json
// @Param        id  path  string  true  "Target user UUID"
// @Success      200  {object}  map[string]interface{}
// @Failure      400  {object}  map[string]string
// @Failure      401  {object}  map[string]string
// @Failure      500  {object}  map[string]string
// @Failure      503  {object}  map[string]string
// @Security     UserID
// @Security     TenantID
// @Security     TenantRoles
// @Router       /api/v1/tenant/users/{id}/delivery-status [get]
func (h *DeliveryStatusHandler) Get(c *gin.Context) {
	tenantID := middleware.TenantID(c)
	targetUserIDStr := c.Param("id")
	if tenantID == "" {
		problemJSON(c, http.StatusUnauthorized, "missing_identity_headers", "")
		return
	}
	targetUserID, err := uuid.Parse(targetUserIDStr)
	if err != nil {
		problemJSON(c, http.StatusBadRequest, "invalid_uuid", "user id must be a UUID")
		return
	}

	tID, err := uuid.Parse(tenantID)
	if err != nil {
		problemJSON(c, http.StatusBadRequest, "invalid_uuid", "tenant_id is not a valid UUID")
		return
	}
	ctx := c.Request.Context()

	type emailStatus struct {
		Status string `json:"status"` // "ok" | "suppressed" | "none"
	}
	type pushStatus struct {
		ActiveDeviceCount int `json:"active_device_count"`
	}
	type chatStatus struct {
		Status string `json:"status"`
	}
	type response struct {
		UserID string      `json:"user_id"`
		Email  emailStatus `json:"email"`
		Push   pushStatus  `json:"push"`
		Slack  chatStatus  `json:"slack"`
		Teams  chatStatus  `json:"teams"`
	}

	resp := response{
		UserID: targetUserIDStr,
		Email:  emailStatus{Status: "none"},
		Push:   pushStatus{},
		Slack:  chatStatus{Status: "not_installed"},
		Teams:  chatStatus{Status: "not_installed"},
	}

	// --- Email: call User Profile for email address, then check suppression ---
	nc, err := h.upClient.GetNotificationContext(ctx, tenantID, targetUserIDStr)
	if err != nil {
		problemJSON(c, http.StatusServiceUnavailable, "dependency_unavailable", "user profile unavailable")
		return
	}
	if nc.Email != nil && *nc.Email != "" {
		hash := h.addrHasher.Email(*nc.Email)
		var suppResult domain.SuppressionResult
		// Suppression table has no RLS — no GUC needed.
		_ = runInTxNoGUC(ctx, h.pool, func(ctx context.Context, tx pgcommon.Tx) error {
			var e error
			suppResult, e = h.suppRepo.Find(ctx, tx, hash)
			return e
		})
		if suppResult.Suppressed {
			resp.Email.Status = "suppressed"
		} else {
			resp.Email.Status = "ok"
		}
	}

	// --- Push: count active devices (tenant-scoped, no specific user GUC needed) ---
	if err := runInTxTenantOnly(ctx, h.pool, tenantID, func(ctx context.Context, tx pgcommon.Tx) error {
		devices, err := h.pushRepo.ListActive(ctx, tx, tID, targetUserID)
		if err != nil {
			return err
		}
		resp.Push.ActiveDeviceCount = len(devices)
		return nil
	}); err != nil {
		problemJSON(c, http.StatusInternalServerError, "internal_error", err.Error())
		return
	}

	// --- Slack / Teams: check integrations and user link status ---
	if err := runInTxTenantOnly(ctx, h.pool, tenantID, func(ctx context.Context, tx pgcommon.Tx) error {
		integrations, err := h.chatRepo.ListIntegrations(ctx, tx, tID)
		if err != nil {
			return err
		}
		links, err := h.chatRepo.GetUserLinksByTenantUser(ctx, tx, tID, targetUserID)
		if err != nil {
			return err
		}

		intByProvider := map[string]*domain.ChatIntegration{}
		for i := range integrations {
			v := integrations[i]
			intByProvider[v.Provider] = &v
		}
		linkByIntID := map[uuid.UUID]*domain.ChatUserLink{}
		for i := range links {
			l := links[i]
			linkByIntID[l.IntegrationID] = &l
		}

		for _, provider := range []string{"slack", "teams"} {
			ci := intByProvider[provider]
			if ci == nil || ci.State != "active" {
				continue
			}
			link := linkByIntID[ci.ID]
			status := "unlinked"
			if link != nil {
				status = link.Status
			}
			switch provider {
			case "slack":
				resp.Slack.Status = status
			case "teams":
				resp.Teams.Status = status
			}
		}
		return nil
	}); err != nil {
		problemJSON(c, http.StatusInternalServerError, "internal_error", err.Error())
		return
	}

	c.JSON(http.StatusOK, resp)
}
