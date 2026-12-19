-- SureBetSlips database bootstrap (Readiness §8.3; plan Task 0.9).
--
-- APPROVAL GATE: running this script is AP-6 and needs BOTH owner and
-- technical approval, recorded before it runs (option B on the host cluster
-- additionally needs AP-7 for pg_hba.conf; this script never edits it).
-- Follow docs/runbooks/database-bootstrap.md: pre-flight snapshot first,
-- post-flight snapshot and diff afterwards.
--
-- Static review before running: deploy/db/bootstrap/check.ps1 (or check.sh).
--
-- Run as a PostgreSQL superuser, never through cmd/migrate:
--   psql -X -v ON_ERROR_STOP=1 -v marker=sbs-marker:<new uuid> -f bootstrap.sql
--
-- No role secrets are set here: set them interactively afterwards with psql's
-- backslash-password command (Readiness §8.3). Until then the roles cannot log in.
--
-- Names only: database surebetslips, roles sbs_migrator, sbs_app, sbs_readonly,
-- schemas public and sbs_meta inside surebetslips. It refuses to run if the
-- database or any of the roles already exists.
\set ON_ERROR_STOP on

-- 1. The marker (stored as SBS_DATABASE_MARKER, checked by every binary).
\if :{?marker}
\else
  \echo 'bootstrap: -v marker=sbs-marker:<uuid> is required'
  SELECT 1/0 AS missing_marker;
\endif
SELECT (:'marker' ~ '^sbs-marker:[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}$') AS marker_ok \gset
\if :marker_ok
\else
  \echo 'bootstrap: marker must be sbs-marker:<lower-case uuid>'
  SELECT 1/0 AS bad_marker;
\endif

-- 2. Refuse if anything already exists (we cannot prove SBS created it).
SELECT EXISTS (SELECT 1 FROM pg_database WHERE datname = 'surebetslips') AS db_exists \gset
\if :db_exists
  \echo 'bootstrap: database surebetslips already exists; refusing to continue'
  SELECT 1/0 AS database_exists;
\endif
SELECT EXISTS (SELECT 1 FROM pg_roles WHERE rolname IN ('sbs_migrator', 'sbs_app', 'sbs_readonly')) AS roles_exist \gset
\if :roles_exist
  \echo 'bootstrap: an sbs_* role already exists; refusing to continue'
  SELECT 1/0 AS roles_exist;
\endif

-- 3. Roles (Readiness §8.3 table). None is a superuser or can create roles or
-- databases. Secrets are set interactively after this script.
CREATE ROLE sbs_migrator LOGIN NOSUPERUSER NOCREATEDB NOCREATEROLE NOREPLICATION NOBYPASSRLS CONNECTION LIMIT 3;
CREATE ROLE sbs_app      LOGIN NOSUPERUSER NOCREATEDB NOCREATEROLE NOREPLICATION NOBYPASSRLS CONNECTION LIMIT 40;
CREATE ROLE sbs_readonly LOGIN NOSUPERUSER NOCREATEDB NOCREATEROLE NOREPLICATION NOBYPASSRLS CONNECTION LIMIT 5;
ALTER ROLE sbs_app SET statement_timeout = '5s';
ALTER ROLE sbs_app SET lock_timeout = '2s';
ALTER ROLE sbs_app SET idle_in_transaction_session_timeout = '30s';
-- search_path: only the extensions schema (created by migration 00001, owned
-- by sbs_migrator, no CREATE for anyone else). All SBS SQL is
-- schema-qualified; this exists so citext and btree_gist operators resolve.
ALTER ROLE sbs_app SET search_path = extensions;
ALTER ROLE sbs_readonly SET default_transaction_read_only = on;
ALTER ROLE sbs_readonly SET search_path = extensions;

-- 4. The database. Collation ICU 'und' is the proposed value [OPEN W3-D20].
CREATE DATABASE surebetslips OWNER sbs_migrator TEMPLATE template0 ENCODING 'UTF8' LOCALE_PROVIDER icu ICU_LOCALE 'und';
COMMENT ON DATABASE surebetslips IS :'marker';
REVOKE CONNECT, TEMPORARY ON DATABASE surebetslips FROM PUBLIC;
GRANT CONNECT ON DATABASE surebetslips TO sbs_migrator, sbs_app, sbs_readonly;

-- 5. Inside the new database, as superuser.
\connect surebetslips
REVOKE ALL ON SCHEMA public FROM PUBLIC;
ALTER SCHEMA public OWNER TO sbs_migrator;
CREATE SCHEMA sbs_meta AUTHORIZATION sbs_migrator;

-- 6. Extensions: citext and btree_gist are trusted (PostgreSQL 13+), so
-- sbs_migrator, as database owner, creates them in migration 00001, in schema
-- extensions. Module schemas are created by migrations, phase by phase, never
-- here.

\echo 'bootstrap: done. Next: set each sbs_* role secret interactively, then the post-flight snapshot and diff.'
