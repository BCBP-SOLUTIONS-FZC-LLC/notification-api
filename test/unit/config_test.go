package unit

import (
	"testing"

	"github.com/BCBP-SOLUTIONS-FZC-LLC/notification-api/internal/config"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// setRequiredEnv sets all required environment variables and returns the keys
// so callers can decide to override individual ones.
func setRequiredEnv(t *testing.T) {
	t.Helper()
	t.Setenv("DB_URL", "postgres://user:pass@localhost:5432/notif")
	t.Setenv("VALKEY_ADDR", "localhost:6379")
	t.Setenv("SLACK_CLIENT_ID", "slack-client-id")
	t.Setenv("SLACK_CLIENT_SECRET", "slack-client-secret")
	t.Setenv("SLACK_SIGNING_SECRET", "slack-signing-secret")
	t.Setenv("SLACK_STATE_SECRET", "slack-state-secret")
	t.Setenv("TEAMS_BOT_APP_ID", "teams-bot-app-id")
	t.Setenv("OPENBAO_ADDR", "https://openbao.example.com")
	t.Setenv("OPENBAO_TOKEN", "s.openbao-token")
	t.Setenv("ADDR_HMAC_KEY", "hmac-key-value")
	t.Setenv("NOTIFICATION_SCHEMA_MIN_VERSION", "20240101000000")
	t.Setenv("ENVIRONMENT", "development")
	t.Setenv("AUDIT_LOG_BASE_URL", "https://audit.example.com")
	t.Setenv("USER_PROFILE_BASE_URL", "https://profile.example.com")
}

// ─── Happy path ───────────────────────────────────────────────────────────────

func TestLoad_AllRequiredVars_ReturnsConfig(t *testing.T) {
	setRequiredEnv(t)
	t.Setenv("PORT", "9000")
	t.Setenv("METRICS_PORT", "9091")
	t.Setenv("VALKEY_PASSWORD", "v4lk3y-pass")
	t.Setenv("APP_BASE_URL", "https://app.example.com")

	cfg, err := config.Load()
	require.NoError(t, err)
	require.NotNil(t, cfg)

	assert.Equal(t, "postgres://user:pass@localhost:5432/notif", cfg.DBURL)
	assert.Equal(t, "localhost:6379", cfg.ValkeyAddr)
	assert.Equal(t, "v4lk3y-pass", cfg.ValkeyPassword)
	assert.Equal(t, "slack-client-id", cfg.SlackClientID)
	assert.Equal(t, "slack-client-secret", cfg.SlackClientSecret)
	assert.Equal(t, "slack-signing-secret", cfg.SlackSigningSecret)
	assert.Equal(t, "slack-state-secret", cfg.SlackStateSecret)
	assert.Equal(t, "teams-bot-app-id", cfg.TeamsBotAppID)
	assert.Equal(t, "https://openbao.example.com", cfg.OpenBaoAddr)
	assert.Equal(t, "s.openbao-token", cfg.OpenBaoToken)
	assert.Equal(t, "hmac-key-value", cfg.AddrHMACKey)
	assert.Equal(t, "20240101000000", cfg.NotificationSchemaMinVersion)
	assert.Equal(t, "development", cfg.Environment)
	assert.Equal(t, "https://audit.example.com", cfg.AuditLogBaseURL)
	assert.Equal(t, "https://profile.example.com", cfg.UserProfileBaseURL)
	assert.Equal(t, "https://app.example.com", cfg.AppBaseURL)
	assert.Equal(t, 9000, cfg.Port)
	assert.Equal(t, 9091, cfg.MetricsPort)
}

// ─── Default ports ────────────────────────────────────────────────────────────

func TestLoad_PORT_DefaultIs8080(t *testing.T) {
	setRequiredEnv(t)
	// PORT not set → default.

	cfg, err := config.Load()
	require.NoError(t, err)
	assert.Equal(t, 8080, cfg.Port)
}

func TestLoad_METRICS_PORT_DefaultIs9090(t *testing.T) {
	setRequiredEnv(t)
	// METRICS_PORT not set → default.

	cfg, err := config.Load()
	require.NoError(t, err)
	assert.Equal(t, 9090, cfg.MetricsPort)
}

// ─── Optional vars ────────────────────────────────────────────────────────────

func TestLoad_VALKEY_PASSWORD_Optional(t *testing.T) {
	setRequiredEnv(t)
	// VALKEY_PASSWORD not set → empty string is allowed.

	cfg, err := config.Load()
	require.NoError(t, err)
	assert.Equal(t, "", cfg.ValkeyPassword)
}

func TestLoad_APP_BASE_URL_Optional(t *testing.T) {
	setRequiredEnv(t)
	// APP_BASE_URL not set → empty string is allowed.

	cfg, err := config.Load()
	require.NoError(t, err)
	assert.Equal(t, "", cfg.AppBaseURL)
}

// ─── Missing required vars ────────────────────────────────────────────────────

func TestLoad_MissingDB_URL_ReturnsError(t *testing.T) {
	setRequiredEnv(t)
	t.Setenv("DB_URL", "")

	_, err := config.Load()
	require.Error(t, err)
	assert.Contains(t, err.Error(), "DB_URL")
}

func TestLoad_MissingMultipleVars_ErrorListsAll(t *testing.T) {
	setRequiredEnv(t)
	t.Setenv("SLACK_CLIENT_ID", "")
	t.Setenv("OPENBAO_ADDR", "")

	_, err := config.Load()
	require.Error(t, err)
	assert.Contains(t, err.Error(), "SLACK_CLIENT_ID")
	assert.Contains(t, err.Error(), "OPENBAO_ADDR")
}

// ─── Invalid PORT ─────────────────────────────────────────────────────────────

func TestLoad_PORT_InvalidValue_ReturnsError(t *testing.T) {
	setRequiredEnv(t)
	t.Setenv("PORT", "not-a-number")

	_, err := config.Load()
	require.Error(t, err)
	assert.Contains(t, err.Error(), "PORT")
}

func TestLoad_METRICS_PORT_InvalidValue_ReturnsError(t *testing.T) {
	setRequiredEnv(t)
	t.Setenv("METRICS_PORT", "abc")

	_, err := config.Load()
	require.Error(t, err)
	assert.Contains(t, err.Error(), "METRICS_PORT")
}
