# ADR 0008: Migration layout

- **Status:** Proposed. **[OPEN W3-D7]**, TECH approval.
- **Date:** 2026-12-19

## Context

v3 §16.9 proposed phase subdirectories (`migrations/p0/…`). goose reads one directory.

## Decision

- One directory, `migrations/`, embedded by `migrations/embed.go`.
- Naming: `NNNNN_p<phase>_<description>.sql`, with five-digit sequential versions.
- `internal/platform/migrationlint` validates every file offline. It is used by
  `cmd/migrate validate`, `tools/phasegate` and the tests. It checks:
  - naming;
  - contiguous versions;
  - the phase gate (`ApprovedPhase` = p0 Rd 0: **no tables**);
  - forbidden statements (DROP SCHEMA/DATABASE, role changes, ALTER SYSTEM,
    REASSIGN/DROP OWNED, COPY … PROGRAM);
  - a lock timeout in every Up section;
  - CONCURRENTLY only with `-- +goose NO TRANSACTION`.
- Migrations use `SET LOCAL lock_timeout`/`statement_timeout`. This deviates
  from Readiness §8.4's `SET`: `SET LOCAL` keeps the timeout inside the
  migration's transaction.
- `tools/sqlguard` applies the forbidden-statement rules to every SQL file in the
  repository. Allowlist: the quarantined legacy schema and the reviewed bootstrap.
- `cmd/migrate down-one` runs only against disposable databases: `SBS_ENV`
  `local` or `ci`, on a loopback host (checked with `db.SingleHost`), after the
  guard. Staging and production are always refused. CI proves up, status,
  down-one and up again on its throwaway cluster (exit criterion X4).
- Down sections may be partial. 00001's Down drops only the function: the
  schemas hold River's tables, and DROP SCHEMA is forbidden. Every Up statement
  is idempotent (`IF NOT EXISTS`, `OR REPLACE`), so up, down-one, up works.
- 00001 was edited in place during the Phase 0 correction pass (extensions moved
  to schema `extensions`). That was allowed only because it had never been
  applied to any database. From the first applied run on, a migration is
  immutable: changes go in a new file.

## Consequences

`ApprovedPhase` advances only with the next phase's approval; the phase gate
then permits tables.
