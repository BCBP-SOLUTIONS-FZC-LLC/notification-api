// Package metrics implements the notification-api's Prometheus instrumentation
// under the Enterprise Platform Observability Standard (three-tier taxonomy).
//
// ═══════════════════════════════════════════════════════════════════════════
// TIER CLASSIFICATION — decision tree applied per the Standard
// ═══════════════════════════════════════════════════════════════════════════
//
// Tier 1  platform_*
//
//	Can the metric be emitted by services in IAM, Billing, Workflow, Tender
//	Management with identical semantics?
//	→ YES for HTTP request / latency / outbox metrics.
//	Platform-gincommon/v2 auto-registers these via ObservabilityMiddlewares:
//	    platform_http_request_duration_seconds{method, path, status}
//	    platform_http_requests_total{method, path, status}
//	    platform_outbox_pending_events
//	This package does NOT register Tier 1 metrics.
//
// Tier 2  notification_*
//
//	Can the metric be emitted by multiple notification-domain services
//	(api, router, dispatcher, jobs) with identical semantics?
//	→ YES for delivery tracking and RLS violations.
//	notification-common/pkg/notifmetrics auto-registers these via
//	notifmetrics.RegisterWithGincommon(reg):
//	    notifications_deliveries_total{channel, type_code, status}
//	    notifications_rls_violations_total{table}
//	This package does NOT register Tier 2 metrics.
//
// Tier 3  notification_api_*
//
//	Unique to notification-api; cannot be expressed as platform-shared or
//	domain-shared concept.  All eight counters below are Tier 3.
//
// ═══════════════════════════════════════════════════════════════════════════
// CONST LABEL INJECTION (Standard Rule 8)
// ═══════════════════════════════════════════════════════════════════════════
//
// Required const labels per tier:
//
//	Tier 1: domain, service, environment
//	Tier 2: service, environment
//	Tier 3: governed by this package; labels injected via LabeledRegisterer.
//
// Const labels are NEVER hard-coded into individual metrics — they are
// injected centrally by calling LabeledRegisterer(baseReg, cfg.Environment)
// in main() and passing the result to Init().  This guarantees all tiers
// receive the correct labels without each call site setting them.
//
//	Injected const labels:
//	    domain="notifications"            Tier 1 required
//	    service="api"                    Tier 1, 2 required
//	    environment=<ENVIRONMENT value>  Tier 1, 2 required
//
// ═══════════════════════════════════════════════════════════════════════════
// PROHIBITED LABELS (Standard, Label Governance)
// ═══════════════════════════════════════════════════════════════════════════
//
// The following high-cardinality label values are NEVER used on any metric:
//
//	user_id, email, tenant_id, request_id, event_id, session_id
//
// ═══════════════════════════════════════════════════════════════════════════
// REGISTRATION
// ═══════════════════════════════════════════════════════════════════════════
//
// In main():
//
//	labeledReg := metrics.LabeledRegisterer(gincommon.MetricsRegisterer(), cfg.Environment)
//	metrics.Init(labeledReg)
//	notifmetrics.RegisterWithGincommon(labeledReg)
//
// Counters are pre-allocated so callers never see a nil pointer even if Init
// has not been called (useful in unit tests that do not need metrics collection).
// In tests: metrics.Init(prometheus.NewRegistry()) to avoid duplicate-registration
// panics across test cases.
//
// ═══════════════════════════════════════════════════════════════════════════
// CI VALIDATION
// ═══════════════════════════════════════════════════════════════════════════
//
// See .metricslint.yaml at the repository root.  CI enforces:
//   - Namespace classification (platform / notification / notification_api)
//   - Naming: counters must end _total, histograms must end _seconds
//   - Required const labels per tier
//   - High-cardinality label prohibition
//   - Registry compliance for shared metrics
package metrics

import "github.com/prometheus/client_golang/prometheus"

