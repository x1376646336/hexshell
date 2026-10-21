#!/usr/bin/env bash
# Build HexShell.
#
# The build needs a Go toolchain >= 1.25 (Wails v2.16 requirement) and Node for
# the frontend. Everything is passed through the environment so the script does
# not depend on what happens to be first in PATH.
set -euo pipefail

# --- toolchain locations -----------------------------------------------------
# Explicit environment variables win; otherwise the newest local install under
# ~/.local/share is used, then whatever is on PATH. This keeps the script
# working across toolchain upgrades (go127 -> go128) and other machines.
newest_local_bin() {
	ls -d "$HOME"/.local/share/"$1"*/bin 2>/dev/null | sort -V | tail -1 || true
}

detect_bin() {
	# $1: explicit value, $2: command name, $3: local install prefix
	local dir
	if [[ -n "$1" ]]; then
		echo "$1"
		return 0
	fi
	dir="$(newest_local_bin "$3")"
	if [[ -n "$dir" ]]; then
		echo "$dir"
		return 0
	fi
	if command -v "$2" >/dev/null 2>&1; then
		dirname "$(command -v "$2")"
		return 0
	fi
	return 1
}

GO_BIN="$(detect_bin "${GO_BIN:-}" go go || true)"
NODE_BIN="$(detect_bin "${NODE_BIN:-}" node node || true)"
if [[ -z "${WAILS_BIN:-}" ]]; then
	if [[ -x "$HOME/go/bin/wails" ]]; then
		WAILS_BIN="$HOME/go/bin/wails"
	else
		WAILS_BIN="$(command -v wails || true)"
	fi
fi

: "${GO_BIN:?找不到 Go 工具链，可用 GO_BIN=/path/to/bin 指定}"
: "${NODE_BIN:?找不到 Node 工具链，可用 NODE_BIN=/path/to/bin 指定}"
: "${WAILS_BIN:?找不到 wails CLI，可用 WAILS_BIN=/path/to/wails 指定}"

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
    go test -race ./... -count=1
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
