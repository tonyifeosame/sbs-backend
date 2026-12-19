# Legacy backend archive (2025-11) — reference only

> **WARNING: never execute anything in this folder.**
> `schema.legacy-DO-NOT-RUN.sql.txt` begins with `DROP SCHEMA IF EXISTS public CASCADE;`.
> Running it against any database destroys that database's `public` schema.
> It must never be piped to `psql`, copied into a migration or renamed back to `.sql`.

These files are the pre-rebuild backend, archived by WS-03 Phase 0 task 0.2.
They are renamed to `.txt` so that `go build ./...`, SQL tooling and editors do
not treat them as live code.

| File | Original path | What it was |
|---|---|---|
| `main.go.txt` | `main.go` | Gin API (`/register`, `/login`, `/leaderboard`, `/profile`, `/betslip`, comments) using `lib/pq` and `dgrijalva/jwt-go` |
| `prototype-main.go.txt` | `backend/main.go` | Earlier prototype entry point |
| `schema.legacy-DO-NOT-RUN.sql.txt` | `schema.sql` | Legacy schema. **Destructive.** Superseded by `migrations/` |

`test.go` (an empty placeholder) was deleted. Every original file remains in
git history and at the tag `legacy-baseline-2025` (commit `3c1b912`).

Ideas worth keeping are listed in the architecture specification v3 §20
(bcrypt usage, parameterised SQL style, JWT algorithm pinning, the
leaderboard human/AI split). The code itself is not reused.
