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

// ChannelsHandler covers U-9 (GET /api/v1/me/channels).
type ChannelsHandler struct {
	pool            *pgcommon.Pool
	pushRepo        *repo.PushDeviceRepo
	chatRepo        *repo.ChatRepo
	suppressionRepo *repo.SuppressionRepo
	upClient        *userprofile.Client
	addrHasher      addrHasher
}

// addrHasher abstracts notification-common/pkg/addr.Hasher.
type addrHasher interface {
	Email(addr string) []byte
}

// NewChannelsHandler creates a ChannelsHandler.
func NewChannelsHandler(pool *pgcommon.Pool, upClient *userprofile.Client, hasher addrHasher) *ChannelsHandler {
	return &ChannelsHandler{
		pool:            pool,
		pushRepo:        &repo.PushDeviceRepo{},
		chatRepo:        &repo.ChatRepo{},
		suppressionRepo: &repo.SuppressionRepo{},
		upClient:        upClient,
		addrHasher:      hasher,
	}
}

// Channels handles GET /api/v1/me/channels (U-9).
//
// @Summary      Get caller's notification channel status
// @Description  Returns the current delivery channel status for the authenticated user: email (verified/suppressed/none), active push devices, and Slack/Teams chat-link status (confirmed/matched/unlinked/unavailable/not_installed). Calls User Profile service to resolve the email address. Requires x-tenant-id and x-user-id headers.
// @Tags         me
// @Accept       json
// @Produce      json
// @Success      200  {object}  map[string]interface{}
// @Failure      401  {object}  map[string]string
// @Failure      500  {object}  map[string]string
// @Failure      503  {object}  map[string]string
// @Security     UserID
// @Security     TenantID
// @Security     TenantRoles
// @Router       /api/v1/me/channels [get]
func (h *ChannelsHandler) Channels(c *gin.Context) {
	tenantID := middleware.TenantID(c)
	userID := middleware.UserID(c)
	if tenantID == "" || userID == "" {
		problemJSON(c, http.StatusUnauthorized, "missing_identity_headers", "")
		return
	}

	tID, err := uuid.Parse(tenantID)
	if err != nil {
		problemJSON(c, http.StatusBadRequest, "invalid_uuid", "tenant_id is not a valid UUID")
		return
	}
	uID, err := uuid.Parse(userID)
	if err != nil {
		problemJSON(c, http.StatusBadRequest, "invalid_uuid", "user_id is not a valid UUID")
		return
	}
	ctx := c.Request.Context()

	type emailStatus struct {
		Status string `json:"status"` // "verified" | "suppressed" | "none"
	}
	type deviceInfo struct {
		ID       uuid.UUID `json:"id"`
		Platform string    `json:"platform"`
		Label    *string   `json:"label"`
	}
	type pushStatus struct {
		Devices []deviceInfo `json:"devices"`
	}
	type chatStatus struct {
		Status string `json:"status"` // "confirmed"|"matched"|"unlinked"|"unavailable"|"not_installed"
	}

	resp := struct {
		Email emailStatus `json:"email"`
		Push  pushStatus  `json:"push"`
		Slack chatStatus  `json:"slack"`
		Teams chatStatus  `json:"teams"`
	}{
		Email: emailStatus{Status: "none"},
		Push:  pushStatus{Devices: []deviceInfo{}},
		Slack: chatStatus{Status: "not_installed"},
		Teams: chatStatus{Status: "not_installed"},
	}

	// --- Email: call User Profile for email, then check suppression ---
	nc, err := h.upClient.GetNotificationContext(ctx, tenantID, userID)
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
			suppResult, e = h.suppressionRepo.Find(ctx, tx, hash)
			return e
		})
		if suppResult.Suppressed {
			resp.Email.Status = "suppressed"
		} else {
			resp.Email.Status = "verified"
		}
	}

	// --- Push: list active devices ---
	if err := runInTx(ctx, h.pool, tenantID, userID, func(ctx context.Context, tx pgcommon.Tx) error {
		devices, err := h.pushRepo.ListActive(ctx, tx, tID, uID)
		if err != nil {
			return err
		}
		for _, d := range devices {
			resp.Push.Devices = append(resp.Push.Devices, deviceInfo{
				ID:       d.ID,
				Platform: d.Platform,
				Label:    d.DeviceLabel,
			})
		}
		return nil
	}); err != nil {
		problemJSON(c, http.StatusInternalServerError, "internal_error", err.Error())
		return
	}

	// --- Slack / Teams: check integrations and user links ---
	if err := runInTx(ctx, h.pool, tenantID, userID, func(ctx context.Context, tx pgcommon.Tx) error {
		integrations, err := h.chatRepo.ListIntegrations(ctx, tx, tID)
		if err != nil {
			return err
		}
		links, err := h.chatRepo.GetUserLinksByTenantUser(ctx, tx, tID, uID)
		if err != nil {
			return err
		}

		intByProvider := map[string]*domain.ChatIntegration{}
		for i := range integrations {
			v := integrations[i]
			intByProvider[v.Provider] = &v
		}
		linkByProvider := map[string]*domain.ChatUserLink{}
		for i := range links {
			l := links[i]
			for _, ci := range integrations {
				if ci.ID == l.IntegrationID {
					linkByProvider[ci.Provider] = &l
					break
				}
			}
		}

		for _, provider := range []string{"slack", "teams"} {
			ci := intByProvider[provider]
			if ci == nil || ci.State != "active" {
				continue
			}
			link := linkByProvider[provider]
			var status string
			if link == nil || link.Status == "unlinked" {
				status = "unlinked"
			} else {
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

// NoopAddrHasher is a placeholder hasher for use before notification-common is linked.
// Replace with addr.NewHasher([]byte(cfg.AddrHMACKey)) once the module is available.
type NoopAddrHasher struct{}

func (n NoopAddrHasher) Email(_ string) []byte { return make([]byte, 32) }
