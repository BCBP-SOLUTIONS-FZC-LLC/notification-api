//go:build postgres

// teamscallback_postgres_test.go — white-box integration test for
// storeConversationRef using a real Postgres pool (testcontainers).
// This file is tagged //go:build postgres so it only runs in the postgres suite.
package handler

import (
	"context"
	"encoding/json"
	"fmt"
	"testing"
	"time"

	"github.com/BCBP-SOLUTIONS-FZC-LLC/notification-api/internal/adapter/outbound/postgres"
	pgcomdomain "github.com/BCBP-SOLUTIONS-FZC-LLC/platform-pgcommon/v2/pkg/domain"
	pgcommon "github.com/BCBP-SOLUTIONS-FZC-LLC/platform-pgcommon/v2/pkg/pgcommon"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"github.com/testcontainers/testcontainers-go"
	tcpostgres "github.com/testcontainers/testcontainers-go/modules/postgres"
	"github.com/testcontainers/testcontainers-go/wait"
)

func setupHandlerTestDB(t testing.TB) (*pgcommon.Pool, *pgxpool.Pool) {
	t.Helper()
	ctx := context.Background()
	pgc, err := tcpostgres.Run(ctx,
		"postgres:16-alpine",
		tcpostgres.WithDatabase("notification_handler_test"),
		tcpostgres.WithUsername("postgres"),
		tcpostgres.WithPassword("testpassword"),
		testcontainers.WithWaitStrategy(
			wait.ForLog("database system is ready to accept connections").
				WithOccurrence(2).WithStartupTimeout(60*time.Second),
		),
	)
	require.NoError(t, err)
	t.Cleanup(func() { _ = pgc.Terminate(ctx) })

	superDSN, err := pgc.ConnectionString(ctx, "sslmode=disable")
	require.NoError(t, err)

	rawPool, err := pgxpool.New(ctx, superDSN)
	require.NoError(t, err)
	t.Cleanup(rawPool.Close)

	// Create notification_api role
	_, _ = rawPool.Exec(ctx, `CREATE ROLE notification_api LOGIN PASSWORD 'testpass' NOBYPASSRLS`)

	// Apply minimal schema (same DDL as test/postgres harness)
	_, err = rawPool.Exec(ctx, `
CREATE EXTENSION IF NOT EXISTS "pgcrypto";
DO $$ BEGIN CREATE TYPE integration_state AS ENUM ('active','revoked','error'); EXCEPTION WHEN duplicate_object THEN NULL; END $$;
DO $$ BEGIN CREATE DOMAIN notif_channel AS text CHECK (VALUE ~ '^[a-z][a-z0-9_]{1,31}$'); EXCEPTION WHEN duplicate_object THEN NULL; END $$;
CREATE TABLE IF NOT EXISTS chat_integrations (
  id uuid NOT NULL PRIMARY KEY, tenant_id uuid NOT NULL, provider text NOT NULL,
  external_tenant_id text NOT NULL, secret_path text, default_channel_ref text,
  state integration_state NOT NULL DEFAULT 'active', installed_by uuid NOT NULL,
  installed_at timestamptz NOT NULL DEFAULT now(), revoked_at timestamptz
);
CREATE TABLE IF NOT EXISTS chat_user_links (
  id uuid NOT NULL PRIMARY KEY, tenant_id uuid NOT NULL, user_id uuid NOT NULL,
  integration_id uuid NOT NULL REFERENCES chat_integrations(id) ON DELETE CASCADE,
  external_user_id text NOT NULL DEFAULT '',
  conversation_ref jsonb, status text NOT NULL, updated_at timestamptz NOT NULL DEFAULT now()
);
DO $$ BEGIN CREATE UNIQUE INDEX uq_chat_integration ON chat_integrations (tenant_id, provider); EXCEPTION WHEN duplicate_object THEN NULL; END $$;
DO $$ BEGIN CREATE UNIQUE INDEX uq_chat_user ON chat_user_links (integration_id, user_id); EXCEPTION WHEN duplicate_object THEN NULL; END $$;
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
-- the platform tenant is not yet known (we look it up by external_tenant_id).
-- runInTxNoGUC clears the GUC; this policy allows cross-tenant SELECT for that case.
CREATE POLICY chat_int_system ON chat_integrations
  FOR SELECT
  USING (
    current_setting('app.tenant_id', true) IS NULL
    OR current_setting('app.tenant_id', true) = ''
  );
ALTER TABLE chat_user_links ENABLE ROW LEVEL SECURITY;
ALTER TABLE chat_user_links FORCE ROW LEVEL SECURITY;
CREATE POLICY chat_link_tenant ON chat_user_links USING (tenant_id = current_setting('app.tenant_id', true)::uuid);
GRANT USAGE ON SCHEMA public TO notification_api;
GRANT SELECT, INSERT, UPDATE, DELETE ON chat_integrations TO notification_api;
GRANT SELECT, INSERT, UPDATE, DELETE ON chat_user_links TO notification_api;
`)
	require.NoError(t, err)

	// App pool
	hostPortDB := superDSN
	if idx := len("postgres://postgres:testpassword@"); len(hostPortDB) > idx {
		hostPortDB = hostPortDB[idx:]
	}
	if idx := func() int {
		for i, c := range hostPortDB {
			if c == '?' {
				return i
			}
		}
		return -1
	}(); idx >= 0 {
		hostPortDB = hostPortDB[:idx]
	}
	appDSN := fmt.Sprintf("postgres://notification_api:testpass@%s?sslmode=disable", hostPortDB)
	appPool, err := pgcommon.NewPool(ctx, pgcommon.Config{
		DSN:         appDSN,
		GUCProvider: pgcommon.GUCSetFromContext,
	})
	require.NoError(t, err)
	t.Cleanup(appPool.Close)

	return appPool, rawPool
}

