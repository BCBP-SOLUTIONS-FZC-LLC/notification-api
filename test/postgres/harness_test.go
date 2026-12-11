//go:build postgres

// Package postgres_test contains PostgreSQL integration tests for the
// notification-api repository and service layers (Phase 4).
//
// Prerequisites:
//   - Docker daemon running (testcontainers spins up Postgres automatically)
//   - notification-common migrations available (applied via notification-migrate image)
//
// Run with:
//
//	go test -tags postgres -count=1 -timeout 120s ./test/postgres/...
//
// Or via Makefile:
//
//	make test-integration
package postgres_test

import (
	"context"
	"fmt"
	"os"
	"testing"
	"time"

	"github.com/BCBP-SOLUTIONS-FZC-LLC/notification-api/internal/repo"
	pgcomdomain "github.com/BCBP-SOLUTIONS-FZC-LLC/platform-pgcommon/v2/pkg/domain"
	pgcommon "github.com/BCBP-SOLUTIONS-FZC-LLC/platform-pgcommon/v2/pkg/pgcommon"
	"github.com/google/uuid"
	"github.com/stretchr/testify/require"
	"github.com/testcontainers/testcontainers-go"
	"github.com/testcontainers/testcontainers-go/modules/postgres"
	"github.com/testcontainers/testcontainers-go/wait"
)

const (
	testDBName     = "notification_test"
	testDBUser     = "notification_api"
	testDBPassword = "notification_api_pass"
)

// testEnv holds the shared infrastructure for one test run.
type testEnv struct {
	pool *pgcommon.Pool
}

// TestMain boots one Postgres container for the whole package and tears it
// down on exit. Individual tests share this container.
func TestMain(m *testing.M) {
	ctx := context.Background()

	// Spin up a Postgres 16 container.
	pgContainer, err := postgres.Run(ctx,
		"postgres:16-alpine",
		postgres.WithDatabase(testDBName),
		postgres.WithUsername(testDBUser),
		postgres.WithPassword(testDBPassword),
		testcontainers.WithWaitStrategy(
			wait.ForLog("database system is ready to accept connections").
				WithOccurrence(2).
				WithStartupTimeout(30*time.Second),
		),
	)
	if err != nil {
		fmt.Fprintf(os.Stderr, "failed to start postgres container: %v\n", err)
		os.Exit(1)
	}
	defer func() { _ = pgContainer.Terminate(ctx) }()

	dsn, err := pgContainer.ConnectionString(ctx, "sslmode=disable")
	if err != nil {
		fmt.Fprintf(os.Stderr, "failed to get connection string: %v\n", err)
		os.Exit(1)
	}

	// Store DSN for tests to use.
	os.Setenv("TEST_DATABASE_URL", dsn)

	os.Exit(m.Run())
}

// setupPool creates a pgcommon.Pool for the test database and applies a
// minimal schema so repo functions can run.  t.Cleanup closes the pool.
func setupPool(t *testing.T) *pgcommon.Pool {
	t.Helper()
	dsn := os.Getenv("TEST_DATABASE_URL")
	require.NotEmpty(t, dsn, "TEST_DATABASE_URL must be set")

	pool, err := pgcommon.NewPool(context.Background(), pgcommon.Config{
		DSN:         dsn,
		GUCProvider: pgcommon.GUCSetFromContext,
	})
	require.NoError(t, err)
	t.Cleanup(pool.Close)

	// Apply minimal schema for notification tables.
	applyMinimalSchema(t, pool)
	return pool
}

