package handler

import (
	"net/http"

	"github.com/BCBP-SOLUTIONS-FZC-LLC/notification-api/internal/adapter/inbound/http/middleware"
	"github.com/gin-gonic/gin"
)

// CatalogHandler covers A-1 (GET /api/v1/notification-types).
// The catalog is served from notification-common/pkg/catalog — pure in-process;
// no DB call, no Valkey call.
type CatalogHandler struct {
	// catalogFn is a function that returns the public catalog entries for a locale.
	// Wire in catalog.PublicCatalog from notification-common at startup.
	catalogFn func(locale string) []map[string]any
}

// NewCatalogHandler creates a CatalogHandler.
// catalogFn is called with the resolved locale and must return the full public
// catalog slice (65 user-facing types). Wire catalog.PublicCatalog from notification-common.
func NewCatalogHandler(catalogFn func(locale string) []map[string]any) *CatalogHandler {
	return &CatalogHandler{catalogFn: catalogFn}
}

// List handles GET /api/v1/notification-types (A-1).
//
// @Summary      List notification types
// @Description  Returns the full public notification type catalog served in-process from notification-common. Used by preference UIs to enumerate available type codes and urgency levels. Locale is resolved from the Accept-Language header (falls back to "en"). Requires x-tenant-id header.
// @Tags         catalog
// @Accept       json
// @Produce      json
// @Success      200  {object}  map[string]interface{}
// @Failure      401  {object}  map[string]string
// @Security     UserID
// @Security     TenantID
// @Security     TenantRoles
// @Router       /api/v1/notification-types [get]
func (h *CatalogHandler) List(c *gin.Context) {
	if middleware.TenantID(c) == "" {
		problemJSON(c, http.StatusUnauthorized, "missing_identity_headers", "")
		return
	}

	locale := resolveLocale(c.GetHeader("Accept-Language"))
	entries := h.catalogFn(locale)
	c.JSON(http.StatusOK, entries)
}

// resolveLocale picks a locale tag from the Accept-Language header.
// Falls back to "en" if the header is absent or unparseable.
func resolveLocale(acceptLang string) string {
	if acceptLang == "" {
		return "en"
	}
	// Use the first language tag (e.g. "en-US,en;q=0.9" → "en-US").
	for i, c := range acceptLang {
		if c == ',' || c == ';' {
			return acceptLang[:i]
		}
	}
	return acceptLang
}
