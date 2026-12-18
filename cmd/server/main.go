// Command server is notification-api's composition root (LLD §3): it loads
// and validates configuration (§12), builds the logger, tracing and metrics
// (gincommon v2), opens the app pool (notification_api, RLS enforced), checks
// the schema version gate (§4.5), connects to Valkey, wires every adapter,
// service and handler, serves the API on PORT and metrics on METRICS_PORT,
// and shuts down gracefully within the budget in lifecycle.go.
//
// notification-api has no in-pod background workers: the outbox relay, inbox
// routing and CronJobs all live in notification-router and notification-jobs.
package main

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"os"
	"os/signal"
	"strconv"
	"syscall"
	"time"

	"github.com/BCBP-SOLUTIONS-FZC-LLC/notification-api/internal/adapter/inbound/http/router"
	"github.com/BCBP-SOLUTIONS-FZC-LLC/notification-api/internal/adapter/outbound/logger"
	"github.com/BCBP-SOLUTIONS-FZC-LLC/notification-api/internal/adapter/outbound/metrics"
	"github.com/BCBP-SOLUTIONS-FZC-LLC/notification-api/internal/adapter/outbound/valkey"

	_ "github.com/BCBP-SOLUTIONS-FZC-LLC/notification-common/pkg/channel/builtin" // registers email, in_app, push, slack, teams channels for EnqueueDispatch (O-2)
	"github.com/BCBP-SOLUTIONS-FZC-LLC/notification-common/pkg/notifmetrics"
	"github.com/BCBP-SOLUTIONS-FZC-LLC/notification-common/pkg/schema"
	gincommon "github.com/BCBP-SOLUTIONS-FZC-LLC/platform-gincommon/v2/pkg/gincommon"
	pgcommon "github.com/BCBP-SOLUTIONS-FZC-LLC/platform-pgcommon/v2/pkg/pgcommon"
	pgmetrics "github.com/BCBP-SOLUTIONS-FZC-LLC/platform-pgcommon/v2/pkg/pgmetrics"
	"github.com/gin-gonic/gin"
	"github.com/redis/go-redis/v9"
)

// buildVersion is injected with -ldflags at build time (Dockerfile ARG BUILD_VERSION).
var buildVersion = "dev"

func main() {
	os.Exit(run())
}

