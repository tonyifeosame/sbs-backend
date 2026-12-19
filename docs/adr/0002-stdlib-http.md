# ADR 0002: Standard-library HTTP server

- **Status:** Proposed; implements the W3-D4 recommendation. **[OPEN W3-D4]**, TECH approval.
- **Date:** 2026-12-19

## Context

The legacy backend used Gin. Go 1.22+ `net/http.ServeMux` supports method and
path patterns, and oapi-codegen can target it directly (`std-http-server`).

## Decision

- Routing: `net/http.ServeMux`, populated by the generated strict server
  (`internal/platform/httpapi/gen`), mounted under `/api/v1`.
- Middleware is plain `func(http.Handler) http.Handler`, applied in this order
  (outermost first):
  1. OpenTelemetry (`otelhttp`);
  2. request id;
  3. panic recovery;
  4. access log (path only, never the query string). It logs from a deferred
     function, so a panicking request is still logged (status 500,
     `panic=true`); it then re-raises the panic for the recovery middleware;
  5. security headers;
  6. problem+json fallback;
  7. CORS allowlist;
  8. body limit;
  9. rate limit.
- Errors are RFC 9457 `application/problem+json` with type URIs
  `urn:sbs:problem:<slug>` and a `request_id` member. The fallback converts the
  mux's plain-text 404/405 replies into problems.
- Rate limiting:
  - keyed by a hash of the client IP;
  - in-process token bucket by default;
  - with Redis, a shared fixed window, falling back to in-process when Redis fails (v3 A7);
  - health probes are exempt.
- Readiness (`/readyz`) is public and exempt from rate limiting, so its result
  is cached: `health.Cache` computes it at most once every 5 seconds
  (`health.DefaultCacheTTL`) and concurrent requests share one in-flight run.
  However many requests arrive, the database, Redis and the object store see
  at most one probe per 5 seconds. Failures are cached too. The response only
  carries `ok`, `degraded`, `fail` or `not_configured` per dependency; error
  details go to the log.
- Readiness semantics (Rd 0): only the database is required. Redis or the
  object store failing makes their check `degraded`, and `/readyz` stays 200;
  the rate limiter falls back to its in-process store.

## Consequences

- No router dependency. If W3-D4 chooses chi instead, only the oapi-codegen
  target (`chi-server`) and `httpapi.Routes` change; middleware stays as is.
