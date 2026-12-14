package main

import (
	"context"
	"fmt"
	"net/http"
	"os"
	"os/signal"
	"syscall"
	"time"

	"github.com/BCBP-SOLUTIONS-FZC-LLC/notification-api/internal/adapter/auditlog"
	"github.com/BCBP-SOLUTIONS-FZC-LLC/notification-api/internal/adapter/botframework"
	"github.com/BCBP-SOLUTIONS-FZC-LLC/notification-api/internal/adapter/openbao"
	"github.com/BCBP-SOLUTIONS-FZC-LLC/notification-api/internal/adapter/ses"
	"github.com/BCBP-SOLUTIONS-FZC-LLC/notification-api/internal/adapter/userprofile"
	"github.com/BCBP-SOLUTIONS-FZC-LLC/notification-api/internal/config"
	"github.com/BCBP-SOLUTIONS-FZC-LLC/notification-api/internal/handler"
	"github.com/BCBP-SOLUTIONS-FZC-LLC/notification-api/internal/logger"
	"github.com/BCBP-SOLUTIONS-FZC-LLC/notification-api/internal/metrics"
	"github.com/BCBP-SOLUTIONS-FZC-LLC/notification-api/internal/repo"
	"github.com/BCBP-SOLUTIONS-FZC-LLC/notification-api/internal/routes"
	"github.com/BCBP-SOLUTIONS-FZC-LLC/notification-api/internal/service"
	"github.com/BCBP-SOLUTIONS-FZC-LLC/notification-api/internal/valkey"
	"github.com/BCBP-SOLUTIONS-FZC-LLC/notification-common/pkg/addr"
	"github.com/BCBP-SOLUTIONS-FZC-LLC/notification-common/pkg/catalog"
	"github.com/BCBP-SOLUTIONS-FZC-LLC/notification-common/pkg/notifmetrics"
	"github.com/BCBP-SOLUTIONS-FZC-LLC/notification-common/pkg/schema"
	gincommon "github.com/BCBP-SOLUTIONS-FZC-LLC/platform-gincommon/v2/pkg/gincommon"
	pgcommon "github.com/BCBP-SOLUTIONS-FZC-LLC/platform-pgcommon/v2/pkg/pgcommon"
	"github.com/gin-gonic/gin"
	"github.com/redis/go-redis/v9"
)

