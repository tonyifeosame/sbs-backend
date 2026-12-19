# ADR 0007: Local environment and task runner

- **Status:** Proposed:
  - **[OPEN W3-D8]**: Docker cluster, option A (PO);
  - **[OPEN W3-D9]**: ports (TECH);
  - **[OPEN W3-D11]**: go-task (TECH).
- **Date:** 2026-12-19

## Decision

### Task runner

go-task, pinned as a `go.mod` tool: `go tool task <name>`, so there is no global
install. `go tool task ci` runs every offline CI check.

### Dependencies

`deploy/local/compose.yaml`, with every port bound to `127.0.0.1`:

| Service | Port |
|---|---|
| API | 8081 |
| Worker health | 8082 |
| Vite | 5173 |
| PostgreSQL 18 | 55432 |
| Redis | 56379 |
| Object store, S3-compatible (optional `objectstore` profile) | 59000 / 59001 |
| Jaeger (optional `tracing` profile) | 16686 / 4317 |

The host PostgreSQL (5432) and httpd (8080) are never touched.

### Database

The compose `postgres` service applies the same reviewed bootstrap as every
other environment (`deploy/local/init/01-roles.sh`). **Starting it is AP-6.**

### Phase 0 status

- The compose file was written.
- PostgreSQL was not started, because AP-6 is not approved.
- The Docker engine failed to start on the development machine (Docker Desktop's
  WSL2 VM did not respond). Redis, the object store and the image build are
  therefore unverified. `docker compose config` (offline) validates the file.

### Images

Every image is pinned to an exact version and digest, verified against its
registry on 2026-12-19; Dependabot (`docker`, `docker-compose`) proposes
updates:

| Image | Pin |
|---|---|
| PostgreSQL | `postgres:18.7-alpine` (what `18-alpine` resolved to) |
| Redis | `redis:8.12.2-alpine` (what `8-alpine` resolved to) |
| Jaeger | `jaegertracing/jaeger:2.11.0` |
| Build | `golang:1.26.12-bookworm` (go.mod's `go` directive) |
| Runtime | `gcr.io/distroless/static-debian12:nonroot` |

The object store has **no default image**. The previous default,
`minio/minio:latest`, is no longer on Docker Hub (its repository returned 404 on
2026-12-19), and the architecture is provider-neutral. The `objectstore`
profile runs only after `SBS_LOCAL_OBJECTSTORE_IMAGE` and
`SBS_LOCAL_OBJECTSTORE_MC_IMAGE` are set to a chosen, verified, digest-pinned
image. Until then, `dev:up` starts Redis only.