func run() int {
	cfg, cfgErr := loadConfig()
	if cfgErr != nil {
		fmt.Fprintf(os.Stderr, "invalid configuration: %v\n", cfgErr)
		return 1
	}
	if !IsDevLike(cfg.Environment) {
		gin.SetMode(gin.ReleaseMode)
	}

	log, err := logger.New(loggerEnv(cfg.Environment))
	if err != nil {
		fmt.Fprintf(os.Stderr, "init logger: %v\n", err)
		return 1
	}
	// Deferred first so it runs last: every log line of the shutdown sequence
	// (pool drain, tracing) is written before the logger and tracer flush.
	defer func() {
		if err := gincommon.Shutdown(log); err != nil {
			fmt.Fprintf(os.Stderr, "flush logger/tracer: %v\n", err)
		}
	}()

	ginCfg := gincommon.Config{
		Logger:          log,
		ServiceName:     "notification-api",
		BuildVersion:    buildVersion,
		Domain:          "notifications",
		Environment:     cfg.Environment,
		RequestTimeout:  requestTimeout,
		ProblemTypeBase: "https://errors.bcbpsolutions.com",
	}

	// Tracing with the same identity as metrics and logs (§11.3).
	shutdownTracing, err := gincommon.InitTracingWithConfig(gincommon.TracingConfig{
		ServiceName:  ginCfg.ServiceName,
		BuildVersion: ginCfg.BuildVersion,
		Domain:       ginCfg.Domain,
		Environment:  ginCfg.Environment,
		Logger:       log,
	})
	if err != nil {
		log.Error("init tracing", map[string]any{"error": err.Error()})
		return 1
	}
	defer shutdownTracing()

	// Metrics registry — prime gincommon before any pool so platform pool
	// gauges register on gincommon's registerer (§11.2, Observability Standard).
	_ = gincommon.ObservabilityMiddlewares(ginCfg)

	// Tier 1 platform_db_* metrics: pool connection gauges, query durations,
	// acquire wait times. Must run after ObservabilityMiddlewares (which sets
	// MetricsConstLabels). Pass MetricsRegisterer() directly — pgmetrics injects
	// its own {domain, service, environment} labels; a labeled wrapper would
	// cause duplicate-label registration failures.
	pgWarnings, err := pgmetrics.InitWithIdentity(
		pgmetrics.IdentityFromLabels(gincommon.MetricsConstLabels()),
		gincommon.MetricsRegisterer(),
	)
	if err != nil {
		log.Error("pgmetrics init", map[string]any{"error": err.Error()})
		return 1
	}
	for _, w := range pgWarnings {
		log.Warn("pgmetrics registration warning", map[string]any{"metric": w.Metric, "error": w.Err.Error()})
	}

	labeledReg := metrics.LabeledRegisterer(gincommon.MetricsRegisterer(), cfg.Environment)
	metrics.Init(labeledReg)
	if _, err := notifmetrics.RegisterWithGincommon(); err != nil {
		log.Error("notifmetrics registration failed", map[string]any{"error": err.Error()})
		return 1
	}

	// App pool: notification_api role, RLS enforced, GUCSetFromContext injects
	// app.tenant_id on every connection checkout (§4.1, RLS-1).
	pool, err := pgcommon.NewPool(context.Background(), pgcommon.Config{
		DSN:         cfg.DBURL,
		PoolName:    "app",
		GUCProvider: pgcommon.GUCSetFromContext,
		Logger:      logger.PGLogger{L: log},
		Tracer:      gincommon.NewSpanTracer("notification-api"),
	})
	if err != nil {
		log.Error("connect database", map[string]any{"error": err.Error()})
		return 1
	}
	closer := newPoolCloser(log)
	defer closer.closeWithin(poolDrainTimeout)
	closer.add("app", pool)

	// Schema version gate: refuse to start if the applied migration version is
	// below the minimum compiled into the binary (§4.5). The Helm pre-upgrade
	// migrate hook (notification-migrate image from notification-common) keeps
	// the schema current before replicas roll.
	if err := schema.Check(context.Background(), pool); err != nil {
		log.Error("schema version gate", map[string]any{"error": err.Error()})
		return 1
	}

	// Valkey (Redis-compatible) for the unread-count cache (§6, U-3).
	rdb := redis.NewClient(&redis.Options{
		Addr:     cfg.ValkeyAddr,
		Password: cfg.ValkeyPassword,
	})
	defer func() { _ = rdb.Close() }()
	unreadStore := valkey.NewUnreadStore(rdb)

	// External adapters (OpenBao, User Profile, Teams JWT, addr hasher, Audit Log, SES).
	ad, err := buildAdapters(cfg)
	if err != nil {
		log.Error("build adapters", map[string]any{"error": err.Error()})
		return 1
	}

	// Services and handlers (wiring.go).
	svcs := buildServices(cfg, pool, rdb, unreadStore, ad)
	h := buildHandlers(svcs, ad, pool)

	if cfg.NotificationJobsPrincipal == "" {
		log.Warn("NOTIFICATION_JOBS_PRINCIPAL is unset — XFCC principal check on /internal/v1/* is DISABLED (acceptable in local dev, misconfiguration in mesh environments)", nil)
	}

	lc := newLifecycle()
	r := gin.New()
	routes.Register(r, h, routes.Config{
		GincommonConfig:           ginCfg,
		DocsEnabled:               cfg.DocsEnabled,
		NotificationJobsPrincipal: cfg.NotificationJobsPrincipal,
	})

	// Health probes (§13.1). /readyz fails while draining and when the DB is
	// unhealthy; /healthz is always up (notification-api has no background
	// loops — those live in notification-router and notification-jobs).
	readyz := lc.readiness()
	livez := lc.liveness()
	r.GET("/readyz", func(c *gin.Context) {
		if err := readyz.Ping(c.Request.Context()); err != nil {
			c.JSON(http.StatusServiceUnavailable, gin.H{"status": "not ready", "error": err.Error()})
			return
		}
		if hs := pool.Health(c.Request.Context()); !hs.Healthy {
			c.JSON(http.StatusServiceUnavailable, gin.H{"status": "not ready", "error": "database not healthy"})
			return
		}
		c.JSON(http.StatusOK, gin.H{"status": "ok"})
	})
	r.GET("/healthz", func(c *gin.Context) {
		if err := livez.Ping(c.Request.Context()); err != nil {
			c.JSON(http.StatusServiceUnavailable, gin.H{"status": "unhealthy", "error": err.Error()})
			return
		}
		c.JSON(http.StatusOK, gin.H{"status": "ok"})
	})

	// API server on PORT; metrics on METRICS_PORT — separate listener so a
	// NetworkPolicy can admit the monitoring namespace without exposing the API
	// (§10.2, §13.1).
	srv := &http.Server{
		Addr:              ":" + strconv.Itoa(cfg.Port),
		Handler:           r,
		ReadHeaderTimeout: 5 * time.Second,
		ReadTimeout:       15 * time.Second,
		WriteTimeout:      requestTimeout + 5*time.Second,
		IdleTimeout:       60 * time.Second,
	}
	metricsMux := http.NewServeMux()
	metricsMux.Handle("/metrics", gincommon.MetricsHandler())
	metricsSrv := &http.Server{
		Addr:              ":" + strconv.Itoa(cfg.MetricsPort),
		Handler:           metricsMux,
		ReadHeaderTimeout: 5 * time.Second,
		ReadTimeout:       10 * time.Second,
		WriteTimeout:      30 * time.Second, // above Prometheus' 10 s scrape timeout
		IdleTimeout:       60 * time.Second,
	}

	quit := make(chan os.Signal, 1)
	signal.Notify(quit, syscall.SIGINT, syscall.SIGTERM)

	log.Info("service starting", map[string]any{
		"service": ginCfg.ServiceName, "version": ginCfg.BuildVersion, "env": cfg.Environment,
		"addr": srv.Addr, "metrics_addr": metricsSrv.Addr,
	})

	serveErr := make(chan error, 2)
	for _, s := range []*http.Server{srv, metricsSrv} {
		go func() {
			if err := s.ListenAndServe(); err != nil && !errors.Is(err, http.ErrServerClosed) {
				serveErr <- fmt.Errorf("%s: %w", s.Addr, err)
			}
		}()
	}

	exit := 0
	select {
	case <-quit:
		log.Info("shutdown signal received; draining", nil)
	case err := <-serveErr:
		log.Error("listener failed", map[string]any{"error": err.Error()})
		exit = 1
	}

	// Readiness off → drain delay → API drain → pool drain → metrics drain;
	// then (deferred) Valkey, pool closer, tracer, logger flush.
	shutdownHTTP := func(s *http.Server, timeout time.Duration) shutdownStep {
		return func(ctx context.Context) {
			hctx, cancel := context.WithTimeout(ctx, timeout)
			defer cancel()
			if err := s.Shutdown(hctx); err != nil {
				log.Error("http shutdown", map[string]any{"addr": s.Addr, "error": err.Error()})
			}
		}
	}
	gracefulStop(lc, shutdownDrainDelay, log, shutdownPlan{
		api:     shutdownHTTP(srv, httpDrainTimeout),
		pools:   closer.close,
		metrics: shutdownHTTP(metricsSrv, metricsDrainTimeout),
	})
	log.Info("shutdown complete", map[string]any{"exit": exit})
	return exit
}

// swaggerHealthz is an annotation-only stub for the inline /healthz handler.
// The real handler lives as a closure inside run(); swag reads this stub.
//
// @Summary      Liveness check
// @Description  Always returns 200 {"status":"ok"} as long as the process is alive. Kubernetes uses this probe to decide whether to restart the pod — dependency outages are not checked here.
// @Tags         infra
// @Produce      json
// @Success      200  {object}  map[string]string
// @Failure      503  {object}  map[string]string
// @Router       /healthz [get]
func swaggerHealthz() {} //nolint:deadcode,unused

// swaggerReadyz is an annotation-only stub for the inline /readyz handler.
// The real handler lives as a closure inside run(); swag reads this stub.
//
// @Summary      Readiness check
// @Description  Returns 200 when the service is ready to accept traffic. Returns 503 while the lifecycle drainer is active or when the Postgres pool is unhealthy. Kubernetes removes the pod from load-balancing on 503.
// @Tags         infra
// @Produce      json
// @Success      200  {object}  map[string]string
// @Failure      503  {object}  map[string]string
// @Router       /readyz [get]
func swaggerReadyz() {} //nolint:deadcode,unused