// applyMinimalSchema creates the tables the repo functions need.
// In production these are managed by notification-common migrations.
func applyMinimalSchema(t *testing.T, pool *pgcommon.Pool) {
	t.Helper()
	ctx := context.Background()

	ddl := `
CREATE EXTENSION IF NOT EXISTS "pgcrypto";

-- Enums
DO $$ BEGIN
  CREATE TYPE notif_urgency AS ENUM ('normal', 'high', 'critical');
EXCEPTION WHEN duplicate_object THEN NULL; END $$;

DO $$ BEGIN
  CREATE TYPE delivery_status AS ENUM (
    'pending', 'held', 'sent', 'delivered', 'failed', 'suppressed', 'cancelled'
  );
EXCEPTION WHEN duplicate_object THEN NULL; END $$;

DO $$ BEGIN
  CREATE TYPE integration_state AS ENUM ('active', 'revoked', 'error');
EXCEPTION WHEN duplicate_object THEN NULL; END $$;

CREATE DOMAIN IF NOT EXISTS notif_channel AS text
  CHECK (VALUE ~ '^[a-z][a-z0-9_]{1,31}$');

-- Core tables
CREATE TABLE IF NOT EXISTS notifications (
  id              uuid         NOT NULL,
  tenant_id       uuid         NOT NULL,
  user_id         uuid         NOT NULL,
  type_code       text         NOT NULL,
  urgency         notif_urgency NOT NULL,
  source_event_id uuid         NOT NULL,
  collapse_key    text         NOT NULL,
  collapse_count  int          NOT NULL DEFAULT 1,
  title           text         NOT NULL,
  body            text         NOT NULL,
  deep_link       text         NOT NULL,
  subject_ref     jsonb        NOT NULL DEFAULT '{}',
  created_at      timestamptz  NOT NULL,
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

CREATE UNIQUE INDEX IF NOT EXISTS uq_notifications_event
  ON notifications (source_event_id, user_id, type_code, created_at);

CREATE TABLE IF NOT EXISTS push_devices (
  id              uuid        NOT NULL PRIMARY KEY,
  tenant_id       uuid        NOT NULL,
  user_id         uuid        NOT NULL,
  platform        text        NOT NULL,
  fcm_token       text        NOT NULL,
  device_label    text,
  app_version     text,
  last_success_at timestamptz,
  deactivated_at  timestamptz,
  created_at      timestamptz NOT NULL DEFAULT now()
);

CREATE UNIQUE INDEX IF NOT EXISTS uq_push_token_active
  ON push_devices (fcm_token)
  WHERE deactivated_at IS NULL;

CREATE INDEX IF NOT EXISTS idx_push_user
  ON push_devices (tenant_id, user_id)
  WHERE deactivated_at IS NULL;

CREATE TABLE IF NOT EXISTS chat_integrations (
  id                 uuid              NOT NULL PRIMARY KEY,
  tenant_id          uuid              NOT NULL,
  provider           text              NOT NULL,
  external_tenant_id text              NOT NULL,
  secret_path        text,
  default_channel_ref text,
  state              integration_state NOT NULL DEFAULT 'active',
  installed_by       uuid              NOT NULL,
  installed_at       timestamptz       NOT NULL DEFAULT now(),
  revoked_at         timestamptz
);

CREATE UNIQUE INDEX IF NOT EXISTS uq_chat_integration
  ON chat_integrations (tenant_id, provider);

CREATE TABLE IF NOT EXISTS chat_user_links (
  id              uuid NOT NULL PRIMARY KEY,
  tenant_id       uuid NOT NULL,
  user_id         uuid NOT NULL,
  integration_id  uuid NOT NULL REFERENCES chat_integrations(id) ON DELETE CASCADE,
  external_user_id text NOT NULL DEFAULT '',
  conversation_ref jsonb,
  status          text NOT NULL,
  updated_at      timestamptz NOT NULL DEFAULT now()
);

CREATE UNIQUE INDEX IF NOT EXISTS uq_chat_user
  ON chat_user_links (integration_id, user_id);

CREATE TABLE IF NOT EXISTS tenant_notification_settings (
  tenant_id              uuid              NOT NULL PRIMARY KEY,
  allowed_channels       notif_channel[]   NOT NULL,
  external_content_level text,
  record_version         bigint            NOT NULL DEFAULT 1,
  updated_by             uuid,
  updated_at             timestamptz       NOT NULL DEFAULT now()
);

CREATE TABLE IF NOT EXISTS notification_deliveries (
  id                     uuid            NOT NULL,
  tenant_id              uuid            NOT NULL,
  notification_id        uuid            NOT NULL,
  notification_created_at timestamptz    NOT NULL,
  channel                notif_channel   NOT NULL,
  target_ref             text            NOT NULL,
  target_address_enc     bytea,
  status                 delivery_status NOT NULL DEFAULT 'pending',
  hold_until             timestamptz,
  attempt_count          int             NOT NULL DEFAULT 0,
  provider_message_id    text,
  last_error_code        text,
  recipient_kind         text            NOT NULL DEFAULT 'user',
  credential_link_hash   bytea,
  created_at             timestamptz     NOT NULL DEFAULT now(),
  updated_at             timestamptz     NOT NULL DEFAULT now(),
  PRIMARY KEY (id, notification_created_at)
) PARTITION BY RANGE (notification_created_at);

CREATE TABLE IF NOT EXISTS notification_deliveries_default
  PARTITION OF notification_deliveries DEFAULT;

CREATE TABLE IF NOT EXISTS outbox_events (
  id           uuid        NOT NULL PRIMARY KEY,
  aggregate_id text        NOT NULL,
  event_type   text        NOT NULL,
  payload      jsonb       NOT NULL,
  created_at   timestamptz NOT NULL,
  published_at timestamptz
);
`
	err := pgcommon.RunInTx(ctx, pool, pgcommon.TxOptions{}, func(ctx context.Context, tx pgcommon.Tx) error {
		_, err := tx.Exec(ctx, ddl)
		return err
	})
	require.NoError(t, err, "failed to apply minimal schema")
}

// withTenantCtx returns a context with the given tenant GUC set.
func withTenantCtx(tenantID string) context.Context {
	return pgcommon.WithGUCSet(context.Background(), pgcomdomain.GUCSet{TenantID: tenantID})
}

// withUserTenantCtx returns a context with both user and tenant GUC set.
func withUserTenantCtx(tenantID, userID string) context.Context {
	return pgcommon.WithGUCSet(context.Background(), pgcomdomain.GUCSet{
		TenantID: tenantID,
		UserID:   userID,
	})
}

// seedNotification inserts a minimal notification row for testing.
func seedNotification(t *testing.T, pool *pgcommon.Pool, tenantID, userID uuid.UUID) repo.Notification {
	t.Helper()
	ctx := withTenantCtx(tenantID.String())
	notifID := uuid.New()
	now := time.Now().UTC().Truncate(time.Microsecond)

	err := pgcommon.RunInTx(ctx, pool, pgcommon.TxOptions{}, func(ctx context.Context, tx pgcommon.Tx) error {
		_, err := tx.Exec(ctx, `
			INSERT INTO notifications (id, tenant_id, user_id, type_code, urgency, source_event_id,
			  collapse_key, title, body, deep_link, subject_ref, created_at)
			VALUES ($1,$2,$3,'work.task_assigned','normal',$4,'work.task_assigned',
			        'Task assigned','You have a new task.','/tasks','{}',$5)`,
			notifID, tenantID, userID, uuid.New(), now)
		return err
	})
	require.NoError(t, err)

	return repo.Notification{
		ID:        notifID,
		TypeCode:  "work.task_assigned",
		Urgency:   "normal",
		Title:     "Task assigned",
		Body:      "You have a new task.",
		DeepLink:  "/tasks",
		CreatedAt: now,
	}
}
