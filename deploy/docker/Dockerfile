# syntax=docker/dockerfile:1
# One image, three binaries (api, worker, migrate). Distroless, non-root.
# Build from the repository root:
#   docker build -f deploy/docker/Dockerfile --build-arg VERSION=dev -t sbs-backend:dev .
# Base images are pinned to a digest (verified 2026-12-19; Dependabot's docker
# ecosystem proposes updates). The Go version must match go.mod's toolchain.
FROM golang:1.26.12-bookworm@sha256:d82c8c8dab5c865232fec0667bc1d1e7796800739ec1cac0c9ba88dd744adeb0 AS build
WORKDIR /src
ENV CGO_ENABLED=0 GOFLAGS=-trimpath GOTOOLCHAIN=local
COPY go.mod go.sum ./
RUN --mount=type=cache,target=/go/pkg/mod go mod download
COPY . .
ARG VERSION=dev
ARG COMMIT=unknown
RUN --mount=type=cache,target=/go/pkg/mod --mount=type=cache,target=/root/.cache/go-build \
    for cmd in api worker migrate; do \
      go build -ldflags "-s -w -X github.com/tonyifeosame/sbs-backend/internal/platform/buildinfo.Version=${VERSION} -X github.com/tonyifeosame/sbs-backend/internal/platform/buildinfo.Commit=${COMMIT}" \
        -o /out/$cmd ./cmd/$cmd || exit 1; \
    done

FROM gcr.io/distroless/static-debian12:nonroot@sha256:afa5c872c891853ca7fcf1f12c3edb23f7eeef36189728842dd51042ff57f7ab
COPY --from=build /out/ /usr/local/bin/
USER nonroot:nonroot
ENV SBS_HTTP_ADDR=0.0.0.0:8081
EXPOSE 8081
ENTRYPOINT ["/usr/local/bin/api"]
