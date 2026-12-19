# SureBetSlips backend

SureBetSlips (SBS) is a sports-prediction social network combined with a tipster
marketplace, for Nigerian football fans. This repository holds the Go backend: a
modular monolith with an API server, a background worker and a migration
command, all backed by PostgreSQL 18 (architecture: WS-02 v3).

## Status: WS-03 Phase 0 (Rd 0, foundations)

Phase 0 builds the foundations only. It has **no product features and no
product tables**. What exists:

| Area | What exists | Plan task |
|---|---|---|
| Module and tooling | Go module, pinned `go tool` generators and the go-task runner | 0.3, 0.5 |
| Configuration | Typed configuration, fail-closed `SBS_ENV`, redacted secrets | 0.4 |
| API | `cmd/api`, `/api/v1/healthz` and `/api/v1/readyz`, RFC 9457 problems, middleware chain | 0.6 |
| OpenAPI | `api/openapi.yaml` (3.1) → generated strict server; lint and drift checks | 0.7 |
| Worker | `cmd/worker` with River and a heartbeat job | 0.8 |
| Migrations | `cmd/migrate`: offline validation, guard, goose and River migrations; phase gate; SQL guard; reviewed bootstrap files | 0.9 |
| Database access | pgx, sqlc, wrong-database guard, readiness; Redis and S3 adapters | 0.10 |
| Local environment | Docker Compose files and container image | 0.12 |
| Observability | Logging, tracing and error-reporting foundations | 0.14 |
| CI | Backend workflow (written; not active until pushed): checks and lint, a PostgreSQL 18 `migrations` job (up, status, down-one, up; guard, role and River integration tests; API and worker readiness), Windows build, secret scan, image build | 0.15 |

**Waiting for approval:**
- **AP-6, database bootstrap.** Until it is approved, nothing has run against
  any PostgreSQL server, so the worker, `migrate up` and a green `/readyz`
  cannot be demonstrated locally.
- **AP-3, push.** CI runs only after the branch is pushed. The `migrations`
  job uses its own throwaway PostgreSQL container on the CI runner, never a
  local or project database. Running Actions is AP-8.

## Quick start (no database needed)

```sh
go tool task ci                         # every offline check
cp .env.example .env                    # SBS_ENV=local
go tool task run:api
curl -i http://127.0.0.1:8081/api/v1/healthz   # 200
curl -i http://127.0.0.1:8081/api/v1/readyz    # 503: database not_configured
```

Getting `/readyz` green needs the database. Follow
[docs/runbooks/database-bootstrap.md](docs/runbooks/database-bootstrap.md),
under AP-6. Tools, configuration and Docker are described in
[docs/runbooks/local-development.md](docs/runbooks/local-development.md).

## Layout

```
api/                     OpenAPI 3.1 source of truth, generator and lint config
cmd/api, cmd/worker      binaries
cmd/migrate              validate | guard | status | up | down-one (local/ci, loopback only)
internal/platform/       shared infrastructure (config, httpserver, httpapi, db,
                         jobs, observability, problem, ratelimit, health, ...)
migrations/              goose SQL migrations (embedded); NNNNN_p<phase>_<name>.sql
tools/phasegate          fails CI beyond the approved phase
tools/sqlguard           fails CI on forbidden SQL anywhere in the repository
tools/modboundary        fails CI on imports across module boundaries
deploy/db/bootstrap      reviewed database bootstrap (AP-6) and its static checks
deploy/local             Docker Compose for local dependencies (127.0.0.1 only)
deploy/docker            container image
docs/adr                 architecture decision records 0001-0008
docs/runbooks            local development and database bootstrap
docs/legacy/2025-11      archived prototype, as non-executable text (never run)
```

## Safety rules

- **Never** run `docs/legacy/2025-11/schema.legacy-DO-NOT-RUN.sql.txt`. It
  contains destructive statements and is kept as evidence only.
- Every binary checks the database identity (the wrong-database guard) before
  doing anything. Every port binds to `127.0.0.1` by default.
- Migrations are validated offline (`go tool task guards`). Rd 0 allows no tables.
- Database integration tests (`-tags integration`) refuse any database that
  is not on loopback and does not carry the test marker; without one they skip,
  and CI sets `SBS_TEST_REQUIRE_DB=1` so they fail instead.

## History

- `legacy-baseline-2025`: local tag on commit `3c1b912`, the state of `main`
  before the WS-03 Phase 0 rebuild. Phase 0 work happens on the branch
  `ws03/phase0-foundations`.
- WS-03 Phase 0 decisions and their approval status:
  [docs/adr/README.md](docs/adr/README.md).
