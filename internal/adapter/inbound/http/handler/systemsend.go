package handler

import (
	"net/http"
	"strings"

	"github.com/BCBP-SOLUTIONS-FZC-LLC/notification-api/internal/core/domain"
	"github.com/BCBP-SOLUTIONS-FZC-LLC/notification-api/internal/core/port"
	"github.com/gin-gonic/gin"
	"github.com/google/uuid"
)

// SystemSendHandler covers I-1 (POST /internal/v1/notifications/system).
// Admission is dual-layer: Istio AuthorizationPolicy (notification-jobs SA only) is the
// primary gate; RequireInternalCaller provides defence-in-depth by verifying the
// X-Forwarded-Client-Cert XFCC principal at the application layer.
type SystemSendHandler struct {
	svc port.SystemSendService
}

// NewSystemSendHandler creates a SystemSendHandler.
func NewSystemSendHandler(svc port.SystemSendService) *SystemSendHandler {
	return &SystemSendHandler{svc: svc}
}

// Send handles POST /internal/v1/notifications/system (I-1).
//
// @Summary      Send a system notification
// @Description  Sends a system-triggered notification to one or more recipients within a tenant. The type_code must be a registered system-send type in the catalog.
// @Description
// @Description  **Auth:** mesh-only. Primary gate is Istio AuthorizationPolicy (notification-jobs SA). Defence-in-depth: RequireInternalCaller verifies the SPIFFE principal in X-Forwarded-Client-Cert (injected by the Istio sidecar on mTLS connections). The XFCC check is bypassed when NOTIFICATION_JOBS_PRINCIPAL is unset (local dev).
// @Tags         internal
// @Accept       json
// @Produce      json
// @Param        X-Forwarded-Client-Cert  header  string  false  "mTLS SPIFFE principal injected by Istio sidecar (e.g. URI=spiffe://cluster.local/ns/jobs/sa/notification-jobs). Omit in local dev — check is skipped when NOTIFICATION_JOBS_PRINCIPAL env var is empty."
// @Param        body  body  object  true  "request body"
// @Success      202  {object}  map[string]interface{}
// @Failure      400  {object}  map[string]string
// @Failure      403  {object}  map[string]string
// @Failure      500  {object}  map[string]string
// @Router       /internal/v1/notifications/system [post]
func (h *SystemSendHandler) Send(c *gin.Context) {
	var body struct {
		TypeCode   string `json:"type_code"`
		TenantID   string `json:"tenant_id"`
		Recipients []struct {
			UserID string `json:"user_id"`
		} `json:"recipients"`
		Data map[string]any `json:"data"`
	}
	if !bindJSON(c, &body) {
		return
	}

	body.TypeCode = strings.TrimSpace(body.TypeCode)
	if body.TypeCode == "" {
		problemJSON(c, http.StatusBadRequest, "missing_field", "type_code is required")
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
