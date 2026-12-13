# Builds the lab controller and the Go lab Worker (one binary, two modes).
FROM golang:1.26-alpine AS build
WORKDIR /src
COPY go.mod go.sum ./
RUN go mod download
COPY *.go ./
COPY ui ./ui
RUN CGO_ENABLED=0 go build -mod=readonly -trimpath -ldflags="-s -w" -o /out/lab .

FROM alpine:3.21
# apk upgrade: the base tag is rebuilt on Alpine's schedule, not on every
# security release, so a fresh pull can still carry a fixed-upstream CVE
# (measured 2026-12-13: busybox 1.37.0-r14, CVE-2026-140044, in a current
# alpine:3.21). Trivy in CI fails the build on what this leaves behind.
RUN apk upgrade --no-cache && apk add --no-cache ca-certificates && adduser -D -u 10001 app
COPY --from=build /out/lab /usr/local/bin/lab
# Numeric, not the name: Kubernetes runAsNonRoot can only verify a numeric
# USER, and refuses to start a pod whose image names one (hadolint DL3066).
USER 10001
# 8095 = UI + API (controller), 9464 = SDK Prometheus metrics (worker)
EXPOSE 8095 9464
ENTRYPOINT ["/usr/local/bin/lab"]
