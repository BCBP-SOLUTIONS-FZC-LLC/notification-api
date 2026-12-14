package handler

import (
	"net/http"

	"github.com/BCBP-SOLUTIONS-FZC-LLC/notification-api/internal/core/domain"
	"github.com/BCBP-SOLUTIONS-FZC-LLC/notification-api/internal/core/port"
	"github.com/gin-gonic/gin"
	"github.com/google/uuid"
)

// SystemSendHandler covers I-1 (POST /internal/v1/notifications/system).
// Admission is by Istio AuthorizationPolicy (notification-jobs SA only); no JWT check here.
type SystemSendHandler struct {
	svc port.SystemSendService
}

// NewSystemSendHandler creates a SystemSendHandler.
func NewSystemSendHandler(svc port.SystemSendService) *SystemSendHandler {
	return &SystemSendHandler{svc: svc}
}

// Send handles POST /internal/v1/notifications/system (I-1).
func (h *SystemSendHandler) Send(c *gin.Context) {
	var body struct {
		TypeCode   string `json:"type_code"`
		TenantID   string `json:"tenant_id"`
		Recipients []struct {
			UserID string `json:"user_id"`
		} `json:"recipients"`
		Data map[string]any `json:"data"`
	}
	if err := c.ShouldBindJSON(&body); err != nil {
		problemJSON(c, http.StatusBadRequest, "invalid_body", err.Error())
		return
	}

	tenantID, err := uuid.Parse(body.TenantID)
	if err != nil {
		problemJSON(c, http.StatusBadRequest, "invalid_uuid", "tenant_id must be a UUID")
		return
	}
	if len(body.Recipients) == 0 {
		problemJSON(c, http.StatusBadRequest, "missing_field", "recipients is required and must be non-empty")
		return
	}

	recipients := make([]uuid.UUID, 0, len(body.Recipients))
	for _, r := range body.Recipients {
		uid, err := uuid.Parse(r.UserID)
		if err != nil {
			problemJSON(c, http.StatusBadRequest, "invalid_uuid", "recipient user_id must be a UUID")
			return
		}
		recipients = append(recipients, uid)
	}

	req := domain.SystemSendRequest{
		TypeCode:   body.TypeCode,
		TenantID:   tenantID,
		Recipients: recipients,
		Data:       body.Data,
	}

	accepted, err := h.svc.Execute(c.Request.Context(), req)
	if err != nil {
		if err.Error() == "invalid_type_code" {
			problemJSON(c, http.StatusBadRequest, "invalid_type_code", "type_code is not a system-send type")
			return
		}
		problemJSON(c, http.StatusInternalServerError, "internal_error", err.Error())
		return
	}

	c.JSON(http.StatusAccepted, gin.H{"accepted": accepted})
}
