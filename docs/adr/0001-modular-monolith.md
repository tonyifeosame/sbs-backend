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
  - `.golangci.yml` depguard rules: platform code never imports product modules.
  - `tools/phasegate`: in Rd 0 no `internal/<module>` directory may exist.

## Consequences

- One deployable image (`deploy/docker/Dockerfile`) contains all three binaries.
- Module boundaries must be guarded by lint, not by process isolation. The
  depguard rules gain one entry per module when modules are added.
