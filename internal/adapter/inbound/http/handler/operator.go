package handler

import (
	"context"
	"net/http"

	"github.com/BCBP-SOLUTIONS-FZC-LLC/notification-api/internal/adapter/inbound/http/middleware"
	"github.com/BCBP-SOLUTIONS-FZC-LLC/notification-api/internal/adapter/outbound/auditlog"
	"github.com/BCBP-SOLUTIONS-FZC-LLC/notification-api/internal/adapter/outbound/logger"
	"github.com/BCBP-SOLUTIONS-FZC-LLC/notification-api/internal/adapter/outbound/metrics"
	"github.com/BCBP-SOLUTIONS-FZC-LLC/notification-api/internal/adapter/outbound/postgres"
	"github.com/BCBP-SOLUTIONS-FZC-LLC/notification-api/internal/adapter/outbound/ses"
	domain "github.com/BCBP-SOLUTIONS-FZC-LLC/notification-api/internal/core/domain"
	notifdomain "github.com/BCBP-SOLUTIONS-FZC-LLC/notification-common/pkg/domain"
	ncstore "github.com/BCBP-SOLUTIONS-FZC-LLC/notification-common/pkg/store"
	pgcommon "github.com/BCBP-SOLUTIONS-FZC-LLC/platform-pgcommon/v2/pkg/pgcommon"
	"github.com/gin-gonic/gin"
	"github.com/google/uuid"
)

// OperatorHandler covers O-1, O-2, O-3.
type OperatorHandler struct {
	pool         *pgcommon.Pool
	suppRepo     *repo.SuppressionRepo
	deliveryRepo *repo.DeliveryRepo
	addrHasher   addrHasher
	auditClient  *auditlog.Client
	sesDel       ses.Deleter
	// catalogPreviewFn renders a template with a fixture view model for O-1.
	// Wire in a function from notification-common at startup.
	catalogPreviewFn func(typeCode, channel, locale string) (map[string]any, error)
}

// NewOperatorHandler creates an OperatorHandler.
// Tier 3 metrics are package-level in internal/metrics; no metrics arg needed.
func NewOperatorHandler(
	pool *pgcommon.Pool,
	hasher addrHasher,
	auditClient *auditlog.Client,
	previewFn func(typeCode, channel, locale string) (map[string]any, error),
	sesDel ses.Deleter,
) *OperatorHandler {
	return &OperatorHandler{
		pool:             pool,
		suppRepo:         &repo.SuppressionRepo{},
		deliveryRepo:     &repo.DeliveryRepo{},
		addrHasher:       hasher,
		auditClient:      auditClient,
		sesDel:           sesDel,
		catalogPreviewFn: previewFn,
	}
}

var (
	validPreviewChannels = map[string]bool{
		"email": true, "push": true, "slack": true, "teams": true, "in_app": true,
	}
	validPreviewLocales = map[string]bool{"en": true, "ar": true}
)

// Preview handles GET /api/v1/operator/tenants/:tenant_id/notifications/preview (O-1).
func (h *OperatorHandler) Preview(c *gin.Context) {
	tenantID := c.Param("tenant_id")
	if _, err := uuid.Parse(tenantID); err != nil {
		problemJSON(c, http.StatusBadRequest, "invalid_uuid", "tenant_id must be a UUID")
		return
	}

	typeCode := c.Query("type")
	channel := c.Query("channel")
	locale := c.DefaultQuery("locale", "en")

	if typeCode == "" {
		problemJSON(c, http.StatusBadRequest, "missing_field", "type query param is required")
		return
	}
	if !validPreviewChannels[channel] {
		problemJSON(c, http.StatusBadRequest, "invalid_channel",
			"channel must be one of: email, push, slack, teams, in_app")
		return
	}
	if !validPreviewLocales[locale] {
		problemJSON(c, http.StatusBadRequest, "invalid_locale", "locale must be en or ar")
		return
	}

	result, err := h.catalogPreviewFn(typeCode, channel, locale)
	if err != nil {
		if err.Error() == "invalid_type_code" {
			problemJSON(c, http.StatusBadRequest, "invalid_type_code", "")
			return
		}
		problemJSON(c, http.StatusInternalServerError, "internal_error", err.Error())
		return
	}
	c.JSON(http.StatusOK, result)
}

