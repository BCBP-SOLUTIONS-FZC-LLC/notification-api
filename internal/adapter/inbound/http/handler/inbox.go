package handler

import (
	"net/http"
	"strconv"
	"strings"

	"github.com/BCBP-SOLUTIONS-FZC-LLC/notification-api/internal/adapter/inbound/http/middleware"
	domain "github.com/BCBP-SOLUTIONS-FZC-LLC/notification-api/internal/core/domain"
	"github.com/BCBP-SOLUTIONS-FZC-LLC/notification-api/internal/core/port"
	"github.com/gin-gonic/gin"
	"github.com/google/uuid"
)

// InboxHandler covers U-1, U-3, U-4, U-5, U-6.
type InboxHandler struct {
	svc port.InboxService
}

// NewInboxHandler creates an InboxHandler.
func NewInboxHandler(svc port.InboxService) *InboxHandler {
	return &InboxHandler{svc: svc}
}

var validCategories = map[string]bool{
	"security": true, "billing": true, "usage": true,
	"work": true, "access": true, "account": true, "tenant": true,
}

// List handles GET /api/v1/notifications (U-1).
//
// @Summary      List inbox notifications
// @Description  Returns a cursor-paginated list of in-app notifications for the authenticated user. Supports filtering by category and unread-only. Requires x-tenant-id and x-user-id headers.
// @Tags         inbox
// @Accept       json
// @Produce      json
// @Param        limit     query  integer  false  "Number of items to return (1–100, default 20)"
// @Param        cursor    query  string   false  "Opaque pagination cursor from a previous response"
// @Param        category  query  string   false  "Filter by category (security, billing, usage, work, access, account, tenant)"
// @Param        unread    query  boolean  false  "If true, return only unread notifications"
// @Success      200  {object}  map[string]interface{}
// @Failure      400  {object}  map[string]string
// @Failure      401  {object}  map[string]string
// @Failure      500  {object}  map[string]string
// @Security     UserID
// @Security     TenantID
// @Security     TenantRoles
// @Router       /api/v1/notifications [get]
func (h *InboxHandler) List(c *gin.Context) {
	tenantID := middleware.TenantID(c)
	userID := middleware.UserID(c)
	if tenantID == "" || userID == "" {
		problemJSON(c, http.StatusUnauthorized, "missing_identity_headers", "")
		return
	}

	tID, err := uuid.Parse(tenantID)
	if err != nil {
		problemJSON(c, http.StatusUnauthorized, "missing_identity_headers", "")
		return
	}
	uID, err := uuid.Parse(userID)
	if err != nil {
		problemJSON(c, http.StatusUnauthorized, "missing_identity_headers", "")
		return
	}

	limitStr := c.DefaultQuery("limit", "20")
	limit, err := strconv.Atoi(limitStr)
	if err != nil || limit < 1 || limit > 100 {
		problemJSON(c, http.StatusBadRequest, "invalid_limit", "limit must be 1–100")
		return
	}

	category := c.Query("category")
	if category != "" && !validCategories[category] {
		problemJSON(c, http.StatusBadRequest, "invalid_category", "unknown category")
		return
	}

	unreadStr := c.Query("unread")
	unreadOnly := strings.EqualFold(unreadStr, "true")

	params := domain.ListInboxParams{
		TenantID:   tID,
		UserID:     uID,
		UnreadOnly: unreadOnly,
		Category:   category,
		Limit:      limit,
	}

	if cursor := c.Query("cursor"); cursor != "" {
		decoded, err := domain.DecodeCursor(cursor)
		if err != nil {
			problemJSON(c, http.StatusBadRequest, "invalid_cursor", "")
			return
		}
		params.Cursor = &decoded
	}

	items, err := h.svc.List(c.Request.Context(), tenantID, userID, params)
	if err != nil {
		problemJSON(c, http.StatusInternalServerError, "internal_error", err.Error())
		return
	}

	// Caller fetched limit+1 rows; drop the extra and encode the cursor.
	var nextCursor *string
	if len(items) > limit {
		last := items[limit-1]
		enc := domain.EncodeCursor(last.CreatedAt, last.ID)
		nextCursor = &enc
		items = items[:limit]
	}

	type itemJSON struct {
		ID            uuid.UUID `json:"id"`
		TypeCode      string    `json:"type_code"`
		Urgency       string    `json:"urgency"`
		Title         string    `json:"title"`
		Body          string    `json:"body"`
		DeepLink      string    `json:"deep_link"`
		CollapseCount int       `json:"collapse_count"`
		CreatedAt     string    `json:"created_at"`
		ReadAt        *string   `json:"read_at"`
		ArchivedAt    *string   `json:"archived_at"`
	}

	out := make([]itemJSON, 0, len(items))
	for _, n := range items {
		it := itemJSON{
			ID:            n.ID,
			TypeCode:      n.TypeCode,
			Urgency:       n.Urgency,
			Title:         n.Title,
			Body:          n.Body,
			DeepLink:      n.DeepLink,
			CollapseCount: n.CollapseCount,
			CreatedAt:     n.CreatedAt.Format(rfc3339),
		}
		if n.ReadAt != nil {
			s := n.ReadAt.Format(rfc3339)
			it.ReadAt = &s
		}
		if n.ArchivedAt != nil {
			s := n.ArchivedAt.Format(rfc3339)
			it.ArchivedAt = &s
		}
		out = append(out, it)
	}

	c.JSON(http.StatusOK, gin.H{"items": out, "next_cursor": nextCursor})
}

