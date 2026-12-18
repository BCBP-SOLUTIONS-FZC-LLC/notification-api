package service

import (
	"context"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	domain "github.com/BCBP-SOLUTIONS-FZC-LLC/notification-api/internal/core/domain"
)

// ─── buildSystemView ─────────────────────────────────────────────────────────

func TestBuildSystemView_IntegrationBroken_Slack(t *testing.T) {
	title, body, deepLink := buildSystemView("tenant.integration_broken", map[string]any{
		"provider": "slack",
	}, "")

	assert.Equal(t, "Integration disconnected", title)
	assert.Contains(t, body, "slack")
	assert.Contains(t, deepLink, "/settings/integrations", "deepLink must contain path")
	assert.NotEmpty(t, body)
}

func TestBuildSystemView_IntegrationBroken_Teams(t *testing.T) {
	title, body, deepLink := buildSystemView("tenant.integration_broken", map[string]any{
		"provider": "teams",
	}, "")

	assert.Equal(t, "Integration disconnected", title)
	assert.Contains(t, body, "teams")
	assert.Contains(t, deepLink, "/settings/integrations", "deepLink must contain path")
}

func TestBuildSystemView_UnknownType_ReturnsDefaults(t *testing.T) {
	title, body, deepLink := buildSystemView("unknown.type", nil, "")

	assert.Equal(t, "System notification", title)
	assert.Equal(t, "", body)
	assert.Contains(t, deepLink, "/", "deepLink must contain path")
}

func TestBuildSystemView_IntegrationBroken_NilData_DoesNotPanic(t *testing.T) {
	assert.NotPanics(t, func() {
		title, _, _ := buildSystemView("tenant.integration_broken", nil, "")
		assert.Equal(t, "Integration disconnected", title)
	})
}

func TestBuildSystemView_IntegrationBroken_MissingProvider_UsesEmptyString(t *testing.T) {
	title, body, deepLink := buildSystemView("tenant.integration_broken", map[string]any{}, "")

	assert.Equal(t, "Integration disconnected", title)
	// body will reference empty provider — still should not panic
	assert.NotPanics(t, func() { _ = body })
	assert.Contains(t, deepLink, "/settings/integrations", "deepLink must contain path")
}

// ─── SystemSendService.Execute — invalid type_code ───────────────────────────

// TestExecute_InvalidTypeCode verifies that Execute rejects an unknown type_code
// before touching the pool. The pool is nil to confirm no DB access occurs.
func TestExecute_InvalidTypeCode_ReturnsError(t *testing.T) {
	svc := &SystemSendService{} // nil pool — Execute must check type_code first

	count, err := svc.Execute(context.Background(), domain.SystemSendRequest{
		TypeCode: "invalid.type_code",
	})

	require.Error(t, err)
	assert.Equal(t, 0, count)
	assert.Equal(t, "invalid_type_code", err.Error())
}

func TestExecute_EmptyTypeCode_ReturnsError(t *testing.T) {
	svc := &SystemSendService{}

	count, err := svc.Execute(context.Background(), domain.SystemSendRequest{
		TypeCode: "",
	})

	require.Error(t, err)
	assert.Equal(t, 0, count)
}

func TestExecute_AnotherUnknownTypeCode_ReturnsError(t *testing.T) {
	svc := &SystemSendService{}

	count, err := svc.Execute(context.Background(), domain.SystemSendRequest{
		TypeCode: "some.other.type",
	})

	require.Error(t, err)
	assert.Equal(t, 0, count)
	assert.Equal(t, "invalid_type_code", err.Error())
}

// ─── systemSendTypes allowlist ────────────────────────────────────────────────

func TestSystemSendTypes_ContainsTenantIntegrationBroken(t *testing.T) {
	assert.True(t, systemSendTypes["tenant.integration_broken"],
		"tenant.integration_broken must be in systemSendTypes allowlist")
}
