#!/bin/bash
# Creates databases and roles for dependency services on first postgres startup.
# Runs after init-db.sql (20-prefix ensures this runs second).
set -e

# ── audit_log ─────────────────────────────────────────────────────────────────
# iam-audit-log creates its own roles (audit_app, audit_migrator) via migration
# 000003_roles.up.sql when RUN_MIGRATIONS=true. Only the database is needed here.
if ! psql -U "$POSTGRES_USER" -lqt | cut -d\| -f1 | grep -qw "audit_log"; then
  createdb -U "$POSTGRES_USER" audit_log
  echo "Created database: audit_log"
fi

# ── user_profile ──────────────────────────────────────────────────────────────
# iam-user-profile's checkPoolRoles panics if connected as a superuser (BYPASSRLS).
# Roles must exist before the service starts — mirrors iam-user-profile/scripts/init-db.sql.
if ! psql -U "$POSTGRES_USER" -lqt | cut -d\| -f1 | grep -qw "user_profile"; then
  createdb -U "$POSTGRES_USER" user_profile
  echo "Created database: user_profile"
fi

psql -U "$POSTGRES_USER" -d user_profile <<'SQL'

-- Migrator: owns schema + migrations, BYPASSRLS for cross-tenant sweeps.
DO $$ BEGIN
  IF NOT EXISTS (SELECT FROM pg_roles WHERE rolname = 'user_profile_migrator') THEN
    CREATE ROLE user_profile_migrator LOGIN PASSWORD 'devpassword';
  END IF;
END $$;
ALTER ROLE user_profile_migrator NOSUPERUSER BYPASSRLS CREATEROLE;

-- App: DML only — NOBYPASSRLS so every query is RLS-checked.
-- cmd/server refuses to start if this role can bypass RLS.
DO $$ BEGIN
  IF NOT EXISTS (SELECT FROM pg_roles WHERE rolname = 'user_profile_app') THEN
    CREATE ROLE user_profile_app LOGIN PASSWORD 'devpassword';
  END IF;
END $$;
ALTER ROLE user_profile_app NOSUPERUSER NOBYPASSRLS NOCREATEDB NOCREATEROLE;

-- Extensions
CREATE EXTENSION IF NOT EXISTS citext   WITH SCHEMA public;
CREATE EXTENSION IF NOT EXISTS pgcrypto WITH SCHEMA public;

-- Grants
GRANT CONNECT ON DATABASE user_profile TO user_profile_app, user_profile_migrator;
GRANT ALL PRIVILEGES ON DATABASE user_profile TO user_profile_migrator;
GRANT USAGE, CREATE ON SCHEMA public TO user_profile_migrator;
GRANT USAGE ON SCHEMA public TO user_profile_app;

ALTER DEFAULT PRIVILEGES FOR ROLE user_profile_migrator IN SCHEMA public
  GRANT SELECT, INSERT, UPDATE, DELETE ON TABLES TO user_profile_app;
ALTER DEFAULT PRIVILEGES FOR ROLE user_profile_migrator IN SCHEMA public
  GRANT USAGE, SELECT ON SEQUENCES TO user_profile_app;
ALTER DEFAULT PRIVILEGES FOR ROLE user_profile_migrator IN SCHEMA public
  GRANT EXECUTE ON FUNCTIONS TO user_profile_app;

SQL

echo "user_profile roles and grants applied."
