//go:build postgres

// Package postgres_test spins up a fresh Postgres 16 container via
// testcontainers-go, creates the two runtime roles (notification_api with
// no BYPASSRLS for RLS-enforced tests; notification_migrator with BYPASSRLS
// for seeding), applies the notification schema, and provides test helpers.
//
// Mirrors the iam-org-membership test/postgres harness exactly:
//   - setupTestDB() returns (appPool, rawPool)
//   - appPool  → pgcommon.Pool bound as notification_api, RLS enforced,
//     GUCProvider wired so SET LOCAL app.tenant_id fires on checkout.
//   - rawPool  → *pgxpool.Pool bound as superuser (postgres), used only to
//     seed rows — bypasses RLS naturally.
//
// Requires Docker. Build tag: postgres.
// Run: go test -tags=postgres ./test/postgres/...
package postgres_test

import (
	"context"
	"fmt"
	"testing"
	"time"

	pgcomdomain "github.com/BCBP-SOLUTIONS-FZC-LLC/platform-pgcommon/v2/pkg/domain"
	pgcommon "github.com/BCBP-SOLUTIONS-FZC-LLC/platform-pgcommon/v2/pkg/pgcommon"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/stretchr/testify/require"
	"github.com/testcontainers/testcontainers-go"
	tcpostgres "github.com/testcontainers/testcontainers-go/modules/postgres"
	"github.com/testcontainers/testcontainers-go/wait"
)

const (
	appRolePassword = "notifapppassword-testonly"
	testDBName      = "notification_test"
)

// setupTestDB spins up a Postgres 16 container, creates the notification_api
// role (NOBYPASSRLS), applies the full schema DDL, and returns:
//
//	appPool — pgcommon.Pool as notification_api, GUCSetFromContext wired (RLS enforced)
//	rawPool — superuser pgxpool.Pool, used only to seed rows (bypasses RLS)
//
// Retries up to 3 times on container/port transient failures.
func setupTestDB(t testing.TB) (*pgcommon.Pool, *pgxpool.Pool) {
	t.Helper()
	if testing.Short() {
		t.Skip("skipping postgres integration test in short mode")
	}
	ctx := context.Background()

	const maxAttempts = 3
	var pgc *tcpostgres.PostgresContainer
	var superDSN string
	var err error

	for attempt := 1; attempt <= maxAttempts; attempt++ {
		pgc, err = tcpostgres.Run(ctx,
			"postgres:16-alpine",
			tcpostgres.WithDatabase(testDBName),
			tcpostgres.WithUsername("postgres"),
			tcpostgres.WithPassword("testpassword"),
			// Wait for BOTH the log message AND the port to be accepting
			// connections. The log-only strategy occasionally reports ready
			// before Docker finishes binding the host port, causing a
			// "connection refused" on the first pool connection attempt.
			testcontainers.WithWaitStrategy(
				wait.ForAll(
					wait.ForLog("database system is ready to accept connections").
						WithOccurrence(2).
						WithStartupTimeout(60*time.Second),
					wait.ForListeningPort("5432/tcp").
						WithStartupTimeout(60*time.Second),
				),
			),
		)
		if err == nil {
			superDSN, err = pgc.ConnectionString(ctx, "sslmode=disable")
			if err == nil {
				break
			}
			_ = pgc.Terminate(ctx)
		}
		t.Logf("setupTestDB: attempt %d/%d failed: %v", attempt, maxAttempts, err)
		time.Sleep(time.Duration(attempt) * 500 * time.Millisecond)
	}
	require.NoError(t, err, "postgres container failed after %d attempts", maxAttempts)
	t.Cleanup(func() { _ = pgc.Terminate(ctx) })

	// Open superuser pool for DDL + seeding.
	rawPool, err := pgxpool.New(ctx, superDSN)
	require.NoError(t, err, "superuser pgxpool.New")
	t.Cleanup(rawPool.Close)

	// Create the app role BEFORE schema (so GRANTs can reference it).
	_, err = rawPool.Exec(ctx, fmt.Sprintf(
		`CREATE ROLE notification_api LOGIN PASSWORD '%s' NOBYPASSRLS`, appRolePassword))
	require.NoError(t, err)

	// Apply schema using the superuser pool.
	applySchema(t, rawPool)

	// Build the app DSN by extracting host:port/dbname from the super DSN
	// and replacing the credentials. The super DSN format from testcontainers is:
	//   postgres://postgres:testpassword@host:port/dbname?sslmode=disable
	// We strip everything before the @ and everything from ? onwards.
	hostPortDB := superDSN
	if idx := len("postgres://postgres:testpassword@"); len(hostPortDB) > idx {
		hostPortDB = hostPortDB[idx:]
	}
	if idx := indexOf(hostPortDB, "?"); idx >= 0 {
		hostPortDB = hostPortDB[:idx]
	}
	appDSN := fmt.Sprintf("postgres://notification_api:%s@%s?sslmode=disable",
		appRolePassword, hostPortDB)
	appPool, err := pgcommon.NewPool(ctx, pgcommon.Config{
		DSN:         appDSN,
		GUCProvider: pgcommon.GUCSetFromContext,
	})
	require.NoError(t, err, "notification_api pgcommon.NewPool")
	t.Cleanup(appPool.Close)

	return appPool, rawPool
}