// ─────────────────────────────────────────────────────────────────────────────
// LabeledRegisterer creates a Registerer that transparently adds the standard
// const labels to every metric registered through it (Standard Rule 8).
//
// Wrapping is done via prometheus.WrapRegistererWith so that:
//   - Instrumentation code at call sites never sets domain / service / environment.
//   - All Tier 2 and Tier 3 metrics automatically carry the correct labels.
//   - The base Tier 1 metrics from gincommon are served from the same underlying
//     registerer; once gincommon accepts a labeled registerer at init time, Tier 1
//     will also carry the labels without any call-site changes.
//
// Parameters:
//
//	base — the underlying prometheus.Registerer (from gincommon.MetricsRegisterer)
//	env  — the value of the ENVIRONMENT config variable (development|staging|production)
//
// ─────────────────────────────────────────────────────────────────────────────
func LabeledRegisterer(base prometheus.Registerer, env string) prometheus.Registerer {
	return prometheus.WrapRegistererWith(prometheus.Labels{
		"domain":      "notifications", // platform domain — Tier 1 required label
		"service":     "api",           // service within domain — Tier 1, 2 required label
		"environment": env,             // deployment environment — Tier 1, 2 required label
	}, base)
}

// ─────────────────────────────────────────────────────────────────────────────
// Tier 3 — notification_api_unread_cache_* (U-3)
//
// Decision: unique to notification-api; no other notification-domain service
// maintains a Valkey unread-count cache.
// Semantic: tracks cache efficiency for the unread badge (GET /api/v1/notifications/unread-count).
// Cardinality: simple counter, no variable labels — O(1).
// ─────────────────────────────────────────────────────────────────────────────

// UnreadCacheLookups counts every Valkey GET attempt for the per-user unread count.
// Denominator for the cache-hit-rate SLO (hits / lookups).
var UnreadCacheLookups = prometheus.NewCounter(prometheus.CounterOpts{
	Name: "notification_api_unread_cache_lookups_total",
	Help: "Total Valkey GET calls for the unread notification count (U-3). " +
		"Denominator for cache-hit-rate = hits / lookups.",
})

// UnreadCacheHits counts Valkey GET hits for the unread count.
// Numerator for cache-hit-rate. A miss triggers the SQL fallback path.
var UnreadCacheHits = prometheus.NewCounter(prometheus.CounterOpts{
	Name: "notification_api_unread_cache_hits_total",
	Help: "Valkey GET hits for the unread notification count (U-3). " +
		"cache-hit-rate = notification_api_unread_cache_hits_total / notification_api_unread_cache_lookups_total.",
})

// ─────────────────────────────────────────────────────────────────────────────
// Tier 3 — notification_api_*_install_total (T-5, T-9)
//
// Decision: OAuth / admin-consent install flows are unique to the api service;
// router, dispatcher, and jobs do not handle installation.
// Label `outcome`: bounded set {"success", "failed"} — approved dimension.
// Cardinality: 2 label values × 1 counter = O(1).
// ─────────────────────────────────────────────────────────────────────────────

// SlackInstall counts Slack OAuth install outcomes (T-5 callback).
// Incremented at the callback step — not at the initiation step — so it only
// counts completed flows.
// outcome: "success" (integration row inserted) | "failed" (any error or denial).
var SlackInstall = prometheus.NewCounterVec(prometheus.CounterOpts{
	Name: "notification_api_slack_install_total",
	Help: "Slack OAuth install attempts counted at the callback step (T-5). " +
		"outcome: success | failed.",
}, []string{"outcome"})

// TeamsInstall counts Teams admin-consent install outcomes (T-9 callback).
// outcome: "success" (admin_consent=True, row inserted) | "failed" (denial or error).
var TeamsInstall = prometheus.NewCounterVec(prometheus.CounterOpts{
	Name: "notification_api_teams_install_total",
	Help: "Teams admin-consent install attempts counted at the callback step (T-9). " +
		"outcome: success | failed.",
}, []string{"outcome"})

// ─────────────────────────────────────────────────────────────────────────────
// Tier 3 — notification_api_callback_total (CB-1, CB-2)
//
// Decision: provider callbacks are admitted only to the api service; no other
// notification-domain service has internet-facing callback routes.
// Labels: bounded label set, low cardinality:
//   provider:   "slack" | "teams"                   (2 values)
//   event_type: Slack event type or Teams activity   (bounded, ~10 values)
//   outcome:    "success" | "rejected" | "error"     (3 values)
// Cardinality: 2 × ~10 × 3 = O(60) series.
// Approved dimensions per Standard: event_type, outcome (domain-approved).
// ─────────────────────────────────────────────────────────────────────────────

