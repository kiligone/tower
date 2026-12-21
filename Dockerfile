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

# distroless carries the CA bundle Go needs to fetch subscriptions over HTTPS,
# and nothing else: no shell, no package manager, no interpreter.
FROM gcr.io/distroless/static-debian13

# The console, its pages and the client icons are embedded in the binary.
COPY --from=builder /out/tower /usr/local/bin/tower
COPY --from=builder --chown=65532:65532 /out/data /opt/tower

# The export stream creates its session directory under /tmp and refuses to use
# one it does not own, so the directory is prepared here instead of relying on
# whatever the base image ships.
COPY --from=builder --chown=65532:65532 /out/exportdir /tmp/tower-exports

# distroless' nonroot user. The service chmods its data directory on every
# start, so a bind mount must be owned by this uid.
USER 65532:65532

EXPOSE 8443

# Only the web console is started. It is the full backend, and unlike the
# daemon it may bind a non-loopback address, which a container requires.
ENTRYPOINT ["tower", "web", "-data", "/opt/tower", "-listen", "0.0.0.0:8443"]
