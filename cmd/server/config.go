package main

import (
	"fmt"
	"os"
	"strconv"
)

// Config holds all environment-variable configuration for notification-api.
// All secrets are injected via External Secrets from OpenBao.
type Config struct {
	// Database
	DBURL string

	// Valkey (Redis-compatible)
	ValkeyAddr     string
	ValkeyPassword string

	// Slack OAuth
	SlackClientID      string
	SlackClientSecret  string
	SlackSigningSecret string
	SlackStateSecret   string // shared with Teams OAuth state
	// Optional overrides — point at a mock server (e.g. Mockoon) for local testing.
	// When empty the service uses the real Slack API endpoints.
	SlackTokenURL  string // default: https://slack.com/api/oauth.v2.access
	SlackRevokeURL string // default: https://slack.com/api/auth.revoke

	// Microsoft Teams
	TeamsBotAppID string
	// Optional override — point at a mock JWKS server for local testing.
	// When empty the validator fetches from the real Bot Framework OpenID config.
	TeamsOpenIDConfigURL string // default: https://login.botframework.com/v1/.well-known/openidconfiguration

	// OpenBao (secret manager)
	OpenBaoAddr  string
	OpenBaoToken string

	// Email address hashing (notification-common/pkg/addr)
	AddrHMACKey string

	// Schema gate (set at build time via ldflags)
	NotificationSchemaMinVersion string

	// Observability — required by the Enterprise Platform Observability Standard.
	// Allowed values: development | staging | production
	// Used as the `environment` const label on all Tier 1, 2, and 3 metrics.
	Environment string

	// Downstream services
	AuditLogBaseURL    string
	UserProfileBaseURL string
	AppBaseURL         string // e.g. https://app.bcbpsolutions.com

	// Internal caller — mTLS SPIFFE principal of notification-jobs (optional).
	// Format: cluster.local/ns/<namespace>/sa/notification-jobs
	// When empty (local dev) the XFCC check is skipped.
	NotificationJobsPrincipal string

	// Docs
	DocsEnabled bool // DOCS_ENABLED=true → Swagger UI at /swagger/index.html

	// Listener
	Port        int
	MetricsPort int
}

// Load reads and validates all required environment variables.
func loadConfig() (*Config, error) {
	c := &Config{
		DBURL:                        required("DB_URL"),
		ValkeyAddr:                   required("VALKEY_ADDR"),
		ValkeyPassword:               optional("VALKEY_PASSWORD"),
		SlackClientID:                required("SLACK_CLIENT_ID"),
		SlackClientSecret:            required("SLACK_CLIENT_SECRET"),
		SlackSigningSecret:           required("SLACK_SIGNING_SECRET"),
		SlackStateSecret:             required("SLACK_STATE_SECRET"),
		SlackTokenURL:                optional("SLACK_TOKEN_URL"),
		SlackRevokeURL:               optional("SLACK_REVOKE_URL"),
		TeamsBotAppID:                required("TEAMS_BOT_APP_ID"),
		TeamsOpenIDConfigURL:         optional("TEAMS_OPENID_CONFIG_URL"),
		OpenBaoAddr:                  required("OPENBAO_ADDR"),
		OpenBaoToken:                 required("OPENBAO_TOKEN"),
		AddrHMACKey:                  required("ADDR_HMAC_KEY"),
		NotificationSchemaMinVersion: required("NOTIFICATION_SCHEMA_MIN_VERSION"),
		Environment:                  required("ENVIRONMENT"),
		AuditLogBaseURL:              required("AUDIT_LOG_BASE_URL"),
		UserProfileBaseURL:           required("USER_PROFILE_BASE_URL"),
		AppBaseURL:                   optional("APP_BASE_URL"),
		NotificationJobsPrincipal:    optional("NOTIFICATION_JOBS_PRINCIPAL"),
		DocsEnabled:                  optional("DOCS_ENABLED") == "true",
	}

	var err error
	if c.Port, err = intEnv("PORT", 8080); err != nil {
		return nil, err
	}
	if c.MetricsPort, err = intEnv("METRICS_PORT", 9090); err != nil {
		return nil, err
	}

	if err := c.validate(); err != nil {
		return nil, err
	}
	return c, nil
}

func (c *Config) validate() error {
	missing := []string{}
	check := func(name, val string) {
		if val == "" {
			missing = append(missing, name)
		}
	}
	check("DB_URL", c.DBURL)
	check("VALKEY_ADDR", c.ValkeyAddr)
	check("SLACK_CLIENT_ID", c.SlackClientID)
	check("SLACK_CLIENT_SECRET", c.SlackClientSecret)
	check("SLACK_SIGNING_SECRET", c.SlackSigningSecret)
	check("SLACK_STATE_SECRET", c.SlackStateSecret)
	check("TEAMS_BOT_APP_ID", c.TeamsBotAppID)
	check("OPENBAO_ADDR", c.OpenBaoAddr)
	check("OPENBAO_TOKEN", c.OpenBaoToken)
	check("ADDR_HMAC_KEY", c.AddrHMACKey)
	check("NOTIFICATION_SCHEMA_MIN_VERSION", c.NotificationSchemaMinVersion)
	check("ENVIRONMENT", c.Environment)
	check("AUDIT_LOG_BASE_URL", c.AuditLogBaseURL)
	check("USER_PROFILE_BASE_URL", c.UserProfileBaseURL)
	if len(missing) > 0 {
		return fmt.Errorf("missing required env vars: %v", missing)
	}
	return nil
}

// IsDevLike reports whether env is a development-like environment (local,
// dev, or test). Used by the server to pick human-readable log format and
// gin's debug mode.
func IsDevLike(env string) bool {
	return env == "local" || env == "dev" || env == "test"
}

func required(key string) string { return os.Getenv(key) }
func optional(key string) string { return os.Getenv(key) }

func intEnv(key string, def int) (int, error) {
	v := os.Getenv(key)
	if v == "" {
		return def, nil
	}
	n, err := strconv.Atoi(v)
	if err != nil {
		return 0, fmt.Errorf("env %s: %w", key, err)
	}
	return n, nil
}