// CallbackTotal counts provider callback events processed at CB-1 (Slack Events API)
// and CB-2 (Teams Bot Framework).
// rejected = signature/JWT validation failed; error = internal processing error.
var CallbackTotal = prometheus.NewCounterVec(prometheus.CounterOpts{
	Name: "notification_api_callback_total",
	Help: "Provider callback events processed (CB-1 Slack Events API, CB-2 Teams Bot Framework). " +
		"provider: slack | teams. outcome: success | rejected | error.",
}, []string{"provider", "event_type", "outcome"})

// ─────────────────────────────────────────────────────────────────────────────
// Tier 3 — notification_api_integration_revocations_total (T-7, T-11, CB-1)
//
// Decision: integration lifecycle management is api-specific. This counter
// tracks the shared revocation path that cancels pending deliveries (ST-5)
// and triggers I-1.  Distinct from callback_total (which tracks all CB-1
// events) — this counter is incremented only when the revocation transaction
// commits.
// Labels:
//   provider: "slack" | "teams"       (2 values)
//   trigger:  "admin" | "callback"    (2 values) — distinguishes T-7/T-11 from CB-1
// Cardinality: 2 × 2 = O(4) series.
// ─────────────────────────────────────────────────────────────────────────────

// IntegrationRevocations counts successful integration revocations.
// Incremented after the revocation transaction commits (delivery cancellations
// and user link unlinking are complete).
// trigger: "admin" (T-7 Slack uninstall / T-11 Teams uninstall) | "callback" (CB-1).
var IntegrationRevocations = prometheus.NewCounterVec(prometheus.CounterOpts{
	Name: "notification_api_integration_revocations_total",
	Help: "Successful integration revocations (pending deliveries cancelled, users unlinked). " +
		"provider: slack | teams. trigger: admin | callback.",
}, []string{"provider", "trigger"})

// ─────────────────────────────────────────────────────────────────────────────
// Tier 3 — notification_api_suppression_removes_total (O-3)
//
// Decision: the email suppression management endpoint (O-3) is unique to the
// api service; it calls the SECURITY DEFINER function in the shared schema.
// Cardinality: simple counter, no variable labels — O(1).
// ─────────────────────────────────────────────────────────────────────────────

// SuppressionRemoves counts successful email suppression removals by an operator.
// Incremented on the success path of O-3 DELETE (suppression existed and was removed).
// No-op removes (address not suppressed) are not counted.
var SuppressionRemoves = prometheus.NewCounter(prometheus.CounterOpts{
	Name: "notification_api_suppression_removes_total",
	Help: "Email suppressions removed by an operator via O-3 DELETE. " +
		"Only incremented when a suppression row existed and was deleted.",
})

// ─────────────────────────────────────────────────────────────────────────────
// Tier 3 — notification_api_audit_log_failures_total (T-2, O-3)
//
// Decision: best-effort AL-5 writes are unique to the api service (the router
// and dispatcher do not write to AL-5 directly).
// Non-paging: audit log unavailability must never block business operations.
// Use for trending and dependency-health monitoring of the IAM Audit Log service.
// Cardinality: simple counter, no variable labels — O(1).
// ─────────────────────────────────────────────────────────────────────────────

// AuditLogFailures counts best-effort AL-5 audit log call failures.
// Covers both T-2 (config.tenant_setting.changed) and O-3 (email.suppression_removed).
// Non-paging; use for trending — alert only on sustained elevation.
var AuditLogFailures = prometheus.NewCounter(prometheus.CounterOpts{
	Name: "notification_api_audit_log_failures_total",
	Help: "Best-effort AL-5 audit log call failures (T-2 settings, O-3 suppression remove). " +
		"Non-paging; use for sustained-elevation alerting only.",
})

// ─────────────────────────────────────────────────────────────────────────────
// Init registers all notification-api Tier 3 metrics on reg.
//
// reg MUST be the labeled registerer produced by LabeledRegisterer() in main()
// so that every metric automatically carries the standard const labels
// (domain, service, environment).  Passing the raw gincommon registerer
// violates Standard Rule 8 and causes CI metricslint to fail.
//
// Must be called once in main() before any HTTP handler fires.
// ─────────────────────────────────────────────────────────────────────────────
func Init(reg prometheus.Registerer) {
	reg.MustRegister(
		UnreadCacheLookups,
		UnreadCacheHits,
		SlackInstall,
		TeamsInstall,
		CallbackTotal,
		IntegrationRevocations,
		SuppressionRemoves,
		AuditLogFailures,
	)
}