// UnreadCount handles GET /api/v1/notifications/unread-count (U-3).
//
// @Summary      Get unread notification count
// @Description  Returns the total number of unread in-app notifications for the authenticated user. Count is served from Valkey cache with Postgres fallback. Requires x-tenant-id and x-user-id headers.
// @Tags         inbox
// @Accept       json
// @Produce      json
// @Success      200  {object}  map[string]interface{}
// @Failure      401  {object}  map[string]string
// @Failure      500  {object}  map[string]string
// @Security     UserID
// @Security     TenantID
// @Security     TenantRoles
// @Router       /api/v1/notifications/unread-count [get]
func (h *InboxHandler) UnreadCount(c *gin.Context) {
	tenantID := middleware.TenantID(c)
	userID := middleware.UserID(c)
	if tenantID == "" || userID == "" {
		problemJSON(c, http.StatusUnauthorized, "missing_identity_headers", "")
		return
	}

	count, err := h.svc.UnreadCount(c.Request.Context(), tenantID, userID)
	if err != nil {
		problemJSON(c, http.StatusInternalServerError, "internal_error", err.Error())
		return
	}
	c.JSON(http.StatusOK, gin.H{"count": count})
}

// MarkRead handles POST /api/v1/notifications/:id/read (U-4).
//
// @Summary      Mark a notification as read
// @Description  Marks the specified notification as read for the authenticated user. Returns 404 if the notification does not exist under the caller's tenant/user scope. Requires x-tenant-id and x-user-id headers.
// @Tags         inbox
// @Accept       json
// @Produce      json
// @Param        id  path  string  true  "Notification UUID"
// @Success      204  "no content"
// @Failure      400  {object}  map[string]string
// @Failure      401  {object}  map[string]string
// @Failure      404  {object}  map[string]string
// @Failure      500  {object}  map[string]string
// @Security     UserID
// @Security     TenantID
// @Security     TenantRoles
// @Router       /api/v1/notifications/{id}/read [post]
func (h *InboxHandler) MarkRead(c *gin.Context) {
	tenantID := middleware.TenantID(c)
	userID := middleware.UserID(c)
	notifID := c.Param("id")

	if tenantID == "" || userID == "" {
		problemJSON(c, http.StatusUnauthorized, "missing_identity_headers", "")
		return
	}
	if _, err := uuid.Parse(notifID); err != nil {
		problemJSON(c, http.StatusBadRequest, "invalid_uuid", "")
		return
	}

	err := h.svc.MarkRead(c.Request.Context(), tenantID, userID, notifID)
	if err != nil {
		switch err.Error() {
		case "notification_not_found":
			problemJSON(c, http.StatusNotFound, "notification_not_found", "")
		case "invalid_uuid":
			problemJSON(c, http.StatusBadRequest, "invalid_uuid", "")
		default:
			problemJSON(c, http.StatusInternalServerError, "internal_error", err.Error())
		}
		return
	}
	c.Status(http.StatusNoContent)
}

// MarkAllRead handles POST /api/v1/notifications/read-all (U-5).
//
// @Summary      Mark all notifications as read
// @Description  Marks all unread in-app notifications as read for the authenticated user within the tenant. Requires x-tenant-id and x-user-id headers.
// @Tags         inbox
// @Accept       json
// @Produce      json
// @Success      204  "no content"
// @Failure      401  {object}  map[string]string
// @Failure      500  {object}  map[string]string
// @Security     UserID
// @Security     TenantID
// @Security     TenantRoles
// @Router       /api/v1/notifications/read-all [post]
func (h *InboxHandler) MarkAllRead(c *gin.Context) {
	tenantID := middleware.TenantID(c)
	userID := middleware.UserID(c)
	if tenantID == "" || userID == "" {
		problemJSON(c, http.StatusUnauthorized, "missing_identity_headers", "")
		return
	}

	if err := h.svc.MarkAllRead(c.Request.Context(), tenantID, userID); err != nil {
		problemJSON(c, http.StatusInternalServerError, "internal_error", err.Error())
		return
	}
	c.Status(http.StatusNoContent)
}

// Archive handles POST /api/v1/notifications/:id/archive (U-6).
//
// @Summary      Archive a notification
// @Description  Archives the specified in-app notification for the authenticated user. The notification is hidden from the default inbox view but remains stored. Requires x-tenant-id and x-user-id headers.
// @Tags         inbox
// @Accept       json
// @Produce      json
// @Param        id  path  string  true  "Notification UUID"
// @Success      204  "no content"
// @Failure      400  {object}  map[string]string
// @Failure      401  {object}  map[string]string
// @Failure      500  {object}  map[string]string
// @Security     UserID
// @Security     TenantID
// @Security     TenantRoles
// @Router       /api/v1/notifications/{id}/archive [post]
func (h *InboxHandler) Archive(c *gin.Context) {
	tenantID := middleware.TenantID(c)
	userID := middleware.UserID(c)
	notifID := c.Param("id")

	if tenantID == "" || userID == "" {
		problemJSON(c, http.StatusUnauthorized, "missing_identity_headers", "")
		return
	}
	if _, err := uuid.Parse(notifID); err != nil {
		problemJSON(c, http.StatusBadRequest, "invalid_uuid", "")
		return
	}

	if err := h.svc.Archive(c.Request.Context(), tenantID, userID, notifID); err != nil {
		if err.Error() == "invalid_uuid" {
			problemJSON(c, http.StatusBadRequest, "invalid_uuid", "")
			return
		}
		problemJSON(c, http.StatusInternalServerError, "internal_error", err.Error())
		return
	}
	c.Status(http.StatusNoContent)
}
