-- Local dev bootstrap for the notification database.
--
-- Creates the two DB roles the LLD defines (§4.1, RLS-1):
--   notification_api        — the runtime app role. RLS enforced (NOBYPASSRLS).
--                             All application queries run as this role; the
--                             rls_check_tenant() trigger denies any row whose
--                             tenant_id does not match app.tenant_id.
--   notification_migrator   — the schema-owner / migration role. BYPASSRLS.
--                             notification-common's migrate binary connects
--                             directly to Postgres (not PgBouncer) using this
--                             role. Never used by the running application.
--
-- Runs as the compose superuser (POSTGRES_USER=postgres). Neither role is
-- a superuser: a superuser bypasses RLS and would never exercise the tenant
-- isolation policies in tests.
--
-- Mount in docker-compose.yml as a volume to
-- /docker-entrypoint-initdb.d/init-db.sql so it runs automatically on the
-- first container start. Re-running is safe (IF NOT EXISTS guards).

DO $$
BEGIN
  -- App role: connects via PgBouncer in production; directly in local dev.
  -- NOBYPASSRLS ensures tenant_isolation policies are always enforced.
  IF NOT EXISTS (SELECT 1 FROM pg_roles WHERE rolname = 'notification_api') THEN
    CREATE ROLE notification_api
      LOGIN
      PASSWORD 'devpassword'
      NOSUPERUSER
      NOBYPASSRLS;
  END IF;

  -- Migrator role: runs notification-common's /notification-migrate binary.
  -- BYPASSRLS so it can seed rows across tenants in migration scripts.
  IF NOT EXISTS (SELECT 1 FROM pg_roles WHERE rolname = 'notification_migrator') THEN
    CREATE ROLE notification_migrator
      LOGIN
      PASSWORD 'devpassword'
      BYPASSRLS;
    GRANT ALL PRIVILEGES ON DATABASE notification TO notification_migrator;
  END IF;
END
$$;

-- Extensions — declared here so a fresh dev DB has them before migrations run.
-- notification-common migrations re-declare these with CREATE EXTENSION IF NOT EXISTS.
CREATE EXTENSION IF NOT EXISTS pgcrypto;

-- Baseline privileges.
-- notification_api owns nothing at first — notification-common's migrate binary
-- connects as notification_migrator and GRANTs specific privileges inside each
-- migration (SELECT/INSERT/UPDATE/DELETE on the tables it creates, EXECUTE on
-- the SECURITY DEFINER functions).
GRANT CONNECT ON DATABASE notification TO notification_api;
GRANT USAGE ON SCHEMA public TO notification_api;

-- notification_migrator needs CREATE so migrations can create tables, indexes,
-- and SECURITY DEFINER functions in the public schema.
GRANT USAGE, CREATE ON SCHEMA public TO notification_migrator;
