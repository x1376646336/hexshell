#!/usr/bin/env bash
# Build HexShell.
#
# The build needs a Go toolchain >= 1.25 (Wails v2.16 requirement) and Node for
# the frontend. Everything is passed through the environment so the script does
# not depend on what happens to be first in PATH.
set -euo pipefail

# --- toolchain locations -----------------------------------------------------
GO_BIN="${GO_BIN:-$HOME/.local/share/go127/bin}"
NODE_BIN="${NODE_BIN:-$HOME/.local/share/node24/bin}"
WAILS_BIN="${WAILS_BIN:-$HOME/go/bin/wails}"

export PATH="$GO_BIN:$NODE_BIN:$PATH"
export GOPATH="${GOPATH:-$HOME/go}"

# Wails v2.16 references UTType on macOS. Command Line Tools do not always
# add UniformTypeIdentifiers during the final link step, so make the framework
# explicit for reproducible local builds.
if [[ "$(uname -s)" == "Darwin" ]]; then
  export CGO_LDFLAGS="${CGO_LDFLAGS:-} -framework UniformTypeIdentifiers"
fi

# --- module / package mirrors ------------------------------------------------
# proxy.golang.org and github.com are unreachable from this network, so module
# downloads go through a mirror.
export GOPROXY="${GOPROXY:-https://goproxy.cn,direct}"
export GOSUMDB="${GOSUMDB:-sum.golang.google.cn}"
export GOTOOLCHAIN="${GOTOOLCHAIN:-local}"
export npm_config_registry="${npm_config_registry:-https://registry.npmmirror.com}"

cd "$(dirname "$0")"

mode="${1:-build}"

case "$mode" in
  build)
    "$WAILS_BIN" build
    echo
    echo "产物：$(pwd)/build/bin/hexshell.app"
    ;;
  dev)
    "$WAILS_BIN" dev
    ;;
  test)
    go test ./... -count=1
    ;;
  app)
    # Rebuild and relaunch the packaged app.
    "$WAILS_BIN" build
    open build/bin/hexshell.app
    ;;
  adapter)
    "$0" build
    ./scripts/build-zoc-adapter.sh build
    ;;
  adapter-install)
    "$0" build
    ./scripts/build-zoc-adapter.sh install
    ;;
  *)
    echo "用法: $0 [build|dev|test|app|adapter|adapter-install]" >&2
    exit 2
    ;;
esac
