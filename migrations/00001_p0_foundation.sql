-- +goose Up
-- WS-03 Phase 0 (Rd 0) foundation. Creates the extensions, the platform and
-- river schemas, the shared updated_at trigger function and the grants for the
-- runtime roles. It creates NO tables (v3 Rd 0: migration bookkeeping and River
-- tables only). Runs as sbs_migrator, the database owner.
-- SET LOCAL keeps the timeouts scoped to this migration's transaction.
SET LOCAL lock_timeout = '3s';
SET LOCAL statement_timeout = '60s';

CREATE EXTENSION IF NOT EXISTS citext;
CREATE EXTENSION IF NOT EXISTS btree_gist;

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
GRANT USAGE ON SCHEMA platform, river TO sbs_app, sbs_readonly;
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
-- Local only (cmd/migrate refuses down outside SBS_ENV=local).
SET LOCAL lock_timeout = '3s';
DROP FUNCTION IF EXISTS platform.set_updated_at();