// CB-2-HANDLER: storeConversationRef stores Teams conversation reference
// This white-box test covers storeConversationRef directly since it
// cannot be reached via the full HTTP path without a valid Bot Framework JWT.
func TestTeamsCallback_storeConversationRef_WithRealDB(t *testing.T) {
	t.Parallel()
	appPool, rawPool := setupHandlerTestDB(t)

	tenantID := uuid.New()
	integrationID := uuid.New()
	userID := uuid.New()
	externalUserID := "aad-object-" + uuid.New().String()

	ctx := context.Background()

	// Seed a Teams integration via rawPool (superuser)
	_, err := rawPool.Exec(ctx, `
		INSERT INTO chat_integrations (id, tenant_id, provider, external_tenant_id, state, installed_by)
		VALUES ($1, $2, 'teams', $3, 'active', $4)`,
		integrationID, tenantID, "entra-"+uuid.New().String(), uuid.New())
	require.NoError(t, err)

	// Seed a user link with external_user_id = externalUserID
	_, err = rawPool.Exec(ctx, `
		INSERT INTO chat_user_links (id, tenant_id, user_id, integration_id, external_user_id, status)
		VALUES ($1, $2, $3, $4, $5, 'matched')`,
		uuid.New(), tenantID, userID, integrationID, externalUserID)
	require.NoError(t, err)

	// Build the Teams conversation reference
	convRef, _ := json.Marshal(map[string]any{
		"activityId": "act-123",
		"channelId":  "msteams",
		"serviceUrl": "https://smba.trafficmanager.net/apac/",
		"bot":        map[string]any{"id": "28:bot-id", "name": "Bot"},
		"user":       map[string]any{"id": "29:user-id", "name": "Test User", "aadObjectId": externalUserID},
		"conversation": map[string]any{
			"id":               "conv-id-123",
			"isGroup":          false,
			"conversationType": "personal",
			"tenantId":         "entra-tenant-id",
		},
	})

	// Call storeConversationRef directly (white-box access)
	h := &TeamsCallbackHandler{
		pool:     appPool,
		chatRepo: &repo.ChatRepo{},
	}

	// Use the entraTeamID from the integration's external_tenant_id
	var entraTeamID string
	_ = rawPool.QueryRow(ctx, `SELECT external_tenant_id FROM chat_integrations WHERE id = $1`, integrationID).Scan(&entraTeamID)

	// Set GUC context for RLS (use the tenant GUC that covers our integration)
	gucCtx := pgcommon.WithGUCSet(ctx, pgcomdomain.GUCSet{TenantID: tenantID.String()})

	err = h.storeConversationRef(gucCtx, entraTeamID, externalUserID, convRef)
	assert.NoError(t, err, "storeConversationRef must succeed with real integration + user link")

	// Verify conversation_ref was stored
	var storedRef []byte
	_ = rawPool.QueryRow(ctx, `SELECT conversation_ref FROM chat_user_links WHERE integration_id=$1 AND external_user_id=$2`,
		integrationID, externalUserID).Scan(&storedRef)
	assert.NotNil(t, storedRef, "conversation_ref must be stored in chat_user_links")
}
