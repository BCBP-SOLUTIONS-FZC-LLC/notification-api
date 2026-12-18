package unit

import (
	"github.com/BCBP-SOLUTIONS-FZC-LLC/notification-api/internal/adapter/outbound/metrics"
	"testing"

	"github.com/prometheus/client_golang/prometheus"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// ─── LabeledRegisterer ───────────────────────────────────────────────────────

func TestLabeledRegisterer_ReturnsNonNil(t *testing.T) {
	base := prometheus.NewRegistry()
	reg := metrics.LabeledRegisterer(base, "test")
	require.NotNil(t, reg)
}

func TestLabeledRegisterer_DifferentEnvs_BothNonNil(t *testing.T) {
	base := prometheus.NewRegistry()
	reg1 := metrics.LabeledRegisterer(base, "development")
	reg2 := metrics.LabeledRegisterer(base, "production")
	assert.NotNil(t, reg1)
	assert.NotNil(t, reg2)
}

// ─── Init ────────────────────────────────────────────────────────────────────

func TestInit_RegistersAllCountersWithoutPanic(t *testing.T) {
	reg := prometheus.NewRegistry()
	labeledReg := metrics.LabeledRegisterer(reg, "test")
	assert.NotPanics(t, func() {
		metrics.Init(labeledReg)
	})
}

func TestInit_CalledTwiceOnDifferentRegistries_DoesNotPanic(t *testing.T) {
	reg1 := prometheus.NewRegistry()
	reg2 := prometheus.NewRegistry()
	assert.NotPanics(t, func() {
		metrics.Init(metrics.LabeledRegisterer(reg1, "test"))
		metrics.Init(metrics.LabeledRegisterer(reg2, "test"))
	})
}

// ─── Pre-allocated counter vars (usable without calling Init) ─────────────────

func TestUnreadCacheLookups_PreAllocated_NonNil(t *testing.T) {
	assert.NotNil(t, metrics.UnreadCacheLookups)
}

func TestUnreadCacheHits_PreAllocated_NonNil(t *testing.T) {
	assert.NotNil(t, metrics.UnreadCacheHits)
}

func TestSlackInstall_PreAllocated_NonNil(t *testing.T) {
	assert.NotNil(t, metrics.SlackInstall)
}

func TestTeamsInstall_PreAllocated_NonNil(t *testing.T) {
	assert.NotNil(t, metrics.TeamsInstall)
}

func TestCallbackTotal_PreAllocated_NonNil(t *testing.T) {
	assert.NotNil(t, metrics.CallbackTotal)
}

func TestIntegrationRevocations_PreAllocated_NonNil(t *testing.T) {
	assert.NotNil(t, metrics.IntegrationRevocations)
}

func TestSuppressionRemoves_PreAllocated_NonNil(t *testing.T) {
	assert.NotNil(t, metrics.SuppressionRemoves)
}

func TestAuditLogFailures_PreAllocated_NonNil(t *testing.T) {
	assert.NotNil(t, metrics.AuditLogFailures)
}

// ─── Counter increment smoke tests (no panic, no Init needed) ────────────────

func TestSlackInstall_Inc_DoesNotPanic(t *testing.T) {
	assert.NotPanics(t, func() {
		metrics.SlackInstall.WithLabelValues("success").Inc()
		metrics.SlackInstall.WithLabelValues("failed").Inc()
	})
}

func TestCallbackTotal_Inc_DoesNotPanic(t *testing.T) {
	assert.NotPanics(t, func() {
		metrics.CallbackTotal.WithLabelValues("slack", "url_verification", "success").Inc()
		metrics.CallbackTotal.WithLabelValues("teams", "message", "rejected").Inc()
	})
}

func TestIntegrationRevocations_Inc_DoesNotPanic(t *testing.T) {
	assert.NotPanics(t, func() {
		metrics.IntegrationRevocations.WithLabelValues("slack", "admin").Inc()
		metrics.IntegrationRevocations.WithLabelValues("teams", "callback").Inc()
	})
}

func TestUnreadCacheLookups_Inc_DoesNotPanic(t *testing.T) {
	assert.NotPanics(t, func() {
		metrics.UnreadCacheLookups.Inc()
	})
}

func TestUnreadCacheHits_Inc_DoesNotPanic(t *testing.T) {
	assert.NotPanics(t, func() {
		metrics.UnreadCacheHits.Inc()
	})
}

func TestSuppressionRemoves_Inc_DoesNotPanic(t *testing.T) {
	assert.NotPanics(t, func() {
		metrics.SuppressionRemoves.Inc()
	})
}

func TestAuditLogFailures_Inc_DoesNotPanic(t *testing.T) {
	assert.NotPanics(t, func() {
		metrics.AuditLogFailures.Inc()
	})
}

func TestTeamsInstall_Inc_DoesNotPanic(t *testing.T) {
	assert.NotPanics(t, func() {
		metrics.TeamsInstall.WithLabelValues("success").Inc()
		metrics.TeamsInstall.WithLabelValues("failed").Inc()
	})
}
