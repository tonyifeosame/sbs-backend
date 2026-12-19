# Runbook: local development

## Prerequisites

| Tool | Version | Notes |
|---|---|---|
| Go | **go1.26.12** (the `go` directive in `go.mod`; earlier patch releases have standard-library vulnerabilities) | `go 1.26.12` minimum |
| gcc | any (msys64 ucrt64 on Windows) | only for `go test -race` and for building sqlc (cgo) |
| Docker Desktop | 29+ | Redis, the optional object store and (after AP-6) PostgreSQL |
| golangci-lint | v2.7.2 | `go install github.com/golangci/golangci-lint/v2/cmd/golangci-lint@v2.7.2`. Build it from source like this (CI's action uses `install-mode: goinstall`): the prebuilt v2.7.2 release is built with go1.25.4 and refuses this go1.26 module |
| govulncheck | v1.11.0 | `go install golang.org/x/vuln/cmd/govulncheck@v1.11.0` |

Everything else is pinned in `go.mod` and runs with `go tool …`:
- oapi-codegen v2.9.0;
- sqlc v1.31.1;
- go-task v3.55.0;
- vacuum v0.43.2.

## Everyday commands

```sh
go tool task --list
go tool task ci              # fmt, vet, gen:check, openapi:lint, guards, test, build
go tool task gen             # after editing api/openapi.yaml or queries/*.sql
go tool task run:api         # http://127.0.0.1:8081/api/v1/healthz
go tool task lint            # golangci-lint
go tool task test:race
go tool task test:integration   # -tags integration; database tests skip without a test database
```

Without a database, the API still starts:
- `/api/v1/healthz` returns 200;
- `/api/v1/readyz` returns 503 with `database: not_configured`.

The worker and `migrate guard|status|up` need the database: see
[database-bootstrap.md](database-bootstrap.md) (AP-6).

## Configuration

All configuration is environment variables with the `SBS_` prefix. With
`SBS_ENV=local` a `.env` file is also read (copy `.env.example`). It never
overrides variables that are already set. Secrets are never logged.

| Variable | Default | Notes |
|---|---|---|
| `SBS_ENV` | **required** | `local`, `ci`, `staging`, `production` |
| `SBS_LOG_LEVEL` / `SBS_LOG_FORMAT` | `info` / `json` (`text` when `SBS_ENV=local`) | `debug…error` / `json`, `text` |
| `SBS_HTTP_ADDR` | `127.0.0.1:8081` | |
| `SBS_HTTP_BODY_LIMIT_BYTES` | 1 MiB | larger bodies get 413 |
| `SBS_HTTP_SHUTDOWN_TIMEOUT` | `20s` | graceful drain |
| `SBS_HTTP_TRUST_PROXY_HEADERS` | `false` | use X-Forwarded-For (right-most) only behind a trusted proxy |
| `SBS_WORKER_HEALTH_ADDR` | `127.0.0.1:8082` | |
| `SBS_WORKER_MAX_WORKERS` / `SBS_WORKER_HEARTBEAT_INTERVAL` | `10` / `1m` | |
| `SBS_DATABASE_URL` | unset | runtime DSN, role `sbs_app`; required when deployed |
| `SBS_DATABASE_NAME` / `SBS_DATABASE_ROLE` | `surebetslips` / `sbs_app` | guard expectations |
| `SBS_DATABASE_MARKER` | unset | `sbs-marker:<uuid>` from the bootstrap; required with a DSN |
| `SBS_DB_MAX_CONNS` | `10` | 1–200 |
| `SBS_MIGRATE_DATABASE_URL` / `SBS_MIGRATE_DATABASE_ROLE` | unset / `sbs_migrator` | `cmd/migrate` only |
| `SBS_REDIS_URL` | unset | optional; `rediss://` required when deployed |
| `SBS_OBJECTSTORE_ENDPOINT`, `_REGION`, `_BUCKET`, `_ACCESS_KEY_ID`, `_SECRET_ACCESS_KEY`, `_USE_PATH_STYLE` | unset | optional S3-compatible store (vendor open, U-10) |
| `SBS_OTEL_EXPORTER_OTLP_ENDPOINT` / `_INSECURE` | unset / `false` | `host:port` OTLP gRPC; unset = no export |
| `SBS_CORS_ALLOWED_ORIGINS` | empty (deny all) | comma-separated exact origins |
| `SBS_RATE_LIMIT_ENABLED` / `_RPM` / `_BURST` | `true` / `120` / `30` | health probes are exempt |

The authoritative defaults are in `internal/platform/config/config.go`.

## Local dependencies (Docker)

```sh
cp deploy/local/.env.example deploy/local/.env   # set every value
go tool task dev:up                             # Redis only; NOT PostgreSQL
go tool task dev:down
```

The object store is opt-in (`--profile objectstore`) and has no default image:
set `SBS_LOCAL_OBJECTSTORE_IMAGE` and `SBS_LOCAL_OBJECTSTORE_MC_IMAGE` in
`deploy/local/.env` to a chosen, digest-pinned S3-compatible image first
(ADR 0007).

## Integration tests

`go tool task test:integration` runs `go test -tags integration ./...`. Each
test needs its own variables and skips, saying why, when they are unset.

Adapters:
- `SBS_TEST_REDIS_URL`;
- `SBS_TEST_S3_ENDPOINT`, `SBS_TEST_S3_BUCKET`, `SBS_TEST_S3_ACCESS_KEY`, `SBS_TEST_S3_SECRET_KEY`.

Database (guard, roles, extensions, readiness probe, River heartbeat and
graceful stop). They need a **disposable** cluster bootstrapped and migrated as
in [database-bootstrap.md](database-bootstrap.md) (AP-6 locally; CI uses its
own throwaway container):
- `SBS_TEST_DATABASE_URL` (`sbs_app`), `SBS_TEST_DATABASE_MARKER`;
- optional: `SBS_TEST_MIGRATE_DATABASE_URL`, `SBS_TEST_READONLY_DATABASE_URL`,
  `SBS_TEST_SUPERUSER_URL` (only for the guard's superuser-rejection test),
  `SBS_TEST_DATABASE_NAME` (default `surebetslips`);
- `SBS_TEST_REQUIRE_DB=1` turns every skip into a failure (CI sets it).

The harness (`internal/platform/db/dbtest`) refuses, before running anything:
- a URL whose single host is not loopback (`?host=` overrides, service files
  and multi-host URLs are refused too);
- a database that fails the wrong-database guard for the expected role, which
  includes the marker check.

The tests change nothing: privilege checks run in transactions that are
always rolled back, and assert that PostgreSQL refuses the statement.

Tracing: `docker compose -f deploy/local/compose.yaml --profile tracing up -d jaeger`,
then set `SBS_OTEL_EXPORTER_OTLP_ENDPOINT=127.0.0.1:4317` and
`SBS_OTEL_EXPORTER_OTLP_INSECURE=true`. The UI is at `http://127.0.0.1:16686`.

## Container image

```sh
go tool task docker:build      # api, worker and migrate in one distroless, non-root image
```
