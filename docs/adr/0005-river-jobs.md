# ADR 0005: River job queue

- **Status:** Accepted (v3 A6).
- **Date:** 2026-12-19

## Decision

- River v0.51.3 with riverpgxv5. Tables live in schema `river`, which migration
  00001 creates. `rivermigrate` (schema `river`) runs after goose in
  `cmd/migrate up`.
- `cmd/worker`:
  - works jobs;
  - Phase 0 registers only `platform.heartbeat`, a periodic job that runs on start;
  - serves `/healthz` and `/readyz` on `SBS_WORKER_HEALTH_ADDR`.
- `cmd/api` uses an insert-only client. Business code enqueues with
  `jobs.EnqueueTx` inside the same transaction as the state change: this is the
  transactional outbox (v3 §7.3).
- Runtime grants: migration 00001 sets default privileges, so the River tables
  created by `sbs_migrator` are usable by `sbs_app`.

## Consequences

Job kinds are stored data: a kind string never changes once shipped.
