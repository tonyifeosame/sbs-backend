-- +goose Up
-- WS-03 Phase 0 (Rd 0) foundation. Creates the extensions schema and its
-- extensions, the platform and river schemas, the shared updated_at trigger
-- function and the grants for the runtime roles. It creates NO tables (v3 Rd 0: migration bookkeeping and River
-- tables only). Runs as sbs_migrator, the database owner.
-- SET LOCAL keeps the timeouts scoped to this migration's transaction.
SET LOCAL lock_timeout = '3s';
SET LOCAL statement_timeout = '60s';

-- Extensions live in their own schema, never in public (which the bootstrap
-- closes to everyone). Only sbs_migrator, its owner, can create objects there,
-- so it is safe on a search_path: the runtime roles use
-- search_path = extensions (bootstrap), which makes citext's case-insensitive
-- operators resolve. Without that, citext = text comparisons would silently
-- fall back to case-sensitive text equality through citext's implicit cast.
CREATE SCHEMA IF NOT EXISTS extensions;
CREATE EXTENSION IF NOT EXISTS citext WITH SCHEMA extensions;
CREATE EXTENSION IF NOT EXISTS btree_gist WITH SCHEMA extensions;

CREATE SCHEMA IF NOT EXISTS platform;
CREATE SCHEMA IF NOT EXISTS river;

-- +goose StatementBegin
CREATE OR REPLACE FUNCTION platform.set_updated_at() RETURNS trigger
LANGUAGE plpgsql
AS $$
BEGIN
  NEW.updated_at := now();
  RETURN NEW;
END;
$$;
-- +goose StatementEnd

COMMENT ON FUNCTION platform.set_updated_at() IS 'BEFORE UPDATE trigger: sets updated_at to now().';

-- Runtime roles: schema usage now; table privileges through default privileges
-- for objects that sbs_migrator creates later (River tables, phase tables).
GRANT USAGE ON SCHEMA extensions, platform, river TO sbs_app, sbs_readonly;
ALTER DEFAULT PRIVILEGES FOR ROLE sbs_migrator IN SCHEMA river
  GRANT SELECT, INSERT, UPDATE, DELETE ON TABLES TO sbs_app;
ALTER DEFAULT PRIVILEGES FOR ROLE sbs_migrator IN SCHEMA river
  GRANT USAGE, SELECT, UPDATE ON SEQUENCES TO sbs_app;
ALTER DEFAULT PRIVILEGES FOR ROLE sbs_migrator IN SCHEMA river
  GRANT SELECT ON TABLES TO sbs_readonly;

-- Readiness compares the applied migration version with the binary's.
GRANT USAGE ON SCHEMA sbs_meta TO sbs_app, sbs_readonly;
GRANT SELECT ON sbs_meta.goose_db_version TO sbs_app, sbs_readonly;

-- +goose Down
-- Disposable databases only (cmd/migrate refuses down-one outside SBS_ENV=local
-- or ci, and off loopback). Deliberately partial: it drops the function but
-- keeps the schemas, extensions and grants, because River's tables live in
-- schema river and DROP SCHEMA is forbidden in migrations. Re-running Up is
-- safe: every statement above is idempotent (IF NOT EXISTS / OR REPLACE).
SET LOCAL lock_timeout = '3s';
DROP FUNCTION IF EXISTS platform.set_updated_at();
