package routes

import (
	"net/http"
	"strings"

	apicontract "github.com/BCBP-SOLUTIONS-FZC-LLC/notification-api/api"
	"github.com/BCBP-SOLUTIONS-FZC-LLC/notification-api/internal/adapter/inbound/http/handler"
	"github.com/BCBP-SOLUTIONS-FZC-LLC/notification-api/internal/adapter/inbound/http/middleware"
	gincommon "github.com/BCBP-SOLUTIONS-FZC-LLC/platform-gincommon/v2/pkg/gincommon"
	"github.com/BCBP-SOLUTIONS-FZC-LLC/platform-gincommon/v2/pkg/problem"
	"github.com/gin-gonic/gin"
	swaggerFiles "github.com/swaggo/files"
	ginSwagger "github.com/swaggo/gin-swagger"
)

// maxBodyBytes is the global request body size limit (1 MiB).
// Exceeding it causes gincommon to return 413 payload_too_large.
const maxBodyBytes = 1 << 20 // 1 MiB

func bodyLimitMiddleware() gin.HandlerFunc {
	return func(c *gin.Context) {
		c.Request.Body = http.MaxBytesReader(c.Writer, c.Request.Body, maxBodyBytes)
		c.Next()
	}
}

// Handlers bundles all handler instances so Register can wire them in one call.
type Handlers struct {
	Inbox          *handler.InboxHandler
	PushDevice     *handler.PushDeviceHandler
	Channels       *handler.ChannelsHandler
	ChatLinks      *handler.ChatLinksHandler
	Catalog        *handler.CatalogHandler
	Settings       *handler.SettingsHandler
	Slack          *handler.SlackHandler
	Teams          *handler.TeamsHandler
	DeliveryStatus *handler.DeliveryStatusHandler
	SlackCallback  *handler.SlackCallbackHandler
	TeamsCallback  *handler.TeamsCallbackHandler
	Operator       *handler.OperatorHandler
	SystemSend     *handler.SystemSendHandler
}

// Config holds route-registration dependencies.
type Config struct {
	// GincommonConfig is passed to ObservabilityMiddlewares and ProtectedMiddlewares.
	// It must include at minimum ServiceName, Domain, and Environment.
	GincommonConfig gincommon.Config

	// DocsEnabled registers Swagger UI at GET /swagger/index.html.
	// Set via DOCS_ENABLED=true env var. Never enable in production.
	DocsEnabled bool

	// NotificationJobsPrincipal is the mTLS SPIFFE principal of the
	// notification-jobs service account admitted to POST /internal/v1/notifications/system.
	// Format: "cluster.local/ns/<namespace>/sa/notification-jobs".
	// When empty (local dev without Istio) all callers are admitted.
	NotificationJobsPrincipal string
}

