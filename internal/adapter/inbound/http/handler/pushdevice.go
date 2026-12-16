package handler

import (
	"context"
	"net/http"

	"github.com/BCBP-SOLUTIONS-FZC-LLC/notification-api/internal/adapter/inbound/http/middleware"
	"github.com/BCBP-SOLUTIONS-FZC-LLC/notification-api/internal/adapter/outbound/postgres"
	domain "github.com/BCBP-SOLUTIONS-FZC-LLC/notification-api/internal/core/domain"
	pgcomdomain "github.com/BCBP-SOLUTIONS-FZC-LLC/platform-pgcommon/v2/pkg/domain"
	pgcommon "github.com/BCBP-SOLUTIONS-FZC-LLC/platform-pgcommon/v2/pkg/pgcommon"
	"github.com/gin-gonic/gin"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
)

// PushDeviceHandler covers U-7, U-8.
type PushDeviceHandler struct {
	pool *pgcommon.Pool
	repo *repo.PushDeviceRepo
}

// NewPushDeviceHandler creates a PushDeviceHandler.
func NewPushDeviceHandler(pool *pgcommon.Pool) *PushDeviceHandler {
	return &PushDeviceHandler{pool: pool, repo: &repo.PushDeviceRepo{}}
}

var validPlatforms = map[string]bool{"android": true, "ios": true, "web": true}

// Register handles POST /api/v1/push-devices (U-7).
//
// @Summary      Register a push device token
// @Description  Registers or updates an FCM push device token for the authenticated user. If the token already exists it is upserted (returns 200); a new token returns 201. Platform must be android, ios, or web. Requires x-tenant-id and x-user-id headers.
// @Tags         push
// @Accept       json
// @Produce      json
// @Param        body  body  object  true  "request body"
// @Success      200  {object}  map[string]interface{}
// @Success      201  {object}  map[string]interface{}
// @Failure      400  {object}  map[string]string
// @Failure      401  {object}  map[string]string
// @Failure      500  {object}  map[string]string
// @Security     UserID
// @Security     TenantID
// @Security     TenantRoles
// @Router       /api/v1/push-devices [post]
func (h *PushDeviceHandler) Register(c *gin.Context) {
	tenantID := middleware.TenantID(c)
	userID := middleware.UserID(c)
	if tenantID == "" || userID == "" {
		problemJSON(c, http.StatusUnauthorized, "missing_identity_headers", "")
		return
	}

	var body struct {
		Platform    string  `json:"platform"`
		FCMToken    string  `json:"fcm_token"`
		AppVersion  *string `json:"app_version"`
		DeviceLabel *string `json:"device_label"`
	}
	if err := c.ShouldBindJSON(&body); err != nil {
		problemJSON(c, http.StatusBadRequest, "invalid_body", err.Error())
		return
	}
	if body.FCMToken == "" {
		problemJSON(c, http.StatusBadRequest, "missing_field", "fcm_token is required")
		return
	}
	if len(body.FCMToken) > 4096 {
		problemJSON(c, http.StatusBadRequest, "missing_field", "fcm_token exceeds 4096 chars")
		return
	}
	if !validPlatforms[body.Platform] {
		problemJSON(c, http.StatusBadRequest, "invalid_platform", "platform must be android, ios, or web")
		return
	}

	tID, _ := uuid.Parse(tenantID)
	uID, _ := uuid.Parse(userID)

	var result domain.UpsertResult
	err := runInTx(c.Request.Context(), h.pool, tenantID, userID, func(ctx context.Context, tx pgcommon.Tx) error {
		var e error
		result, e = h.repo.Register(ctx, tx, tID, uID,
			body.Platform, body.FCMToken, body.AppVersion, body.DeviceLabel)
		return e
	})
	if err != nil {
		problemJSON(c, http.StatusInternalServerError, "internal_error", err.Error())
		return
	}

	status := http.StatusOK
	if result.Inserted {
		status = http.StatusCreated
	}
	c.JSON(status, gin.H{"id": result.ID})
}

// Remove handles DELETE /api/v1/push-devices/:id (U-8).
//
// @Summary      Deactivate a push device token
// @Description  Deactivates the specified push device token for the authenticated user. The device will no longer receive push notifications. Idempotent — returns 204 even if the device was already inactive. Requires x-tenant-id and x-user-id headers.
// @Tags         push
// @Accept       json
// @Produce      json
// @Param        id  path  string  true  "Push device UUID"
// @Success      204  "no content"
// @Failure      400  {object}  map[string]string
// @Failure      401  {object}  map[string]string
// @Failure      500  {object}  map[string]string
// @Security     UserID
// @Security     TenantID
// @Security     TenantRoles
// @Router       /api/v1/push-devices/{id} [delete]
func (h *PushDeviceHandler) Remove(c *gin.Context) {
	tenantID := middleware.TenantID(c)
	userID := middleware.UserID(c)
	deviceIDStr := c.Param("id")

	if tenantID == "" || userID == "" {
		problemJSON(c, http.StatusUnauthorized, "missing_identity_headers", "")
		return
	}
	deviceID, err := uuid.Parse(deviceIDStr)
	if err != nil {
		problemJSON(c, http.StatusBadRequest, "invalid_uuid", "")
		return
	}

	tID, _ := uuid.Parse(tenantID)
	uID, _ := uuid.Parse(userID)

	if err := runInTx(c.Request.Context(), h.pool, tenantID, userID, func(ctx context.Context, tx pgcommon.Tx) error {
		return h.repo.Deactivate(ctx, tx, tID, uID, deviceID)
	}); err != nil {
		problemJSON(c, http.StatusInternalServerError, "internal_error", err.Error())
		return
	}
	c.Status(http.StatusNoContent)
}

// runInTx is a local helper that sets the GUC and calls fn inside a transaction.
// GUC is set on the context BEFORE RunInTx; the pool's GUCProvider picks it up
// automatically on connection acquire.
func runInTx(ctx context.Context, pool *pgcommon.Pool, tenantID, userID string, fn func(context.Context, pgcommon.Tx) error) error {
	gucCtx := pgcommon.WithGUCSet(ctx, pgcomdomain.GUCSet{TenantID: tenantID, UserID: userID})
	return pgcommon.RunInTx(gucCtx, pool, pgx.TxOptions{}, func(ctx context.Context, tx pgx.Tx) error {
		return fn(ctx, tx)
	})
}

// runInTxTenantOnly sets only TenantID GUC (for tenant-scoped reads without user).
func runInTxTenantOnly(ctx context.Context, pool *pgcommon.Pool, tenantID string, fn func(context.Context, pgcommon.Tx) error) error {
	gucCtx := pgcommon.WithGUCSet(ctx, pgcomdomain.GUCSet{TenantID: tenantID})
	return pgcommon.RunInTx(gucCtx, pool, pgx.TxOptions{}, func(ctx context.Context, tx pgx.Tx) error {
		return fn(ctx, tx)
	})
}

// runInTxNoGUC runs a transaction without setting any GUC (for suppression queries,
// external ID lookups, etc. that do not require RLS).
func runInTxNoGUC(ctx context.Context, pool *pgcommon.Pool, fn func(context.Context, pgcommon.Tx) error) error {
	return pgcommon.RunInTx(ctx, pool, pgx.TxOptions{}, func(ctx context.Context, tx pgx.Tx) error {
		return fn(ctx, tx)
	})
}
