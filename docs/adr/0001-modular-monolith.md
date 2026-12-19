# ADR 0001: Modular monolith, two binaries

- **Status:** Accepted (WS-02 v3 §2, A2)
- **Date:** 2026-12-19

## Context

SureBetSlips is built by a very small team. v3 requires one Go codebase that
produces an API server and a background worker sharing one PostgreSQL database,
with no microservices.

## Decision

- One Go module, `github.com/tonyifeosame/sbs-backend`.
- Binaries: `cmd/api`, `cmd/worker` and `cmd/migrate` (migrations and guard).
- Shared infrastructure lives in `internal/platform/*`. Product modules arrive
  from Rd 1 as `internal/<module>` (identity, media, social, …) and own one
  PostgreSQL schema each.
- Boundaries are enforced mechanically:
  - `.golangci.yml` depguard (lax mode): platform code never imports any
    `internal/<module>`, and no library imports `cmd/`;
  - `tools/modboundary` (`go tool task guards`): a module imports another
    module only through its root package (`api.go`), never its sub-packages
    (repository, handler, generated code), v3 §14.1 rule 3; it also repeats
    the platform rule, so the guards need no linter;
  - `tools/phasegate`: in Rd 0 no `internal/<module>` directory may exist.

## Consequences

- One deployable image (`deploy/docker/Dockerfile`) contains all three binaries.
- Module boundaries must be guarded by lint, not by process isolation. The
  rules are generic: adding a module needs no new lint entry.
