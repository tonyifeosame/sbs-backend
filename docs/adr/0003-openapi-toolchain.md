# ADR 0003: OpenAPI 3.1 toolchain (spike result)

- **Status:** Proposed. **[OPEN W3-D5]**, TECH approval. The spike (Task 0.7) is
  complete, and its outcome A (lock oapi-codegen) is implemented provisionally.
- **Date:** 2026-12-19

## Context

`api/openapi.yaml` (OpenAPI 3.1) is the source of truth. Risk R1 was that
oapi-codegen's 3.1 support might be incomplete.

## Spike (Task 0.7)

A throwaway spec was generated with oapi-codegen **v2.9.0** and openapi-typescript **7.13.0**:

| 3.1 construct | oapi-codegen v2.9.0 | openapi-typescript 7.13.0 |
|---|---|---|
| `type: [string, "null"]` | pointer field | `string \| null` |
| `oneOf` + `discriminator` | union with `As…`/`From…`/`Discriminator()` | discriminated union |
| `$ref` with sibling keywords | sibling ignored, `$ref` honoured | honoured |
| `examples` (array) | ignored (fine) | ignored |
| `const` | **typed as `any`** | literal type |

The generated Go code compiled. The only gap is `const`.

## Decision

- **Outcome A:** generate the Go strict server, models and embedded spec with
  oapi-codegen v2.9.0, pinned as a `go.mod` tool (`api/oapi-codegen.yaml`).
- **Style rules for the spec:**
  - Never use `const`; use a single-value `enum` (it generates a typed constant).
  - JSON members are `snake_case`, matching the database (`request_id`).
- **Lint:** vacuum (pinned Go tool, `api/vacuum-ruleset.yaml`), recommended
  rules with three justified exceptions:
  - relative server URL;
  - no security on health endpoints;
  - shared responses defined ahead of use.
- **Drift:** `go tool task gen:check` regenerates and runs `git diff --exit-code`.
- **Contract tests:** `handlers_system_test.go` validates real responses against
  the embedded spec (kin-openapi) and validates the spec's examples.
- **Frontend:** generates types with openapi-typescript from a pinned copy (W3-D6).

## Consequences

If W3-D5 chooses another generator, the spec stays and only
`internal/platform/httpapi` changes.
