package handler

import (
	"net/http"
	"strconv"
	"strings"

	"github.com/BCBP-SOLUTIONS-FZC-LLC/notification-api/internal/adapter/inbound/http/middleware"
	"github.com/BCBP-SOLUTIONS-FZC-LLC/notification-api/internal/adapter/outbound/postgres"
	"github.com/BCBP-SOLUTIONS-FZC-LLC/notification-api/internal/service"
	"github.com/gin-gonic/gin"
	"github.com/google/uuid"
)

// InboxHandler covers U-1, U-3, U-4, U-5, U-6.
type InboxHandler struct {
	svc *service.InboxService
}

// NewInboxHandler creates an InboxHandler.
func NewInboxHandler(svc *service.InboxService) *InboxHandler {
	return &InboxHandler{svc: svc}
}

var validCategories = map[string]bool{
	"security": true, "billing": true, "usage": true,
	"work": true, "access": true, "account": true, "tenant": true,
}

// List handles GET /api/v1/notifications (U-1).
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

	params := repo.ListInboxParams{
		TenantID:   tID,
		UserID:     uID,
		UnreadOnly: unreadOnly,
		Category:   category,
		Limit:      limit,
	}

	if cursor := c.Query("cursor"); cursor != "" {
		decoded, err := repo.DecodeCursor(cursor)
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
		enc := repo.EncodeCursor(last.CreatedAt, last.ID)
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
