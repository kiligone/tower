#!/usr/bin/env bash
# Deploy openwrt-tower on Debian 13 (trixie) as a standalone service.
#
# The project ships as an OpenWrt package; this installs the same Go backend
# without OpenWrt's buildroot, LuCI or rpcd. Management is done through the
# tower CLI and the loopback HTTP endpoints.
set -euo pipefail

REPO="${REPO:-$(cd "$(dirname "$0")/.." && pwd)}"
PREFIX="${PREFIX:-/usr/local}"
DATA="${DATA:-/opt/tower}"
LISTEN="${LISTEN:-127.0.0.1:7443}"
# The console binds a LAN address and is opt-in: it is the only surface that
# can read subscription credentials, so it is never enabled by default.
ENABLE_WEB="${ENABLE_WEB:-0}"
WEB_LISTEN="${WEB_LISTEN:-0.0.0.0:8443}"
GO_VERSION="${GO_VERSION:-1.24.9}"
GO_MIRROR="${GO_MIRROR:-https://mirrors.aliyun.com/golang}"
GOPROXY="${GOPROXY:-https://goproxy.cn,https://mirrors.aliyun.com/goproxy/,direct}"
BIN="$PREFIX/bin/tower"

log() { printf '\033[1;34m==>\033[0m %s\n' "$*"; }
die() { printf '\033[1;31merror:\033[0m %s\n' "$*" >&2; exit 1; }

[[ $EUID -eq 0 ]] || die "run as root (sudo $0)"
[[ -d "$REPO/tower" ]] || die "repository not found at $REPO (set REPO=...)"

# --- 1. Go toolchain -------------------------------------------------------
if ! command -v go >/dev/null 2>&1 && [[ ! -x /usr/local/go/bin/go ]]; then
  log "installing Go $GO_VERSION from $GO_MIRROR"
  tmp=$(mktemp -d)
  trap 'rm -rf "$tmp"' EXIT
  curl -fsSL --retry 3 -o "$tmp/go.tar.gz" \
    "$GO_MIRROR/go${GO_VERSION}.linux-amd64.tar.gz" \
    || die "Go download failed; set GO_MIRROR to a reachable mirror"
  rm -rf /usr/local/go
  tar -C /usr/local -xzf "$tmp/go.tar.gz"
fi
export PATH="/usr/local/go/bin:$PATH"
export GOPROXY
go version

# --- 2. Build --------------------------------------------------------------
log "building tower from $REPO/tower"
( cd "$REPO/tower" && go build -trimpath -ldflags='-s -w' -o /tmp/tower-build ./cmd/tower )
install -m 0755 /tmp/tower-build "$BIN"
rm -f /tmp/tower-build
log "installed $BIN ($(du -h "$BIN" | cut -f1))"

# --- 3. Service user -------------------------------------------------------
if ! getent passwd tower >/dev/null; then
  log "creating system user 'tower'"
  useradd --system --no-create-home --shell /usr/sbin/nologin tower
fi

# --- 4. Data directory and bundled rules -----------------------------------
log "preparing $DATA"
install -d -m 0700 -o tower -g tower "$DATA"
install -d -m 0755 -o tower -g tower "$DATA/rule-cache"
install -d -m 0755 -o tower -g tower "$DATA/rules"

# Bundled rule schemes. The Makefile installs these into /etc/tower/rules on
# OpenWrt; LoadBundled fails the whole scheme list if any referenced .list is
# missing, so copy the full set.
cp -f "$REPO/tower/files/rules/"*.ini  "$DATA/rules/"
cp -f "$REPO/tower/files/rules/"*.yaml "$DATA/rules/"
cp -f "$REPO/tower/files/rules/"*.list "$DATA/rules/"
cp -f "$REPO/tower/files/rules/"*.txt  "$DATA/rules/"
chown -R tower:tower "$DATA/rules"
log "installed $(find "$DATA/rules" -type f | wc -l) rule files"

# --- 5. systemd ------------------------------------------------------------
if [[ -d /run/systemd/system ]]; then
  log "installing systemd units"
  install -m 0644 "$(dirname "$0")/tower.service" /etc/systemd/system/tower.service
  systemctl daemon-reload
  systemctl enable --now tower.service
  systemctl --no-pager --lines=10 status tower.service || true

  if [[ "$ENABLE_WEB" == "1" ]]; then
    install -m 0644 "$(dirname "$0")/tower-web.service" /etc/systemd/system/tower-web.service
    systemctl daemon-reload
    systemctl enable --now tower-web.service
    systemctl --no-pager --lines=10 status tower-web.service || true
  fi
else
  log "systemd is not running; start manually:"
  printf '    sudo -u tower %s -data %s -listen %s\n' "$BIN" "$DATA" "$LISTEN"
  [[ "$ENABLE_WEB" == "1" ]] && printf '    sudo -u tower %s web -data %s -listen %s\n' "$BIN" "$DATA" "$WEB_LISTEN"
fi

cat <<EOF

Done.

  data dir : $DATA
  binary   : $BIN
  daemon   : $LISTEN (loopback only, read-only share endpoints)
EOF

if [[ "$ENABLE_WEB" == "1" ]]; then
  cat <<EOF
  console  : https://<this-host>:${WEB_LISTEN##*:}  (LAN, username + password)

  Sign in with the default account:

    username: admin
    password: password

  This password is guessable and the console can read subscription
  credentials, so change it before leaving the console reachable. Either edit
  $DATA/web-auth.json (0600) or set the environment variables:

    sudo systemctl edit tower-web
    # [Service]
    # Environment=TOWER_WEB_USER=admin
    # Environment=TOWER_WEB_PASSWORD=<a long random password>

  Five failed logins lock the client out for 30 seconds.

  TLS uses a self-signed certificate generated on first start, so a browser
  will warn once per host. To use your own certificate:

    sudo systemctl edit tower-web
    # [Service]
    # ExecStart=
    # ExecStart=$BIN web -data $DATA -listen $WEB_LISTEN -tls-cert /path/cert.pem -tls-key /path/key.pem
EOF
else
  cat <<EOF

  The web console was not installed. To add it later:

    sudo ENABLE_WEB=1 $0
EOF
fi

cat <<EOF

Verify:
  $BIN -data $DATA schemes
  $BIN -data $DATA capabilities
  curl -s -o /dev/null -w '%{http_code}\n' http://127.0.0.1:7443/share/v1/x   # 404 = serving

Add a subscription / node:
  $BIN -data $DATA add --name mysub --url 'https://example.com/sub'
  $BIN -data $DATA refresh
  $BIN -data $DATA export --target openclash > /tmp/clash.yaml
EOF