// applySchema creates all notification domain objects using the superuser pool.
// In production these are managed by notification-common migrations;
// here we replicate them inline so tests don't need a running migrate binary.
func applySchema(t testing.TB, pool *pgxpool.Pool) {
	t.Helper()
	ctx := context.Background()

	ddl := `
-- Extensions
CREATE EXTENSION IF NOT EXISTS "pgcrypto";

-- Enums (idempotent via DO blocks)
DO $$ BEGIN
  CREATE TYPE notif_urgency AS ENUM ('normal', 'high', 'critical');
EXCEPTION WHEN duplicate_object THEN NULL; END $$;

DO $$ BEGIN
  CREATE TYPE delivery_status AS ENUM (
    'pending','held','sent','delivered','failed','suppressed','cancelled'
  );
EXCEPTION WHEN duplicate_object THEN NULL; END $$;

DO $$ BEGIN
  CREATE TYPE integration_state AS ENUM ('active','revoked','error');
EXCEPTION WHEN duplicate_object THEN NULL; END $$;

-- notif_channel domain (idempotent via DO block)
DO $$ BEGIN
  CREATE DOMAIN notif_channel AS text
    CHECK (VALUE ~ '^[a-z][a-z0-9_]{1,31}$');
EXCEPTION WHEN duplicate_object THEN NULL; END $$;

-- notifications (partitioned by range on created_at)
CREATE TABLE IF NOT EXISTS notifications (
  id              uuid           NOT NULL,
  tenant_id       uuid           NOT NULL,
  user_id         uuid           NOT NULL,
  type_code       text           NOT NULL,
  urgency         notif_urgency  NOT NULL,
  source_event_id uuid           NOT NULL,
  collapse_key    text           NOT NULL,
  collapse_count  int            NOT NULL DEFAULT 1,
  title           text           NOT NULL,
  body            text           NOT NULL,
  deep_link       text           NOT NULL,
  subject_ref     jsonb          NOT NULL DEFAULT '{}',
  created_at      timestamptz    NOT NULL,
  read_at         timestamptz,
  archived_at     timestamptz,
  PRIMARY KEY (id, created_at)
) PARTITION BY RANGE (created_at);

CREATE TABLE IF NOT EXISTS notifications_default
  PARTITION OF notifications DEFAULT;

CREATE INDEX IF NOT EXISTS idx_notif_inbox
  ON notifications (tenant_id, user_id, created_at DESC)
  WHERE archived_at IS NULL;

CREATE INDEX IF NOT EXISTS idx_notif_unread
  ON notifications (tenant_id, user_id)
  WHERE read_at IS NULL;

DO $$ BEGIN
  CREATE UNIQUE INDEX uq_notifications_event
    ON notifications (source_event_id, user_id, type_code, created_at);
EXCEPTION WHEN duplicate_object THEN NULL; END $$;

-- RLS on notifications
ALTER TABLE notifications ENABLE ROW LEVEL SECURITY;
ALTER TABLE notifications FORCE ROW LEVEL SECURITY;
CREATE POLICY notif_tenant ON notifications
  USING (tenant_id = current_setting('app.tenant_id', true)::uuid);

-- push_devices
CREATE TABLE IF NOT EXISTS push_devices (
  id              uuid        NOT NULL PRIMARY KEY,
  tenant_id       uuid        NOT NULL,
  user_id         uuid        NOT NULL,
  platform        text        NOT NULL CHECK (platform IN ('android','ios','web')),
  fcm_token       text        NOT NULL,
  device_label    text,
  app_version     text,
  last_success_at timestamptz,
  deactivated_at  timestamptz,
  created_at      timestamptz NOT NULL DEFAULT now()
);

DO $$ BEGIN
  CREATE UNIQUE INDEX uq_push_token_active
    ON push_devices (fcm_token) WHERE deactivated_at IS NULL;
EXCEPTION WHEN duplicate_object THEN NULL; END $$;

CREATE INDEX IF NOT EXISTS idx_push_user
  ON push_devices (tenant_id, user_id) WHERE deactivated_at IS NULL;

ALTER TABLE push_devices ENABLE ROW LEVEL SECURITY;
ALTER TABLE push_devices FORCE ROW LEVEL SECURITY;
CREATE POLICY push_tenant ON push_devices
  USING (tenant_id = current_setting('app.tenant_id', true)::uuid);

-- chat_integrations
CREATE TABLE IF NOT EXISTS chat_integrations (
  id                  uuid              NOT NULL PRIMARY KEY,
  tenant_id           uuid              NOT NULL,
  provider            text              NOT NULL CHECK (provider IN ('slack','teams')),
  external_tenant_id  text              NOT NULL,
  secret_path         text,
  default_channel_ref text,
  state               integration_state NOT NULL DEFAULT 'active',
  installed_by        uuid              NOT NULL,
  installed_at        timestamptz       NOT NULL DEFAULT now(),
  revoked_at          timestamptz
);

DO $$ BEGIN
  CREATE UNIQUE INDEX uq_chat_integration
    ON chat_integrations (tenant_id, provider);
EXCEPTION WHEN duplicate_object THEN NULL; END $$;

ALTER TABLE chat_integrations ENABLE ROW LEVEL SECURITY;
ALTER TABLE chat_integrations FORCE ROW LEVEL SECURITY;
-- Tenant-scoped reads: only when a GUC is set (normal user operations).
CREATE POLICY chat_int_tenant ON chat_integrations
  USING (
    current_setting('app.tenant_id', true) IS NOT NULL
    AND current_setting('app.tenant_id', true) <> ''
    AND tenant_id = current_setting('app.tenant_id', true)::uuid
  );
-- System reads: bot-framework callbacks arrive without a tenant GUC because
-- the platform tenant is not yet known (look up by external_tenant_id).
-- runInTxNoGUC clears the GUC; this policy allows cross-tenant SELECT for that case.
CREATE POLICY chat_int_system ON chat_integrations
  FOR SELECT
  USING (
    current_setting('app.tenant_id', true) IS NULL
    OR current_setting('app.tenant_id', true) = ''
  );

-- chat_user_links
CREATE TABLE IF NOT EXISTS chat_user_links (
  id               uuid NOT NULL PRIMARY KEY,
  tenant_id        uuid NOT NULL,
  user_id          uuid NOT NULL,
  integration_id   uuid NOT NULL REFERENCES chat_integrations(id) ON DELETE CASCADE,
  external_user_id text NOT NULL DEFAULT '',
  conversation_ref jsonb,
  status           text NOT NULL CHECK (status IN ('matched','confirmed','unlinked','unavailable')),
  updated_at       timestamptz NOT NULL DEFAULT now()
);

DO $$ BEGIN
  CREATE UNIQUE INDEX uq_chat_user
    ON chat_user_links (integration_id, user_id);
EXCEPTION WHEN duplicate_object THEN NULL; END $$;

ALTER TABLE chat_user_links ENABLE ROW LEVEL SECURITY;
ALTER TABLE chat_user_links FORCE ROW LEVEL SECURITY;
CREATE POLICY chat_link_tenant ON chat_user_links
  USING (tenant_id = current_setting('app.tenant_id', true)::uuid);

-- tenant_notification_settings
CREATE TABLE IF NOT EXISTS tenant_notification_settings (
  tenant_id              uuid            NOT NULL PRIMARY KEY,
  allowed_channels       text[]          NOT NULL,
  external_content_level text,
  record_version         bigint          NOT NULL DEFAULT 1,
  updated_by             uuid,
  updated_at             timestamptz     NOT NULL DEFAULT now(),
  CONSTRAINT chk_in_app_required CHECK (allowed_channels @> ARRAY['in_app']::text[])
);

ALTER TABLE tenant_notification_settings ENABLE ROW LEVEL SECURITY;
ALTER TABLE tenant_notification_settings FORCE ROW LEVEL SECURITY;
CREATE POLICY settings_tenant ON tenant_notification_settings
  USING (tenant_id = current_setting('app.tenant_id', true)::uuid);

-- notification_deliveries (partitioned)
CREATE TABLE IF NOT EXISTS notification_deliveries (
  id                      uuid            NOT NULL,
  tenant_id               uuid            NOT NULL,
  notification_id         uuid            NOT NULL,
  notification_created_at timestamptz     NOT NULL,
  channel                 notif_channel   NOT NULL,
  target_ref              text            NOT NULL,
  target_address_enc      bytea,
  status                  delivery_status NOT NULL DEFAULT 'pending',
  hold_until              timestamptz,
  attempt_count           int             NOT NULL DEFAULT 0,
  provider_message_id     text,
  last_error_code         text,
  recipient_kind          text            NOT NULL DEFAULT 'user' CHECK (recipient_kind IN ('user','address')),
  credential_link_hash    bytea,
  created_at              timestamptz     NOT NULL DEFAULT now(),
  updated_at              timestamptz     NOT NULL DEFAULT now(),
  PRIMARY KEY (id, notification_created_at)
) PARTITION BY RANGE (notification_created_at);

CREATE TABLE IF NOT EXISTS notification_deliveries_default
  PARTITION OF notification_deliveries DEFAULT;

DO $$ BEGIN
  CREATE UNIQUE INDEX uq_delivery
    ON notification_deliveries (notification_id, channel, target_ref, notification_created_at);
EXCEPTION WHEN duplicate_object THEN NULL; END $$;

CREATE INDEX IF NOT EXISTS idx_delivery_chat_target
  ON notification_deliveries (target_ref)
  WHERE channel IN ('slack','teams') AND status IN ('pending','held','failed');

ALTER TABLE notification_deliveries ENABLE ROW LEVEL SECURITY;
ALTER TABLE notification_deliveries FORCE ROW LEVEL SECURITY;
CREATE POLICY delivery_tenant ON notification_deliveries
  USING (tenant_id = current_setting('app.tenant_id', true)::uuid);

-- outbox_events: platform-events/v2 schema (matches migrations 001-010)
CREATE SEQUENCE IF NOT EXISTS outbox_events_ordering_seq;

CREATE TABLE IF NOT EXISTS outbox_events (
  id           uuid        PRIMARY KEY,
  event_type   text        NOT NULL,
  payload      jsonb       NOT NULL,
  tenant_id    text        NOT NULL DEFAULT '',
  trace_id     text        NOT NULL DEFAULT '',
  attempts     int         NOT NULL DEFAULT 0,
  last_error   text        NOT NULL DEFAULT '',
  created_at   timestamptz NOT NULL DEFAULT now(),
  scheduled_at timestamptz NOT NULL DEFAULT now(),
  published_at timestamptz,
  ordering_key text,
  ordering_seq bigint
);

CREATE INDEX IF NOT EXISTS idx_outbox_events_pending
  ON outbox_events (scheduled_at, id) WHERE published_at IS NULL;

CREATE TABLE IF NOT EXISTS outbox_dead_letters (
  id           uuid        PRIMARY KEY,
  event_type   text        NOT NULL,
  payload      jsonb       NOT NULL,
  tenant_id    text        NOT NULL DEFAULT '',
  trace_id     text        NOT NULL DEFAULT '',
  attempts     int         NOT NULL,
  last_error   text        NOT NULL DEFAULT '',
  created_at   timestamptz NOT NULL DEFAULT now(),
  failed_at    timestamptz NOT NULL DEFAULT now(),
  ordering_key text
);

-- email_suppressions (no RLS — accessed only via SECURITY DEFINER functions)
CREATE TABLE IF NOT EXISTS email_suppressions (
  address_hash bytea NOT NULL PRIMARY KEY,
  reason       text  NOT NULL CHECK (reason IN ('hard_bounce','complaint','operator')),
  created_at   timestamptz NOT NULL DEFAULT now()
);

-- SECURITY DEFINER functions so notification_api can call them
-- without direct grant on email_suppressions.
CREATE OR REPLACE FUNCTION email_suppression_find(p_hash bytea)
RETURNS TABLE(reason text, created_at timestamptz)
LANGUAGE sql SECURITY DEFINER AS $$
  SELECT reason, created_at FROM email_suppressions WHERE address_hash = p_hash;
$$;

CREATE OR REPLACE FUNCTION email_suppression_remove(p_hash bytea)
RETURNS void LANGUAGE sql SECURITY DEFINER AS $$
  DELETE FROM email_suppressions WHERE address_hash = p_hash;
$$;

-- Grant notification_api role access to all required objects
GRANT USAGE ON SCHEMA public TO notification_api;
GRANT SELECT, INSERT, UPDATE, DELETE ON notifications TO notification_api;
GRANT SELECT, INSERT, UPDATE, DELETE ON notification_deliveries TO notification_api;
GRANT SELECT, INSERT, UPDATE, DELETE ON push_devices TO notification_api;
GRANT SELECT, INSERT, UPDATE, DELETE ON chat_integrations TO notification_api;
GRANT SELECT, INSERT, UPDATE, DELETE ON chat_user_links TO notification_api;
GRANT SELECT, INSERT, UPDATE, DELETE ON tenant_notification_settings TO notification_api;
GRANT INSERT ON outbox_events TO notification_api;
GRANT EXECUTE ON FUNCTION email_suppression_find(bytea) TO notification_api;
GRANT EXECUTE ON FUNCTION email_suppression_remove(bytea) TO notification_api;
`

	_, err := pool.Exec(ctx, ddl)
	require.NoError(t, err, "failed to apply notification schema DDL")
}

