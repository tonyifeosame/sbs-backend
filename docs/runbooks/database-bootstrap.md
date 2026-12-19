# Runbook: database bootstrap

This runbook puts Readiness §8 into practice.

> **Approval gate:** every step that connects to PostgreSQL is **AP-6** (owner +
> technical approval). Option B also needs **AP-7** (`pg_hba.conf` and reload).
> Record both approvals before step 1. **Never** run the archived
> `docs/legacy/2025-11/schema.legacy-DO-NOT-RUN.sql.txt`. Never point any SBS
> tool at an existing project database.

## Choose the cluster (W3-D8, open)

| | Option A: Docker (recommended) | Option B: host `postgresql-x64-18` |
|---|---|---|
| Isolation | Separate cluster: cannot reach host databases | Shares the host cluster; isolation by roles + `pg_hba.conf` |
| Approvals | AP-6 | AP-6 + AP-7 |
| Snapshots | Not needed (no host connection) | Required, before and after |

## Static review (offline; no approval needed)

```sh
sh deploy/db/bootstrap/check.sh        # or: powershell -File deploy/db/bootstrap/check.ps1
```

Both must print `passes the static review`.

## Option A: Docker cluster

1. Copy `deploy/local/.env.example` to `deploy/local/.env`, then:
   - generate a marker, `sbs-marker:<lowercase uuid>`;
   - set every local secret.
2. Start PostgreSQL (**AP-6**):
   `docker compose -f deploy/local/compose.yaml --env-file deploy/local/.env up -d postgres`.
   On the first start, `deploy/local/init/01-roles.sh`:
   - runs `bootstrap.sql`;
   - sets the disposable local role secrets.
3. Put the marker and the DSNs in the backend `.env` (see `.env.example`):
   - `SBS_DATABASE_URL` as `sbs_app`;
   - `SBS_MIGRATE_DATABASE_URL` as `sbs_migrator`;
   - `SBS_DATABASE_MARKER`.
4. Check the target, then migrate:
   ```sh
   go tool task migrate -- guard     # prints database, role and host; exits non-zero on mismatch
   go tool task migrate:up           # goose, then River
   go tool task migrate -- status
   ```
5. Start `go tool task run:api` and `run:worker`. `/api/v1/readyz` must report
   `database: ok`; the worker's `/readyz` turns 200 once a heartbeat completes.
6. Optional: run the database integration tests against this disposable
   cluster ([local-development.md](local-development.md#integration-tests)).

CI does the same on every run, on a throwaway `postgres:18` service container
(`.github/workflows/backend-ci.yml`, job `migrations`): static review,
bootstrap through `01-roles.sh` with secrets and a marker generated for that
run, then `migrate up`, `status`, `down-one`, `up`, the integration tests and
both readiness endpoints.

## Option B: host cluster (only if W3-D8 chooses it)

1. **Pre-flight snapshot (read-only).**
   - Run as superuser and save to `C:\sbs\db-snapshots\<timestamp>-before.txt`
     (outside both repositories):
     ```sql
     SELECT oid, datname, pg_get_userbyid(datdba), datacl FROM pg_database ORDER BY oid;
     SELECT rolname, rolsuper, rolcreatedb, rolcreaterole FROM pg_roles ORDER BY rolname;
     ```
   - The owner confirms that the existing databases have current backups.
2. Run the bootstrap (**AP-6**):
   ```sh
   psql -X -v ON_ERROR_STOP=1 -v marker=sbs-marker:<uuid> -f deploy/db/bootstrap/bootstrap.sql
   ```
   It refuses to run if `surebetslips` or any `sbs_*` role already exists.
3. Set each role's secret interactively: `\password sbs_migrator`, then the same for
   `sbs_app` and `sbs_readonly`. Store them in the secret store, never in a file.
4. **AP-7:** add these lines **above** the existing rules in `pg_hba.conf`, then
   `SELECT pg_reload_conf();`:
   ```
   host surebetslips sbs_migrator,sbs_app,sbs_readonly 127.0.0.1/32 scram-sha-256
   host all          sbs_migrator,sbs_app,sbs_readonly 0.0.0.0/0    reject
   host all          sbs_migrator,sbs_app,sbs_readonly ::/0         reject
   ```
5. **Post-flight snapshot and diff.** Repeat step 1 into `<timestamp>-after.txt`.
   The diff must show:
   - one new database (`surebetslips`);
   - three new `sbs_*` roles;
   - **zero** changes to any pre-existing database row (oid, name, owner, ACL) or role.
   
   Then:
   - Compare `pg_hba.conf` before and after: only the three lines differ.
   - Prove the reject rule: logging in as `sbs_app` to any other database must fail.
6. Continue with step 3 of option A, using port 5432.

## Backups (Readiness §8.6)

- **Option A:** the volume is disposable. Optionally run
  `pg_dump -Fc -d surebetslips` to `C:\sbs\backups\`.
- **Option B:** run `pg_dump -Fc -d surebetslips`, plus
  `pg_dumpall --globals-only`, filtered to `sbs_*` roles.
- Restore into a **new** database name, never over an existing one. Then run
  `migrate guard` and `migrate status`.

## Rolling back the bootstrap

- **Option A:** `docker compose ... down -v` removes the container cluster and
  its volume. Nothing else is affected.
- **Option B:** removal is a separately approved operation. It is not scripted
  here, deliberately.
