-- name: DatabaseIdentity :one
-- Facts the wrong-database guard compares with the configuration (v3 §13.6).
SELECT current_database()::text AS database_name,
       current_user::text AS role_name,
       coalesce(shobj_description(d.oid, 'pg_database'), '')::text AS marker,
       coalesce(r.rolsuper, false)::boolean AS is_superuser
FROM pg_catalog.pg_database d
JOIN pg_catalog.pg_roles r ON r.rolname = current_user
WHERE d.datname = current_database();

-- name: MigrationVersion :one
-- Highest applied goose version (readiness compares it with the binary).
SELECT coalesce(max(version_id), 0)::bigint AS version
FROM sbs_meta.goose_db_version
WHERE is_applied;

-- name: Ping :one
SELECT 1::int AS ok;
