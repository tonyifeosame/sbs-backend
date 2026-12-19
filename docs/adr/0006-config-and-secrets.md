# ADR 0006: Configuration and secrets

- **Status:** Proposed. **[OPEN W3-D19]** (stdlib-only parser), TECH approval.
- **Date:** 2026-12-19

## Decision

- Configuration:
  - One typed `config.Config`, parsed from `SBS_*` environment variables by a
    stdlib-only parser (no dependency).
  - Every value is validated, and every error is reported at once.
- `SBS_ENV` is **required**: `local`, `ci`, `staging` or `production`. Missing
  means the binary refuses to start (fail closed). This is stricter than the plan,
  which implied a `local` default.
- `.env`:
  - read **only** when `SBS_ENV=local`;
  - never overrides real environment variables;
  - git-ignored (`.env.example` is the template, with no real values).
- Secrets:
  - use the `config.Secret` type, whose String, GoString, LogValue and
    MarshalText all print `[redacted]`;
  - logs redact sensitive keys and DSN passwords again (`observability/redact.go`).
- Deployed environments (`staging`, `production`) require a database URL, TLS
  Redis (`rediss://`) and an https object-store endpoint.
- Production secrets come from the host's secret manager (vendor open, U-10).
- `godotenv` was removed. Its job is done by a small local-only parser.
