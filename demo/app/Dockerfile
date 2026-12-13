# The builder tag has to keep pace with the Temporal SDK's minimum Go version.
# Dependencies ARE pinned (go.mod + go.sum; `make deps-refresh` moves them on
# purpose), but their minimum Go version still sets this tag's floor — and the
# alpine images set
# GOTOOLCHAIN=local, which means a too-old builder fails outright rather than
# silently downloading a newer toolchain. If the build dies with
# "toolchain upgrade needed", bump this tag; that is the intended fix.
FROM golang:1.26-alpine AS build

WORKDIR /src

RUN apk add --no-cache git

# Dependencies are pinned (go.mod + go.sum). Downloading them in their own
# layer, before the source is copied, means editing a .go file rebuilds in
# seconds instead of re-fetching the whole module graph.
COPY go.mod go.sum ./
RUN go mod download

COPY *.go ./
# -mod=readonly: fail loudly if the source and the pinned graph disagree,
# rather than silently mutating go.mod mid-build.
RUN CGO_ENABLED=0 go build -mod=readonly -trimpath -ldflags="-s -w" -o /out/app .

FROM alpine:3.21

# apk upgrade: the base tag is rebuilt on Alpine's schedule, not on every
# security release, so a fresh pull can still carry a fixed-upstream CVE
# (measured 2026-12-13: busybox 1.37.0-r14, CVE-2026-140044, in a current
# alpine:3.21). Trivy in CI fails the build on what this leaves behind.
RUN apk upgrade --no-cache && \
    apk add --no-cache ca-certificates && \
    adduser -D -u 10001 app

COPY --from=build /out/app /usr/local/bin/app

# Numeric, not the name: Kubernetes runAsNonRoot can only verify a numeric
# USER, and refuses to start a pod whose image names one (hadolint DL3066).
USER 10001

# 8081 = HTTP API (api mode only), 8077 = SDK Prometheus metrics (both modes)
EXPOSE 8081 8077

ENTRYPOINT ["/usr/local/bin/app"]
