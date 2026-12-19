# ADR 0005: River job queue

- **Status:** Accepted (v3 A6).
- **Date:** 2026-12-19

## Decision

- River v0.51.3 with riverpgxv5. Tables live in schema `river`, which migration
  00001 creates. `rivermigrate` (schema `river`) runs after goose in
  `cmd/migrate up`.
- `cmd/worker`:
  - works jobs;
  - Phase 0 registers only `platform.heartbeat`, a periodic job that runs on
    start and is unique per interval (`SBS_WORKER_HEARTBEAT_INTERVAL`);
  - serves `/healthz` and `/readyz` on `SBS_WORKER_HEALTH_ADDR`:
    - `/healthz` (liveness) reports `last_heartbeat_at`, the last heartbeat
      this process ran (null until it runs one);
    - `/readyz` is 200 only if the database answers and some worker completed
      a heartbeat within 3 intervals. It reads River's job table, not process
      memory, because with several workers only one runs each heartbeat. Not
      ready returns 503 with a fixed reason code (`database_unavailable`,
      `heartbeat_missing`, `heartbeat_stale`), never an error message. The
      result is cached for 5 seconds;
  - shutdown (plan Task 0.8): a signal starts River's soft stop
    (`SoftStopTimeout` = `SBS_HTTP_SHUTDOWN_TIMEOUT`): no new jobs are
    fetched, running jobs may finish, and after the timeout their contexts are
    cancelled (hard stop). The process then waits up to 10 seconds more and
    exits with an error if jobs still have not returned.
- `cmd/api` uses an insert-only client. Business code enqueues with
  `jobs.EnqueueTx` inside the same transaction as the state change: this is the
  transactional outbox (v3 §7.3).
- Runtime grants: migration 00001 sets default privileges, so the River tables
  created by `sbs_migrator` are usable by `sbs_app`.

## Consequences

Job kinds are stored data: a kind string never changes once shipped.
