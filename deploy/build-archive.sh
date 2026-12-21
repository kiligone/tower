#!/usr/bin/env bash
# Build the tower release archive.
#
# The binary is built fully static (CGO_ENABLED=0), so one archive runs on any
# Linux with the same CPU architecture regardless of its libc version. That is
# why there is no per-distribution package: the archive is the distribution.
#
# It contains the binary, the bundled rules, the systemd units and a small
# install script, laid out exactly as they belong on the target system.
set -euo pipefail

REPO="${REPO:-$(cd "$(dirname "$0")/.." && pwd)}"
VERSION="${VERSION:-1.1.7-1}"
ARCH="${ARCH:-$(uname -m)}"
OUT="${OUT:-$REPO/dist}"

# A release tag arrives as v1.2.3; the archive name should not carry the v.
VERSION="${VERSION#v}"

log() { printf '\033[1;34m==>\033[0m %s\n' "$*"; }
die() { printf '\033[1;31merror:\033[0m %s\n' "$*" >&2; exit 1; }

[[ -d "$REPO/tower" ]] || die "repository not found at $REPO (set REPO=...)"

export PATH="/usr/local/go/bin:$PATH"
command -v go >/dev/null 2>&1 || die "Go toolchain not found; install Go or set PATH"
export GOPROXY="${GOPROXY:-https://goproxy.cn,https://mirrors.aliyun.com/goproxy/,direct}"

# Normalise the architecture name to what uname -m reports.
GOARM=""
case "$ARCH" in
  amd64|x86_64)         GOARCH=amd64; ARCH=x86_64 ;;
  arm64|aarch64)        GOARCH=arm64; ARCH=aarch64 ;;
  armhf|armv7|armv7l|armv7h) GOARCH=arm; GOARM=7; ARCH=armv7l ;;
  386|i386|i686)        GOARCH=386; ARCH=i686 ;;
  *) die "unsupported architecture: $ARCH (use x86_64, aarch64, armv7l or i686)" ;;
esac

STAGE="$(mktemp -d)"
trap 'rm -rf "$STAGE"' EXIT

ROOT="$STAGE/tower"
mkdir -p "$ROOT"

# --- 1. Binary -------------------------------------------------------------
log "building static tower binary for $ARCH"
( cd "$REPO/tower" && CGO_ENABLED=0 GOOS=linux GOARCH="$GOARCH" GOARM="$GOARM" \
    go build -trimpath -ldflags='-s -w' -o "$ROOT/tower" ./cmd/tower )

# A dynamic binary would be tied to this host's libc and fail elsewhere, which
# would defeat the point of shipping one archive.
if command -v readelf >/dev/null 2>&1; then
  if readelf -l "$ROOT/tower" 2>/dev/null | grep -q INTERP; then
    die "binary is dynamically linked; the archive would not be portable"
  fi
  log "binary is static"
fi

# --- 2. Payload ------------------------------------------------------------
log "staging the archive"
install -d "$ROOT/rules" "$ROOT/systemd"

# Rules are public data; the service only ever reads them.
cp -f "$REPO/tower/files/rules/"*.ini  "$ROOT/rules/" 2>/dev/null || true
cp -f "$REPO/tower/files/rules/"*.yaml "$ROOT/rules/" 2>/dev/null || true
cp -f "$REPO/tower/files/rules/"*.list "$ROOT/rules/" 2>/dev/null || true
cp -f "$REPO/tower/files/rules/"*.txt  "$ROOT/rules/" 2>/dev/null || true
log "bundled $(find "$ROOT/rules" -type f | wc -l) rule files"

# The units ship with the source-install path, which is where install.sh puts
# the binary.
cp -f "$REPO/deploy/tower.service" "$REPO/deploy/tower-web.service" "$ROOT/systemd/"

install -m 0644 "$REPO/LICENSE" "$ROOT/LICENSE"
install -m 0644 "$REPO/README.md" "$ROOT/README.md"

# --- 3. Installer ----------------------------------------------------------
cat > "$ROOT/install.sh" <<'INSTALL'
#!/bin/sh
# Install tower from this archive. Run as root.
set -e

BIN_DIR="${BIN_DIR:-/usr/local/bin}"
DATA="${DATA:-/opt/tower}"

if [ "$(id -u)" -ne 0 ]; then
    echo "run as root: sudo ./install.sh" >&2
    exit 1
fi

here="$(cd "$(dirname "$0")" && pwd)"

if ! getent passwd tower >/dev/null 2>&1; then
    if command -v adduser >/dev/null 2>&1; then
        adduser --system --group --no-create-home --shell /usr/sbin/nologin tower
    else
        groupadd --system tower 2>/dev/null || true
        useradd --system --gid tower --no-create-home --shell /usr/sbin/nologin tower
    fi
fi

install -d "$BIN_DIR"
install -m 0755 "$here/tower" "$BIN_DIR/tower"

# The service chmods its data directory on every start, so it must own it.
install -d -m 0700 -o tower -g tower "$DATA"
install -d -m 0755 -o tower -g tower "$DATA/rule-cache"
install -d -m 0755 "$DATA/rules"
install -m 0644 "$here/rules/"* "$DATA/rules/"

install -d /etc/systemd/system
install -m 0644 "$here/systemd/tower.service" /etc/systemd/system/tower.service
install -m 0644 "$here/systemd/tower-web.service" /etc/systemd/system/tower-web.service

if [ -d /run/systemd/system ]; then
    systemctl daemon-reload
    systemctl enable tower.service
    systemctl restart tower.service
    echo
    echo "tower is running on 127.0.0.1:7443."
    echo "The web console is NOT enabled. To expose it on the LAN:"
    echo "    sudo systemctl enable --now tower-web"
else
    echo
    echo "systemd is not running. Start it manually:"
    echo "    sudo -u tower $BIN_DIR/tower -data $DATA -listen 127.0.0.1:7443"
fi

echo
echo "installed:"
echo "  binary : $BIN_DIR/tower"
echo "  data   : $DATA"
echo "  rules  : $(find "$DATA/rules" -type f | wc -l) files"
INSTALL
chmod 0755 "$ROOT/install.sh"

# --- 4. Archive ------------------------------------------------------------
mkdir -p "$OUT"
ARCHIVE="$OUT/tower_${VERSION}_${ARCH}.tar.gz"
log "writing $ARCHIVE"
tar -C "$STAGE" --owner=root --group=root -czf "$ARCHIVE" tower

( cd "$OUT" && sha256sum "$(basename "$ARCHIVE")" > "$(basename "$ARCHIVE").sha256" )

log "done"
ls -lh "$ARCHIVE" "$(basename "$ARCHIVE").sha256" 2>/dev/null || ls -lh "$ARCHIVE"
cat <<EOF

  install:
    tar xzf $(basename "$ARCHIVE")
    cd tower
    sudo ./install.sh

  verify:
    sha256sum -c $(basename "$ARCHIVE").sha256
EOF
