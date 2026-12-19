# Database bootstrap

> **Approval gate.** Running anything in this directory against a PostgreSQL
> server is **AP-6** and needs owner **and** technical approval, recorded
> before execution. Option B on the host cluster additionally needs **AP-7**
> for `pg_hba.conf`. Nothing here was executed in Phase 0.

| File | Purpose | Connects to PostgreSQL? |
|---|---|---|
| `bootstrap.sql` | Creates roles `sbs_migrator`, `sbs_app` and `sbs_readonly` (runtime roles: `search_path = extensions`, see ADR 0004); the `surebetslips` database (ICU `und`, **[OPEN W3-D20]**); the database marker; `sbs_meta` | yes: run by an operator as superuser, under AP-6 (and by CI on its throwaway container) |
| `check.sh`, `check.ps1` | **Static review** of `bootstrap.sql` (Readiness §8.7 step 1). Rejects other database names, non-SBS roles, DROP, ALTER SYSTEM, superuser grants, `pg_hba`, `pg_reload_conf` and passwords in the file | **no** (reads the file only) |

The procedure, with snapshots before and after, is in
[`docs/runbooks/database-bootstrap.md`](../../../docs/runbooks/database-bootstrap.md).
