package metrics

import (
	"testing"

	"github.com/prometheus/client_golang/prometheus"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// ─── LabeledRegisterer ───────────────────────────────────────────────────────

func TestLabeledRegisterer_ReturnsNonNil(t *testing.T) {
	base := prometheus.NewRegistry()
	reg := LabeledRegisterer(base, "test")
	require.NotNil(t, reg)
}

func TestLabeledRegisterer_DifferentEnvs_BothNonNil(t *testing.T) {
	base := prometheus.NewRegistry()
	reg1 := LabeledRegisterer(base, "development")
	reg2 := LabeledRegisterer(base, "production")
	assert.NotNil(t, reg1)
	assert.NotNil(t, reg2)
}

// ─── Init ────────────────────────────────────────────────────────────────────

func TestInit_RegistersAllCountersWithoutPanic(t *testing.T) {
	reg := prometheus.NewRegistry()
	labeledReg := LabeledRegisterer(reg, "test")
	assert.NotPanics(t, func() {
		Init(labeledReg)
	})
}

func TestInit_CalledTwiceOnDifferentRegistries_DoesNotPanic(t *testing.T) {
	reg1 := prometheus.NewRegistry()
	reg2 := prometheus.NewRegistry()
	assert.NotPanics(t, func() {
		Init(LabeledRegisterer(reg1, "test"))
		Init(LabeledRegisterer(reg2, "test"))
	})
}

// ─── Pre-allocated counter vars (usable without calling Init) ─────────────────

func TestUnreadCacheLookups_PreAllocated_NonNil(t *testing.T) {
	assert.NotNil(t, UnreadCacheLookups)
}

func TestUnreadCacheHits_PreAllocated_NonNil(t *testing.T) {
	assert.NotNil(t, UnreadCacheHits)
}

func TestSlackInstall_PreAllocated_NonNil(t *testing.T) {
	assert.NotNil(t, SlackInstall)
}

func TestTeamsInstall_PreAllocated_NonNil(t *testing.T) {
	assert.NotNil(t, TeamsInstall)
}

func TestCallbackTotal_PreAllocated_NonNil(t *testing.T) {
	assert.NotNil(t, CallbackTotal)
}

func TestIntegrationRevocations_PreAllocated_NonNil(t *testing.T) {
	assert.NotNil(t, IntegrationRevocations)
}

func TestSuppressionRemoves_PreAllocated_NonNil(t *testing.T) {
	assert.NotNil(t, SuppressionRemoves)
}

func TestAuditLogFailures_PreAllocated_NonNil(t *testing.T) {
	assert.NotNil(t, AuditLogFailures)
}

// ─── Counter increment smoke tests (no panic, no Init needed) ────────────────

func TestSlackInstall_Inc_DoesNotPanic(t *testing.T) {
	assert.NotPanics(t, func() {
		SlackInstall.WithLabelValues("success").Inc()
		SlackInstall.WithLabelValues("failed").Inc()
	})
}

func TestCallbackTotal_Inc_DoesNotPanic(t *testing.T) {
	assert.NotPanics(t, func() {
		CallbackTotal.WithLabelValues("slack", "url_verification", "success").Inc()
		CallbackTotal.WithLabelValues("teams", "message", "rejected").Inc()
	})
}

func TestIntegrationRevocations_Inc_DoesNotPanic(t *testing.T) {
	assert.NotPanics(t, func() {
		IntegrationRevocations.WithLabelValues("slack", "admin").Inc()
		IntegrationRevocations.WithLabelValues("teams", "callback").Inc()
	})
}

func TestUnreadCacheLookups_Inc_DoesNotPanic(t *testing.T) {
	assert.NotPanics(t, func() {
		UnreadCacheLookups.Inc()
	})
}

func TestUnreadCacheHits_Inc_DoesNotPanic(t *testing.T) {
	assert.NotPanics(t, func() {
		UnreadCacheHits.Inc()
	})
}

func TestSuppressionRemoves_Inc_DoesNotPanic(t *testing.T) {
	assert.NotPanics(t, func() {
		SuppressionRemoves.Inc()
	})
}

func TestAuditLogFailures_Inc_DoesNotPanic(t *testing.T) {
	assert.NotPanics(t, func() {
		AuditLogFailures.Inc()
	})
}

func TestTeamsInstall_Inc_DoesNotPanic(t *testing.T) {
	assert.NotPanics(t, func() {
		TeamsInstall.WithLabelValues("success").Inc()
		TeamsInstall.WithLabelValues("failed").Inc()
	})
}
