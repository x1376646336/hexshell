#!/usr/bin/env bash
# Build or install a small macOS app that presents itself as ZOC to products
# whose local-client list cannot be extended. It only relays one-time launch
# data to HexShell; it does not connect to SSH itself.
set -euo pipefail

ROOT_DIR="$(cd "$(dirname "$0")/.." && pwd)"
MODE="${1:-build}"
OUTPUT_APP="$ROOT_DIR/build/bin/ZOC.app"
INSTALL_APP="$HOME/Applications/ZOC.app"
HEXSHELL_APP="$ROOT_DIR/build/bin/hexshell.app"
CLANG="$(xcrun --find clang)"
SDKROOT="$(xcrun --sdk macosx --show-sdk-path)"

if [[ "$(uname -s)" != "Darwin" ]]; then
  echo "ZOC 兼容适配器仅支持 macOS" >&2
  exit 2
fi

if [[ "$MODE" == "uninstall" ]]; then
  if [[ ! -d "$INSTALL_APP" ]]; then
    echo "未安装 ZOC 兼容适配器"
    exit 0
  fi
  bundle_id="$(/usr/libexec/PlistBuddy -c 'Print :CFBundleIdentifier' "$INSTALL_APP/Contents/Info.plist" 2>/dev/null || true)"
  if [[ "$bundle_id" != "com.hexshell.zoc-adapter" ]]; then
    echo "拒绝删除：$INSTALL_APP 不是 HexShell 的兼容适配器" >&2
    exit 1
  fi
  mv "$INSTALL_APP" "$HOME/.Trash/ZOC.app-$(date +%Y%m%d-%H%M%S)"
  echo "已将 ZOC 兼容适配器移到废纸篓"
  exit 0
fi

if [[ "$MODE" != "build" && "$MODE" != "install" ]]; then
  echo "用法: $0 [build|install|uninstall]" >&2
  exit 2
fi

mkdir -p "$OUTPUT_APP/Contents/MacOS" "$OUTPUT_APP/Contents/Resources"
"$CLANG" -O2 -fobjc-arc -fblocks -mmacosx-version-min=13.0 -isysroot "$SDKROOT" -framework Cocoa \
  "$ROOT_DIR/tools/zoc-adapter/main.m" \
  -o "$OUTPUT_APP/Contents/MacOS/ZOC"

INFO_PLIST="$OUTPUT_APP/Contents/Info.plist"
TARGET_ESCAPED="${HEXSHELL_APP//&/&amp;}"
TARGET_ESCAPED="${TARGET_ESCAPED//</&lt;}"
TARGET_ESCAPED="${TARGET_ESCAPED//>/&gt;}"
sed "s|__HEXSHELL_APP__|$TARGET_ESCAPED|g" \
  "$ROOT_DIR/tools/zoc-adapter/Info.plist.in" > "$INFO_PLIST"
chmod 755 "$OUTPUT_APP/Contents/MacOS/ZOC"
if [[ -f "$ROOT_DIR/build/icon.icns" ]]; then
  cp "$ROOT_DIR/build/icon.icns" "$OUTPUT_APP/Contents/Resources/AppIcon.icns"
fi
plutil -lint "$INFO_PLIST" >/dev/null
codesign --force --deep --sign - "$OUTPUT_APP" >/dev/null
echo "产物：$OUTPUT_APP"

if [[ "$MODE" == "install" ]]; then
  if [[ -e "$INSTALL_APP" ]]; then
    bundle_id="$(/usr/libexec/PlistBuddy -c 'Print :CFBundleIdentifier' "$INSTALL_APP/Contents/Info.plist" 2>/dev/null || true)"
    if [[ "$bundle_id" != "com.hexshell.zoc-adapter" ]]; then
      echo "检测到已有 ZOC：$INSTALL_APP。为避免覆盖，已停止安装。" >&2
      exit 1
    fi
    mv "$INSTALL_APP" "$HOME/.Trash/ZOC.app-$(date +%Y%m%d-%H%M%S)"
  fi
  mkdir -p "$HOME/Applications"
  ditto "$OUTPUT_APP" "$INSTALL_APP"
  /System/Library/Frameworks/CoreServices.framework/Frameworks/LaunchServices.framework/Support/lsregister \
    -f "$INSTALL_APP"
  echo "已安装：$INSTALL_APP"
fi