func main() {
	ctx := context.Background()

	// --- Platform logger ---------------------------------------------------
	// Initialize early so all startup logs go through the platform logger.
	// ObservabilityMiddlewares will enrich per-request log lines with
	// request_id, tenant_id, and user_id (§11.4).
	//
	// Use stdlib log for pre-logger-init fatals; after logger is ready,
	// use log.Error + os.Exit(1) (port.Logger has no Fatal by design).
	cfg, cfgErr := config.Load()
	if cfgErr != nil {
		fmt.Fprintf(os.Stderr, "config load failed: %v\n", cfgErr)
		os.Exit(1)
	}

	log, err := logger.New(cfg.Environment)
	if err != nil {
		fmt.Fprintf(os.Stderr, "logger init failed: %v\n", err)
		os.Exit(1)
	}

	// --- Prometheus metrics ------------------------------------------------
	// Enterprise Platform Observability Standard: const labels injected centrally
	// (Standard Rule 8) via prometheus.WrapRegistererWith so that EVERY metric
	// registered through labeledReg automatically carries the required labels:
	//   domain="notifications"   — Tier 1 required
	//   service="api"           — Tier 1, 2 required
	//   environment=<env>       — Tier 1, 2 required
	//
	// Tier 1 (platform_http_*, platform_outbox_pending_events):
	//   auto-registered by platform-gincommon/v2 ObservabilityMiddlewares.
	//   NOTE: Tier 1 labels require gincommon to be initialised with the labeled
	//   registerer; until gincommon exposes a SetRegisterer API, Tier 1 metrics
	//   are served from the base registerer and may lack domain/service/environment.
	//   Track in platform team backlog (observability-platform#42).
	//
	// Tier 2 (notifications_deliveries_total, notifications_rls_violations_total):
	//   registered by notification-common/pkg/notifmetrics via labeledReg.
	//
	// Tier 3 (notification_api_*):
	//   registered here via labeledReg.
	labeledReg := metrics.LabeledRegisterer(gincommon.MetricsRegisterer(), cfg.Environment)
	metrics.Init(labeledReg)
	if _, err := notifmetrics.RegisterWithGincommon(); err != nil {
		log.Error("notifmetrics registration failed", map[string]interface{}{"error": err.Error()})
		os.Exit(1)
	}

	// --- Database pool -----------------------------------------------------
	pool, err := pgcommon.NewPool(ctx, pgcommon.Config{
		DSN:         cfg.DBURL,
		GUCProvider: pgcommon.GUCSetFromContext,
	})
	if err != nil {
		log.Error("db pool init failed", map[string]interface{}{"error": err.Error()})
		os.Exit(1)
	}
	defer pool.Close()

	// --- Schema version gate (§4.5) ----------------------------------------
	if err := schema.Check(ctx, pool); err != nil {
		log.Error("schema version gate failed", map[string]interface{}{"error": err.Error()})
		os.Exit(1)
	}

	// --- Valkey ------------------------------------------------------------
	rdb := redis.NewClient(&redis.Options{
		Addr:     cfg.ValkeyAddr,
		Password: cfg.ValkeyPassword,
	})
	defer func() { _ = rdb.Close() }()
	unreadStore := valkey.NewUnreadStore(rdb)

	// --- Adapters ----------------------------------------------------------
	bao, err := openbao.New(cfg.OpenBaoAddr, cfg.OpenBaoToken)
	if err != nil {
		log.Error("openbao client init failed", map[string]interface{}{"error": err.Error()})
		os.Exit(1)
	}

	upClient := userprofile.New(cfg.UserProfileBaseURL)
	teamsValidator := botframework.NewValidator(cfg.TeamsBotAppID)
	rawHasher, err := addr.NewHasher([]byte(cfg.AddrHMACKey))
	if err != nil {
		log.Error("addr hasher init failed", map[string]interface{}{"error": err.Error()})
		os.Exit(1)
	}
	// addrHasherWrapper adapts addr.Hasher (Email returns []byte, error) to the
	// handler.addrHasher interface (Email returns []byte, panic-free).
	hasher := &addrHasherWrapper{h: rawHasher}
	auditClient := auditlog.New(cfg.AuditLogBaseURL)

	// SES suppression-list client (best-effort, O-3 DELETE).
	// TODO: replace ses.NoopDeleter{} with a real AWS SES v2 client once
	// github.com/aws/aws-sdk-go-v2/service/sesv2 is added to go.mod.
	// See internal/adapter/ses/client.go for the interface and wiring instructions.
	sesDeleter := ses.Deleter(ses.NoopDeleter{})

	// --- Catalog function (notification-common/pkg/catalog) ----------------
	catalogFn := func(locale string) []map[string]any {
		entries := catalog.PublicCatalog(locale)
		result := make([]map[string]any, len(entries))
		for i, e := range entries {
			result[i] = map[string]any{
				"code":             e.Code,
				"category":         e.Category,
				"urgency":          e.Urgency,
				"mandatory":        e.Mandatory,
				"default_channels": e.DefaultChannels,
				"label":            e.Label,
				"description":      e.Description,
			}
		}
		return result
	}

	// Operator preview function.
	// TODO: replace with render.Renderer.RenderSample from notification-common/pkg/render
	// once the render package is available. The stub returns the input params until then.
	previewFn := func(typeCode, channel, locale string) (map[string]any, error) {
		return map[string]any{"type_code": typeCode, "channel": channel, "locale": locale}, nil
	}

	// --- Outbox (platform-events/v2) ----------------------------------------
	// OutboxRepo implements peoutbox.Enqueuer from platform-events/v2.
	// It is passed to NewInboxService and NewSystemSendService so that all
	// outbox writes (NotificationRead, NotificationCreated) go through
	// notification-common/pkg/store.EnqueueEvent — no raw SQL (§3.1, §7.3).
	outboxRepo := &repo.OutboxRepo{}

	// --- Services ----------------------------------------------------------
	// systemSendSvc must be created before slack/teams services (they inject it for I-1).
	systemSendSvc := service.NewSystemSendService(pool, unreadStore, outboxRepo)

	slackSvc := service.NewSlackService(pool, rdb, service.SlackConfig{
		ClientID:      cfg.SlackClientID,
		ClientSecret:  cfg.SlackClientSecret,
		SigningSecret: cfg.SlackSigningSecret,
		StateSecret:   cfg.SlackStateSecret,
		RedirectURI:   "https://api.bcbpsolutions.com/integrations/slack/callback",
		AppBaseURL:    cfg.AppBaseURL,
	}, bao, systemSendSvc)

	teamsSvc := service.NewTeamsService(pool, rdb, service.TeamsConfig{
		BotAppID:    cfg.TeamsBotAppID,
		StateSecret: cfg.SlackStateSecret,
		RedirectURI: "https://api.bcbpsolutions.com/integrations/teams/callback",
		AppBaseURL:  cfg.AppBaseURL,
	}, systemSendSvc)

	inboxSvc := service.NewInboxService(pool, unreadStore, outboxRepo)

	// --- Gin router config -------------------------------------------------
	gincfg := gincommon.Config{
		Logger:      log,
		ServiceName: "notification-api",
		Domain:      "notifications",
		Environment: cfg.Environment,
	}

	// --- Handlers ----------------------------------------------------------
	h := routes.Handlers{
		Inbox:          handler.NewInboxHandler(inboxSvc),
		PushDevice:     handler.NewPushDeviceHandler(pool),
		Channels:       handler.NewChannelsHandler(pool, upClient, hasher),
		ChatLinks:      handler.NewChatLinksHandler(pool),
		Catalog:        handler.NewCatalogHandler(catalogFn),
		Settings:       handler.NewSettingsHandler(pool, auditClient),
		Slack:          handler.NewSlackHandler(pool, slackSvc),
		Teams:          handler.NewTeamsHandler(pool, teamsSvc),
		DeliveryStatus: handler.NewDeliveryStatusHandler(pool, hasher, upClient),
		SlackCallback:  handler.NewSlackCallbackHandler(slackSvc),
		TeamsCallback:  handler.NewTeamsCallbackHandler(teamsValidator, pool),
		Operator:       handler.NewOperatorHandler(pool, hasher, auditClient, previewFn, sesDeleter),
		SystemSend:     handler.NewSystemSendHandler(systemSendSvc),
	}

	// --- Gin router -------------------------------------------------------
	// ObservabilityMiddlewares already includes panic recovery, request tracing,
	// metrics, and structured logging. Do NOT add gin.Recovery() here (§11.3).
	gin.SetMode(gin.ReleaseMode)
	r := gin.New()
	routes.Register(r, h, routes.Config{GincommonConfig: gincfg})

	// --- Prometheus metrics endpoint (§11.2) --------------------------------
	// gincommon.MetricsHandler() serves the metrics registered on
	// gincommon.MetricsRegisterer() — includes Tier 1, Tier 2, and Tier 3.
	go func() {
		metricsAddr := fmt.Sprintf(":%d", cfg.MetricsPort)
		metricsRouter := gin.New()
		metricsRouter.GET("/metrics", gin.WrapH(gincommon.MetricsHandler()))
		if err := http.ListenAndServe(metricsAddr, metricsRouter); err != nil {
			log.Error("metrics server stopped", map[string]interface{}{"error": err.Error()})
		}
	}()

	// --- HTTP server -------------------------------------------------------
	srv := &http.Server{
		Addr:         fmt.Sprintf(":%d", cfg.Port),
		Handler:      r,
		ReadTimeout:  30 * time.Second,
		WriteTimeout: 30 * time.Second,
		IdleTimeout:  60 * time.Second,
	}

	go func() {
		log.Info("notification-api listening", map[string]interface{}{"port": cfg.Port})
		if err := srv.ListenAndServe(); err != nil && err != http.ErrServerClosed {
			log.Error("server error", map[string]interface{}{"error": err.Error()})
			os.Exit(1)
		}
	}()

	// --- Graceful shutdown -------------------------------------------------
	quit := make(chan os.Signal, 1)
	signal.Notify(quit, syscall.SIGINT, syscall.SIGTERM)
	<-quit

	log.Info("shutting down notification-api", nil)
	shutCtx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	if err := srv.Shutdown(shutCtx); err != nil {
		log.Error("shutdown error", map[string]interface{}{"error": err.Error()})
		os.Exit(1)
	}
	log.Info("notification-api shutdown complete", nil)
}

// addrHasherWrapper adapts addr.Hasher (whose Email method returns ([]byte, error))
// to the handler.addrHasher interface (Email returns []byte). Hash errors are
// treated as an empty 32-byte slice — the suppression lookup will simply miss.
type addrHasherWrapper struct {
	h *addr.Hasher
}

func (w *addrHasherWrapper) Email(address string) []byte {
	hash, err := w.h.Email(address)
	if err != nil {
		return make([]byte, 32)
	}
	return hash
}
