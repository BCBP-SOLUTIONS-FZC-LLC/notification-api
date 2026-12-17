package handler

import (
	"context"
	"net/http"

	"github.com/BCBP-SOLUTIONS-FZC-LLC/notification-api/internal/adapter/inbound/http/middleware"
	"github.com/BCBP-SOLUTIONS-FZC-LLC/notification-api/internal/adapter/outbound/postgres"
	pgcommon "github.com/BCBP-SOLUTIONS-FZC-LLC/platform-pgcommon/v2/pkg/pgcommon"
	"github.com/gin-gonic/gin"
	"github.com/google/uuid"
)

// ChatLinksHandler covers U-10, U-11, U-12.
type ChatLinksHandler struct {
	pool     *pgcommon.Pool
	chatRepo *repo.ChatRepo
}

// NewChatLinksHandler creates a ChatLinksHandler.
func NewChatLinksHandler(pool *pgcommon.Pool) *ChatLinksHandler {
	return &ChatLinksHandler{pool: pool, chatRepo: &repo.ChatRepo{}}
}

func validProvider(provider string) bool {
	return provider == "slack" || provider == "teams"
}

// Relink handles POST /api/v1/me/chat-links/:provider/relink (U-10).
//
// @Summary      Request a chat-link relink
// @Description  Sets the caller's chat-link status to "matched" for the specified provider (slack or teams), signalling that the user wants to reconnect their chat identity. Returns 409 if the integration is not installed. Requires x-tenant-id and x-user-id headers.
// @Tags         me
// @Accept       json
// @Produce      json
// @Param        provider  path  string  true  "Chat provider (slack or teams)"
// @Success      202  "accepted"
// @Failure      400  {object}  map[string]string
// @Failure      401  {object}  map[string]string
// @Failure      409  {object}  map[string]string
// @Failure      500  {object}  map[string]string
// @Security     UserID
// @Security     TenantID
// @Security     TenantRoles
// @Router       /api/v1/me/chat-links/{provider}/relink [post]
func (h *ChatLinksHandler) Relink(c *gin.Context) {
	tenantID := middleware.TenantID(c)
	userID := middleware.UserID(c)
	provider := c.Param("provider")

	if tenantID == "" || userID == "" {
		problemJSON(c, http.StatusUnauthorized, "missing_identity_headers", "")
		return
	}
	if !validProvider(provider) {
		problemJSON(c, http.StatusBadRequest, "invalid_provider", "provider must be slack or teams")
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

	err = runInTx(ctx, h.pool, tenantID, userID, func(ctx context.Context, tx pgcommon.Tx) error {
		ci, err := h.chatRepo.GetActiveIntegration(ctx, tx, tID, provider)
		if err != nil {
			return err
		}
		if ci == nil {
			return errCode("integration_not_installed")
		}
		return h.chatRepo.UpsertUserLinkStatus(ctx, tx, tID, uID, ci.ID, "matched")
	})
	if err != nil {
		if isErrCode(err, "integration_not_installed") {
			problemJSON(c, http.StatusConflict, "integration_not_installed", "")
			return
		}
		problemJSON(c, http.StatusInternalServerError, "internal_error", err.Error())
		return
	}
	c.Status(http.StatusAccepted)
}

// Confirm handles POST /api/v1/me/chat-links/:provider/confirm (U-11).
//
// @Summary      Confirm a chat-link
// @Description  Advances the caller's chat-link status from "matched" to "confirmed" for the specified provider (slack or teams). Returns 409 if no matched link exists. Requires x-tenant-id and x-user-id headers.
// @Tags         me
// @Accept       json
// @Produce      json
// @Param        provider  path  string  true  "Chat provider (slack or teams)"
// @Success      200  {object}  map[string]interface{}
// @Failure      400  {object}  map[string]string
// @Failure      401  {object}  map[string]string
// @Failure      409  {object}  map[string]string
// @Failure      500  {object}  map[string]string
// @Security     UserID
// @Security     TenantID
// @Security     TenantRoles
// @Router       /api/v1/me/chat-links/{provider}/confirm [post]
func (h *ChatLinksHandler) Confirm(c *gin.Context) {
	tenantID := middleware.TenantID(c)
	userID := middleware.UserID(c)
	provider := c.Param("provider")

	if tenantID == "" || userID == "" {
		problemJSON(c, http.StatusUnauthorized, "missing_identity_headers", "")
		return
	}
	if !validProvider(provider) {
		problemJSON(c, http.StatusBadRequest, "invalid_provider", "provider must be slack or teams")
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

	var confirmed bool
	err = runInTx(ctx, h.pool, tenantID, userID, func(ctx context.Context, tx pgcommon.Tx) error {
		ci, err := h.chatRepo.GetActiveIntegration(ctx, tx, tID, provider)
		if err != nil {
			return err
		}
		if ci == nil {
			return errCode("link_not_matched")
		}
		ok, err := h.chatRepo.ConfirmUserLink(ctx, tx, tID, uID, ci.ID)
		if err != nil {
			return err
		}
		confirmed = ok
		return nil
	})
	if err != nil {
		if isErrCode(err, "link_not_matched") {
			problemJSON(c, http.StatusConflict, "link_not_matched", "")
			return
		}
		problemJSON(c, http.StatusInternalServerError, "internal_error", err.Error())
		return
	}
	if !confirmed {
		problemJSON(c, http.StatusConflict, "link_not_matched", "link status is not matched")
		return
	}
	c.Status(http.StatusOK)
}

// Unlink handles DELETE /api/v1/me/chat-links/:provider (U-12).
//
// @Summary      Unlink a chat provider
// @Description  Sets the caller's chat-link status to "unlinked" for the specified provider (slack or teams). Idempotent — returns 204 even if no active integration or link exists. Requires x-tenant-id and x-user-id headers.
// @Tags         me
// @Accept       json
// @Produce      json
// @Param        provider  path  string  true  "Chat provider (slack or teams)"
// @Success      204  "no content"
// @Failure      400  {object}  map[string]string
// @Failure      401  {object}  map[string]string
// @Failure      500  {object}  map[string]string
// @Security     UserID
// @Security     TenantID
// @Security     TenantRoles
// @Router       /api/v1/me/chat-links/{provider} [delete]
func (h *ChatLinksHandler) Unlink(c *gin.Context) {
	tenantID := middleware.TenantID(c)
	userID := middleware.UserID(c)
	provider := c.Param("provider")

	if tenantID == "" || userID == "" {
		problemJSON(c, http.StatusUnauthorized, "missing_identity_headers", "")
		return
	}
	if !validProvider(provider) {
		problemJSON(c, http.StatusBadRequest, "invalid_provider", "provider must be slack or teams")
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

	err = runInTx(ctx, h.pool, tenantID, userID, func(ctx context.Context, tx pgcommon.Tx) error {
		ci, err := h.chatRepo.GetActiveIntegration(ctx, tx, tID, provider)
		if err != nil {
			return err
		}
		if ci == nil {
			return nil // idempotent: no active integration = nothing to unlink
		}
		return h.chatRepo.UnlinkUser(ctx, tx, tID, uID, ci.ID)
	})
	if err != nil {
		problemJSON(c, http.StatusInternalServerError, "internal_error", err.Error())
		return
	}
	c.Status(http.StatusNoContent)
}
