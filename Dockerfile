# syntax=docker/dockerfile:1

# The binary is built for the target platform, not the builder's, so a single
# builder stage serves every architecture in the manifest.
FROM --platform=$BUILDPLATFORM golang:1.24 AS builder

WORKDIR /src

# Dependencies first: this layer stays cached until go.mod or go.sum changes.
COPY tower/go.mod tower/go.sum ./
RUN go mod download

# The contents of tower/ land in /src, so the packages sit at ./cmd, ./internal
# and ./files from here on.
COPY tower/ ./
COPY LICENSE ./

ARG TARGETOS TARGETARCH
RUN CGO_ENABLED=0 GOOS=$TARGETOS GOARCH=$TARGETARCH \
    go build -trimpath -ldflags='-s -w' -o /out/tower ./cmd/tower

# Stage the data directory the way it should look on first start, so the
# runtime image needs no shell to prepare it.
RUN mkdir -p /out/data/rules /out/data/rule-cache /out/exportdir \
 && cp files/rules/*.ini  /out/data/rules/ \
 && cp files/rules/*.yaml /out/data/rules/ \
 && cp files/rules/*.list /out/data/rules/ \
 && cp files/rules/*.txt  /out/data/rules/ \
 && cp LICENSE /out/data/LICENSE \
 && chmod 0755 /out/data /out/data/rules /out/data/rule-cache \
 && chmod 0644 /out/data/rules/* /out/data/LICENSE \
 && chmod 0700 /out/exportdir

# Stage the bundled rules alone for the entrypoint fallback.
RUN mkdir -p /out/bundled-rules \
 && cp files/rules/*.ini  /out/bundled-rules/ \
 && cp files/rules/*.yaml /out/bundled-rules/ \
 && cp files/rules/*.list /out/bundled-rules/ \
 && cp files/rules/*.txt  /out/bundled-rules/

# A full distro image provides a complete filesystem and basic tools.
FROM alpine:3.20

# Install CA certificates required for TLS self‑signed certificates.
RUN apk add --no-cache ca-certificates

# The console, its pages and the client icons are embedded in the binary.
COPY --from=builder /out/tower /usr/local/bin/tower
COPY --from=builder /out/data /opt/tower

# The export stream creates its session directory under /tmp and refuses to use
# one it does not own, so the directory is prepared here instead of relying on
# whatever the base image ships.
COPY --from=builder /out/exportdir /tmp/tower-exports

# Preserve a copy of the bundled rules at a stable path outside /opt/tower
# so that an entrypoint can restore them if the user's bind mount hides /opt/tower.
COPY --from=builder /out/bundled-rules /usr/local/share/tower-rules

EXPOSE 8443

# Entry point restores the bundled rules directory if it is missing (e.g. when a
# bind mount overlays /opt/tower).  The main web command is then exec'd.
ENTRYPOINT ["/bin/sh", "-c", "if [ ! -d /opt/tower/rules ]; then mkdir -p /opt/tower/rules && cp -a /usr/local/share/tower-rules/* /opt/tower/rules; fi; exec tower web -data /opt/tower -listen 0.0.0.0:8443"]