// Register mounts all routes and middleware onto r.
//
// Middleware chains per group (LLD §5.1):
//
//	/api/v1          ObservabilityMiddlewares → ProtectedMiddlewares (RequireAuth + ContextMiddleware)
//	                 → GUCBridgeMiddleware → RequireJSONContentType
//	/integrations    ObservabilityMiddlewares only  (OAuth callbacks, state-HMAC auth)
//	/hooks           ObservabilityMiddlewares only  (Slack HMAC / Teams Bot Framework JWT)
//	/internal/v1     ObservabilityMiddlewares only  (Istio AuthorizationPolicy gate)
func Register(r *gin.Engine, h Handlers, cfg Config) {
	// Global body size limit — must be first to catch oversized payloads before
	// any handler reads the body. gincommon maps *http.MaxBytesError → 413.
	r.Use(bodyLimitMiddleware())

	// Shared observability chain applied to every group.
	obs := gincommon.ObservabilityMiddlewares(cfg.GincommonConfig)

	// ----------------------------------------------------------------
	// /api/v1 — full platform middleware chain.
	// ProtectedMiddlewares = RequireAuth + ContextMiddleware.
	// GUCBridgeMiddleware reads the platform RequestContext set by
	// ContextMiddleware and stores TenantID/UserID in the Go context so
	// that the pool's GUCProvider (pgcommon.GUCSetFromContext) injects
	// the GUC on every connection acquire.
	// ----------------------------------------------------------------
	protected := gincommon.ProtectedMiddlewares(cfg.GincommonConfig)
	gucBridge := middleware.GUCBridgeMiddleware()
	requireJSON := requireJSONContentType()

	apiChain := make([]gin.HandlerFunc, 0, len(obs)+len(protected)+2)
	apiChain = append(apiChain, obs...)
	apiChain = append(apiChain, protected...)
	apiChain = append(apiChain, gucBridge, requireJSON)

	api := r.Group("/api/v1", apiChain...)
	{
		// --- User routes (U-*) ---
		notif := api.Group("/notifications")
		{
			notif.GET("", h.Inbox.List)                     // U-1
			notif.GET("/unread-count", h.Inbox.UnreadCount) // U-3
			notif.POST("/:id/read", h.Inbox.MarkRead)       // U-4
			notif.POST("/read-all", h.Inbox.MarkAllRead)    // U-5
			notif.POST("/:id/archive", h.Inbox.Archive)     // U-6
		}

		push := api.Group("/push-devices")
		{
			push.POST("", h.PushDevice.Register)     // U-7
			push.DELETE("/:id", h.PushDevice.Remove) // U-8
		}

		me := api.Group("/me")
		{
			me.GET("/channels", h.Channels.Channels) // U-9

			chatLinks := me.Group("/chat-links/:provider")
			{
				chatLinks.POST("/relink", h.ChatLinks.Relink)   // U-10
				chatLinks.POST("/confirm", h.ChatLinks.Confirm) // U-11
				chatLinks.DELETE("", h.ChatLinks.Unlink)        // U-12
			}
		}

		// --- Catalog (A-1) ---
		api.GET("/notification-types", h.Catalog.List)

		// --- Tenant-admin routes (T-*) ---
		tenant := api.Group("/tenant", middleware.RequireTenantAdmin())
		{
			settings := tenant.Group("/notification-settings")
			{
				settings.GET("", h.Settings.Get)    // T-1
				settings.PUT("", h.Settings.Update) // T-2
			}

			integrations := tenant.Group("/integrations")
			{
				integrations.GET("", h.Slack.ListIntegrations) // T-3

				slk := integrations.Group("/slack")
				{
					slk.POST("/install", h.Slack.Install)                  // T-4
					slk.PUT("/default-channel", h.Slack.SetDefaultChannel) // T-6
					slk.DELETE("", h.Slack.Uninstall)                      // T-7
				}

				tms := integrations.Group("/teams")
				{
					tms.POST("/install", h.Teams.Install)                  // T-8
					tms.PUT("/default-channel", h.Teams.SetDefaultChannel) // T-10
					tms.DELETE("", h.Teams.Uninstall)                      // T-11
				}
			}

			tenant.GET("/users/:id/delivery-status", h.DeliveryStatus.Get) // T-12
		}

		// --- Operator routes (O-*) ---
		operator := api.Group("/operator", middleware.RequireOperatorRole())
		{
			opTenant := operator.Group("/tenants/:tenant_id")
			{
				opTenant.GET("/notifications/preview", h.Operator.Preview)          // O-1
				opTenant.POST("/deliveries/:delivery_id/resend", h.Operator.Resend) // O-2
			}

			emailSupp := operator.Group("/email-suppressions")
			{
				emailSupp.GET("", h.Operator.GetSuppression)       // O-3 GET
				emailSupp.DELETE("", h.Operator.DeleteSuppression) // O-3 DELETE
			}
		}
	}

	// ----------------------------------------------------------------
	// /integrations — OAuth callbacks; state-HMAC token proves identity.
	// No RequireAuth — these routes are outside the jwt_authn Envoy filter.
	// ----------------------------------------------------------------
	integrations := r.Group("/integrations", obs...)
	{
		integrations.GET("/slack/callback", h.Slack.Callback) // T-5
		integrations.GET("/teams/callback", h.Teams.Callback) // T-9
	}

	// ----------------------------------------------------------------
	// /hooks — provider callbacks; signature-verified inside each handler.
	// Slack: HMAC-SHA256 (CB-1). Teams: Bot Framework JWT (CB-2).
	// ----------------------------------------------------------------
	hooks := r.Group("/hooks", obs...)
	{
		hooks.POST("/slack/events", h.SlackCallback.HandleEvent)     // CB-1
		hooks.POST("/teams/messages", h.TeamsCallback.HandleMessage) // CB-2
	}

	// ----------------------------------------------------------------
	// /internal/v1 — mesh-only; primary gate is Istio AuthorizationPolicy.
	// RequireInternalCaller adds a defence-in-depth XFCC principal check at
	// the app layer: only the notification-jobs service account is admitted.
	// When NotificationJobsPrincipal is empty (local dev without Istio) the
	// check is skipped so the endpoint stays reachable.
	// ----------------------------------------------------------------
	internal := r.Group("/internal/v1", obs...)
	internal.Use(middleware.RequireInternalCaller(cfg.NotificationJobsPrincipal))
	{
		internal.POST("/notifications/system", h.SystemSend.Send) // I-1
	}

	// Swagger UI — enabled only when DOCS_ENABLED=true (never in production).
	// Mirrors iam-org-membership: intercept index.css → BCBP dark theme,
	// swagger-initializer.js → tag-order-preserving plugin; all other paths
	// fall through to gin-swagger's default handler.
	if cfg.DocsEnabled {
		stdSwagger := ginSwagger.WrapHandler(swaggerFiles.Handler)
		r.GET("/swagger/*any", func(c *gin.Context) {
			switch {
			case strings.HasSuffix(c.Request.URL.Path, "/index.css"):
				SwaggerThemeHandler(c)
			case strings.HasSuffix(c.Request.URL.Path, "/swagger-initializer.js"):
				SwaggerInitializerHandler(c)
			default:
				stdSwagger(c)
			}
		})
	}

	// AsyncAPI event contract — served unauthenticated for tooling and consumers.
	r.GET("/asyncapi.yaml", func(c *gin.Context) {
		c.Data(200, "application/yaml; charset=utf-8", apicontract.AsyncAPI)
	})
}

// requireJSONContentType returns a middleware that rejects requests without
// Content-Type: application/json on mutating methods (POST, PUT, PATCH).
func requireJSONContentType() gin.HandlerFunc {
	return func(c *gin.Context) {
		method := c.Request.Method
		if method == "POST" || method == "PUT" || method == "PATCH" {
			if c.ContentType() != "application/json" {
				gincommon.AbortWithProblem(c, problem.NewError(problem.TypeUnsupportedMediaType, "Content-Type must be application/json"))
				return
			}
		}
		c.Next()
	}
}