// withTenantCtx returns a context with the tenant GUC set so appPool's
// GUCProvider injects it on the next connection checkout.
func withTenantCtx(tenantID string) context.Context {
	return pgcommon.WithGUCSet(context.Background(), pgcomdomain.GUCSet{TenantID: tenantID})
}

// seedNotification inserts a minimal notification row via the superuser rawPool
// (bypasses RLS) and returns the notification for assertion.
func seedNotification(t testing.TB, rawPool *pgxpool.Pool, tenantID, userID uuid.UUID) struct {
	ID        uuid.UUID
	TypeCode  string
	CreatedAt time.Time
} {
	t.Helper()
	ctx := context.Background()
	notifID := uuid.New()
	now := time.Now().UTC().Truncate(time.Microsecond)

	_, err := rawPool.Exec(ctx, `
		INSERT INTO notifications
		  (id, tenant_id, user_id, type_code, urgency, source_event_id,
		   collapse_key, title, body, deep_link, subject_ref, created_at)
		VALUES ($1,$2,$3,'work.task_assigned','normal',$4,
		        'work.task_assigned','Task assigned','You have a new task.',
		        '/tasks','{}', $5)`,
		notifID, tenantID, userID, uuid.New(), now)
	require.NoError(t, err, "seedNotification")

	return struct {
		ID        uuid.UUID
		TypeCode  string
		CreatedAt time.Time
	}{ID: notifID, TypeCode: "work.task_assigned", CreatedAt: now}
}

func indexOf(s, substr string) int {
	for i := 0; i <= len(s)-len(substr); i++ {
		if s[i:i+len(substr)] == substr {
			return i
		}
	}
	return -1
}
