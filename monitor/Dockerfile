# Go 1.26: go.mod declares go 1.26.0 (the fixed golang.org/x/net releases need
# it), and an older toolchain fails to build rather than degrading gracefully.
FROM golang:1.26-alpine AS build
WORKDIR /src
COPY go.mod go.sum ./
RUN go mod download
COPY . .
# Same flags as demo/app and demo/lab: -mod=readonly fails if source and the
# pinned module graph disagree instead of rewriting go.mod mid-build;
# -trimpath keeps builder paths out of the binary.
RUN CGO_ENABLED=0 go build -mod=readonly -trimpath -ldflags="-s -w" -o /out/monitor ./cmd/monitor

FROM alpine:3.21
# ca-certificates: without the CA bundle this production-facing service could
# not verify ANY TLS peer, which invites the two bad workarounds — a plaintext
# tunnel or an InsecureSkipVerify patch (SECURITY.md P1). demo/app and demo/lab
# already install it.
# apk upgrade: the base tag is rebuilt on Alpine's schedule, not on every
# security release, so a fresh pull can still carry a fixed-upstream CVE
# (measured 2026-12-13: busybox 1.37.0-r14, CVE-2026-140044, in a current
# alpine:3.21). Trivy in CI fails the build on what this leaves behind.
RUN apk upgrade --no-cache && \
    apk add --no-cache ca-certificates && \
    adduser -D -u 10001 monitor
COPY --from=build /out/monitor /usr/local/bin/monitor
# Numeric, not the name: Kubernetes runAsNonRoot can only verify a numeric
# USER, and refuses to start a pod whose image names one (hadolint DL3066).
USER 10001
EXPOSE 9111
ENTRYPOINT ["/usr/local/bin/monitor"]