// Resend handles POST /api/v1/operator/tenants/:tenant_id/deliveries/:delivery_id/resend (O-2).
//
// Full flow (LLD §5.4 O-2):
//  1. Fetch the delivery row (404 if absent under RLS).
//  2. Guard: status must be "failed" or "cancelled" (409 delivery_not_resendable otherwise).
//  3. In one RunInTx: ST-1 SetDeliveryStatus → "pending"; ST-2 EnqueueDispatch.
//  4. Return 202 Accepted.
func (h *OperatorHandler) Resend(c *gin.Context) {
	tenantIDStr := c.Param("tenant_id")
	deliveryIDStr := c.Param("delivery_id")

	tenantID, err := uuid.Parse(tenantIDStr)
	if err != nil {
		problemJSON(c, http.StatusBadRequest, "invalid_uuid", "tenant_id must be a UUID")
		return
	}
	deliveryID, err := uuid.Parse(deliveryIDStr)
	if err != nil {
		problemJSON(c, http.StatusBadRequest, "invalid_uuid", "delivery_id must be a UUID")
		return
	}

	ctx := c.Request.Context()

	var delivery *domain.Delivery
	if err := runInTxTenantOnly(ctx, h.pool, tenantIDStr, func(ctx context.Context, tx pgcommon.Tx) error {
		var e error
		delivery, e = h.deliveryRepo.GetByID(ctx, tx, tenantID, deliveryID)
		return e
	}); err != nil {
		problemJSON(c, http.StatusInternalServerError, "internal_error", err.Error())
		return
	}

	if delivery == nil {
		problemJSON(c, http.StatusNotFound, "delivery_not_found", "")
		return
	}

	if delivery.Status != "failed" && delivery.Status != "cancelled" {
		problemJSON(c, http.StatusConflict, "delivery_not_resendable",
			"only failed or cancelled deliveries may be resent")
		return
	}

	if err := runInTxTenantOnly(ctx, h.pool, tenantIDStr, func(ctx context.Context, tx pgcommon.Tx) error {
		moved, err := ncstore.SetDeliveryStatus(ctx, tx,
			deliveryID, delivery.NotificationCreatedAt,
			[]notifdomain.DeliveryStatus{notifdomain.StatusFailed, notifdomain.StatusCancelled},
			notifdomain.StatusPending,
			ncstore.StatusFields{})
		if err != nil {
			return err
		}
		if !moved {
			return errCode("delivery_not_resendable")
		}

		d := notifdomain.Delivery{
			ID:                    deliveryID,
			TenantID:              tenantID,
			NotificationID:        delivery.NotificationID,
			NotificationCreatedAt: delivery.NotificationCreatedAt,
			Channel:               notifdomain.Channel(delivery.Channel),
			TargetRef:             delivery.TargetRef,
			Status:                notifdomain.StatusPending,
		}
		return ncstore.EnqueueDispatch(ctx, tx, d)
	}); err != nil {
		if isErrCode(err, "delivery_not_resendable") {
			problemJSON(c, http.StatusConflict, "delivery_not_resendable", "concurrent state change")
			return
		}
		problemJSON(c, http.StatusInternalServerError, "internal_error", err.Error())
		return
	}

	c.JSON(http.StatusAccepted, gin.H{"delivery_id": deliveryIDStr, "status": "pending"})
}

// GetSuppression handles GET /api/v1/operator/email-suppressions?address= (O-3 GET).
func (h *OperatorHandler) GetSuppression(c *gin.Context) {
	address := c.Query("address")
	if address == "" {
		problemJSON(c, http.StatusBadRequest, "missing_field", "address query param is required")
		return
	}

	hash := h.addrHasher.Email(address)
	var result domain.SuppressionResult
	// Suppression table has no RLS — no GUC needed.
	if err := runInTxNoGUC(c.Request.Context(), h.pool, func(ctx context.Context, tx pgcommon.Tx) error {
		var err error
		result, err = h.suppRepo.Find(ctx, tx, hash)
		return err
	}); err != nil {
		problemJSON(c, http.StatusInternalServerError, "internal_error", err.Error())
		return
	}

	c.JSON(http.StatusOK, gin.H{
		"suppressed": result.Suppressed,
		"reason":     result.Reason,
		"created_at": func() *string {
			if !result.Suppressed {
				return nil
			}
			s := result.CreatedAt.Format(rfc3339)
			return &s
		}(),
	})
}

// DeleteSuppression handles DELETE /api/v1/operator/email-suppressions?address= (O-3 DELETE).
//
// Flow (LLD §5.4 O-3):
//  1. Find (to capture reason) + Remove in one RunInTx.
//  2. Best-effort: remove from SES account-level suppression list.
//  3. Best-effort AL-5 write — only when suppression existed.
//  4. Increment notification_api_suppression_removes_total.
//  5. Return 204 — never gated on audit or SES success.
func (h *OperatorHandler) DeleteSuppression(c *gin.Context) {
	address := c.Query("address")
	if address == "" {
		problemJSON(c, http.StatusBadRequest, "missing_field", "address query param is required")
		return
	}

	actorID := middleware.UserID(c)
	hash := h.addrHasher.Email(address)
	ctx := c.Request.Context()
	log := logger.FromGin(c)

	var priorResult domain.SuppressionResult
	// Suppression table has no RLS — no GUC needed.
	if err := runInTxNoGUC(ctx, h.pool, func(ctx context.Context, tx pgcommon.Tx) error {
		found, err := h.suppRepo.Find(ctx, tx, hash)
		if err != nil {
			return err
		}
		priorResult = found
		return h.suppRepo.Remove(ctx, tx, hash)
	}); err != nil {
		problemJSON(c, http.StatusInternalServerError, "internal_error", err.Error())
		return
	}

	if priorResult.Suppressed {
		// Best-effort: sync removal to the SES account-level suppression list.
		// Never log the plaintext address (§11.4 / §15.3).
		if err := h.sesDel.DeleteSuppressedDestination(ctx, address); err != nil {
			log.Warn("SES DeleteSuppressedDestination failed",
				map[string]interface{}{"actor_id": actorID, "error": err.Error()})
		}

		// Best-effort AL-5 audit write.
		if err := h.auditClient.WriteSuppressionRemoved(ctx, actorID, hash, priorResult.Reason); err != nil {
			log.Warn("audit log AL-5 failed for email.suppression_removed",
				map[string]interface{}{"actor_id": actorID, "error": err.Error()})
			metrics.AuditLogFailures.Inc()
		}

		metrics.SuppressionRemoves.Inc()
	}

	c.Status(http.StatusNoContent)
}
