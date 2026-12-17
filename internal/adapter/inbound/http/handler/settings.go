package handler

import (
	"context"
	"net/http"

	"github.com/BCBP-SOLUTIONS-FZC-LLC/notification-api/internal/adapter/inbound/http/middleware"
	"github.com/BCBP-SOLUTIONS-FZC-LLC/notification-api/internal/adapter/outbound/auditlog"
	"github.com/BCBP-SOLUTIONS-FZC-LLC/notification-api/internal/adapter/outbound/logger"
	"github.com/BCBP-SOLUTIONS-FZC-LLC/notification-api/internal/adapter/outbound/metrics"
	"github.com/BCBP-SOLUTIONS-FZC-LLC/notification-api/internal/adapter/outbound/postgres"
	domain "github.com/BCBP-SOLUTIONS-FZC-LLC/notification-api/internal/core/domain"
	pgcommon "github.com/BCBP-SOLUTIONS-FZC-LLC/platform-pgcommon/v2/pkg/pgcommon"
	"github.com/gin-gonic/gin"
	"github.com/google/uuid"
)

// SettingsHandler covers T-1, T-2.
type SettingsHandler struct {
	pool         *pgcommon.Pool
	settingsRepo *repo.SettingsRepo
	auditClient  *auditlog.Client
}

// NewSettingsHandler creates a SettingsHandler.
func NewSettingsHandler(pool *pgcommon.Pool, auditClient *auditlog.Client) *SettingsHandler {
	return &SettingsHandler{
		pool:         pool,
		settingsRepo: &repo.SettingsRepo{},
		auditClient:  auditClient,
	}
}

// Get handles GET /api/v1/tenant/notification-settings (T-1).
//
// @Summary      Get tenant notification settings
// @Description  Returns the current notification settings for the tenant, including allowed delivery channels and external content level. Requires x-tenant-id header and tenant_admin or tenant_owner role.
// @Tags         settings
// @Accept       json
// @Produce      json
// @Success      200  {object}  map[string]interface{}
// @Failure      401  {object}  map[string]string
// @Failure      500  {object}  map[string]string
// @Security     UserID
// @Security     TenantID
// @Security     TenantRoles
// @Router       /api/v1/tenant/notification-settings [get]
func (h *SettingsHandler) Get(c *gin.Context) {
	tenantID := middleware.TenantID(c)
	if tenantID == "" {
		problemJSON(c, http.StatusUnauthorized, "missing_identity_headers", "")
		return
	}

	tID, err := uuid.Parse(tenantID)
	if err != nil {
		problemJSON(c, http.StatusBadRequest, "invalid_uuid", "tenant_id is not a valid UUID")
		return
	}
	var settings *domain.TenantNotificationSettings
	ctx := c.Request.Context()

	if err := runInTxTenantOnly(ctx, h.pool, tenantID, func(ctx context.Context, tx pgcommon.Tx) error {
		var err error
		settings, err = h.settingsRepo.Get(ctx, tx, tID)
		return err
	}); err != nil {
		problemJSON(c, http.StatusInternalServerError, "internal_error", err.Error())
		return
	}

	c.JSON(http.StatusOK, gin.H{
		"allowed_channels":       settings.AllowedChannels,
		"external_content_level": settings.ExternalContentLevel,
		"record_version":         settings.RecordVersion,
		"updated_at":             settings.UpdatedAt.Format(rfc3339),
	})
}

// Update handles PUT /api/v1/tenant/notification-settings (T-2).
//
// @Summary      Update tenant notification settings
// @Description  Updates the tenant's allowed delivery channels and external content level. Optimistic concurrency via record_version — returns 409 if stale. in_app must always be included in allowed_channels. Emits AL-5 audit event on success. Requires x-tenant-id, x-user-id headers and tenant_admin or tenant_owner role.
// @Tags         settings
// @Accept       json
// @Produce      json
// @Param        body  body  object  true  "request body"
// @Success      200  {object}  map[string]interface{}
// @Failure      400  {object}  map[string]string
// @Failure      401  {object}  map[string]string
// @Failure      409  {object}  map[string]string
// @Failure      500  {object}  map[string]string
// @Security     UserID
// @Security     TenantID
// @Security     TenantRoles
// @Router       /api/v1/tenant/notification-settings [put]
func (h *SettingsHandler) Update(c *gin.Context) {
	tenantID := middleware.TenantID(c)
	userID := middleware.UserID(c)
	if tenantID == "" || userID == "" {
		problemJSON(c, http.StatusUnauthorized, "missing_identity_headers", "")
		return
	}

	var body struct {
		AllowedChannels      []string `json:"allowed_channels"`
		ExternalContentLevel *string  `json:"external_content_level"`
		RecordVersion        *int64   `json:"record_version"`
	}
	if !bindJSON(c, &body) {
		return
	}
	if body.RecordVersion == nil {
		problemJSON(c, http.StatusBadRequest, "record_version_required", "record_version is required")
		return
	}
	if !containsInApp(body.AllowedChannels) {
		problemJSON(c, http.StatusBadRequest, "in_app_required", "in_app must be in allowed_channels")
		return
	}
	if body.ExternalContentLevel != nil {
		lvl := *body.ExternalContentLevel
		if lvl != "standard" && lvl != "minimal" {
			problemJSON(c, http.StatusBadRequest, "invalid_content_level", "must be standard or minimal")
			return
		}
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

	var (
		newVersion int64
		updatedAt  string
		updated    bool
	)

	if err := runInTx(ctx, h.pool, tenantID, userID, func(ctx context.Context, tx pgcommon.Tx) error {
		ok, ver, at, err := h.settingsRepo.Upsert(ctx, tx, tID, uID,
			body.AllowedChannels, body.ExternalContentLevel, *body.RecordVersion)
		if err != nil {
			return err
		}
		updated = ok
		newVersion = ver
		updatedAt = at.Format(rfc3339)
		return nil
	}); err != nil {
		problemJSON(c, http.StatusInternalServerError, "internal_error", err.Error())
		return
	}

	if !updated {
		problemJSON(c, http.StatusConflict, "version_conflict", "record_version is stale")
		return
	}

	// Best-effort AL-5 audit write (config.tenant_setting.changed).
	// Failure is logged + counted but must never block the 200 response (LLD §5.4 T-2).
	// Guard matches the pattern in SlackHandler and TeamsHandler.
	if h.auditClient != nil {
		if err := h.auditClient.WriteSettingsChanged(ctx, userID, tenantID); err != nil {
			logger.FromContext(ctx).Warn("audit log AL-5 failed for config.tenant_setting.changed",
				map[string]interface{}{"actor_id": userID, "error": err.Error()})
			metrics.AuditLogFailures.Inc()
		}
	}

	c.JSON(http.StatusOK, gin.H{
		"allowed_channels":       body.AllowedChannels,
		"external_content_level": body.ExternalContentLevel,
		"record_version":         newVersion,
		"updated_at":             updatedAt,
	})
}

func containsInApp(channels []string) bool {
	for _, ch := range channels {
		if ch == "in_app" {
			return true
		}
	}
	return false
}
