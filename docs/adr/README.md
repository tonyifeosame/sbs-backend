# Architecture decision records

Each ADR states its status honestly:

- **Accepted (v3)**: decided in the WS-02 v3 architecture specification.
- **Proposed**: the WS-03 recommendation, implemented provisionally in Phase 0,
  still **[OPEN]** until the named approver records a decision. Changing it later
  must stay cheap; each ADR says what would change.

| ADR | Title | Status |
|---|---|---|
| [0001](0001-modular-monolith.md) | Modular monolith, two binaries | Accepted (v3 A2) |
| [0002](0002-stdlib-http.md) | Standard-library HTTP server | Proposed (W3-D4) |
| [0003](0003-openapi-toolchain.md) | OpenAPI 3.1 toolchain: oapi-codegen | Proposed (W3-D5; spike done) |
| [0004](0004-pgx-sqlc-goose.md) | pgx v5, sqlc and goose | Accepted (v3 A5, A10); details proposed |
| [0005](0005-river-jobs.md) | River job queue | Accepted (v3 A6) |
| [0006](0006-config-and-secrets.md) | Configuration and secrets | Proposed (W3-D19) |
| [0007](0007-local-environment.md) | Local environment and task runner | Proposed (W3-D8, W3-D9, W3-D11) |
| [0008](0008-migration-layout.md) | Migration layout | Proposed (W3-D7) |
