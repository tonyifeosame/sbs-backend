# ADR 0004: pgx v5, sqlc and goose

- **Status:** Accepted in principle (v3 A5 pgx+sqlc, A10 goose). The details
  below are proposed in WS-03 Readiness §8.
- **Date:** 2026-12-19

## Decision

### Driver

- pgx v5 `pgxpool`, traced with otelpgx. Query parameters are never recorded in spans.

### Queries

- sqlc (pinned go tool, `sqlc.yaml`) generates typed Go code in
  `internal/platform/db/dbgen` from `internal/platform/db/queries/*.sql`.
- The schema sources are:
  - `migrations/`;
  - `internal/platform/db/schema/` (sqlc-only descriptions of tool-owned tables, such as goose's).

### Migrations

- goose v3 library, embedded in `cmd/migrate`, with
  `goose.WithTableName("sbs_meta.goose_db_version")`.
- The goose CLI is **not** a tool dependency: it pulls in about 40 database
  drivers, and `cmd/migrate` covers status, up and down-one.

### Wrong-database guard (Readiness §8.5)

Every binary runs the guard before any other statement. It requires:
- the database name `SBS_DATABASE_NAME`;
- the role expected for that binary;
- a role that is not a superuser;
- the database comment equal to `SBS_DATABASE_MARKER` (`sbs-marker:<uuid>`).

Any failure, including a connection error, stops the binary.

### Readiness

The database must answer and be migrated to at least the latest migration
embedded in the binary.

## Consequences

Each future module adds its own `queries/` directory; generated code stays
under the owning package.
