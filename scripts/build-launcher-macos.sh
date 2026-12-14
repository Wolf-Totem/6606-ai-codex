#!/usr/bin/env bash
set -euo pipefail

ROOT="$(cd "$(dirname "$0")/.." && pwd)"
cd "$ROOT"

ARCH="${1:-arm64}"
BIN_DIR="$ROOT/internal/assets/bin"
mkdir -p "$BIN_DIR"
rm -f "$BIN_DIR"/*.exe "$BIN_DIR"/cwj-auth "$BIN_DIR"/cwj-media-mcp

echo "[1/4] 编译 macOS ($ARCH) 加密取 Key 组件 cwj-auth ..."
CGO_ENABLED=0 GOOS=darwin GOARCH="$ARCH" go build -trimpath -ldflags="-s -w" -o "$BIN_DIR/cwj-auth" ./cmd/cwj-auth

echo "[2/4] 编译 macOS ($ARCH) 生图/视频 MCP 组件 cwj-media-mcp ..."
CGO_ENABLED=0 GOOS=darwin GOARCH="$ARCH" go build -trimpath -ldflags="-s -w" -o "$BIN_DIR/cwj-media-mcp" ./cmd/cwj-media-mcp

echo "[3/4] 编译全中文前端界面 ..."
(cd "$ROOT/frontend" && pnpm install && pnpm run build)

APP_VER="${APP_VERSION:-$(python3 -c "import json; print(json.load(open('wails.json'))['info']['productVersion'])")}"
APP_VER="${APP_VER#v}"
echo "[4/4] 打包 macOS 版 Codex 启动器 (CodexLauncher.app v${APP_VER}) ..."
wails build -platform "darwin/$ARCH" -s -trimpath -o CodexLauncher -ldflags="-s -w -X main.buildEdition=agent -X main.appVersion=${APP_VER}"

DIST_DIR="$ROOT/build/codex-launcher-macos-${ARCH}"
rm -rf "$DIST_DIR"
mkdir -p "$DIST_DIR"

if [ -d "$ROOT/build/bin/CodexLauncher.app" ]; then
  cp -R "$ROOT/build/bin/CodexLauncher.app" "$DIST_DIR/CodexLauncher.app"
elif [ -d "$ROOT/build/bin/6606Codex.app" ]; then
  cp -R "$ROOT/build/bin/6606Codex.app" "$DIST_DIR/CodexLauncher.app"
fi

# 调整 macOS App Info.plist 展示名并重新 ad-hoc 签名，避免菜单栏显示主站名称
PLIST="$DIST_DIR/CodexLauncher.app/Contents/Info.plist"
if [ -f "$PLIST" ]; then
  /usr/libexec/PlistBuddy -c "Set :CFBundleName Codex启动器" "$PLIST" 2>/dev/null || true
  /usr/libexec/PlistBuddy -c "Set :CFBundleDisplayName Codex启动器" "$PLIST" 2>/dev/null || true
  codesign --force --deep --sign - "$DIST_DIR/CodexLauncher.app" 2>/dev/null || true
fi

cp "$ROOT/launcher/site.json" "$DIST_DIR/site.json"
cp "$ROOT/launcher/使用说明-macOS.txt" "$DIST_DIR/使用说明.txt"

ZIP_PATH="$ROOT/build/CodexLauncher-macos-${ARCH}.zip"
rm -f "$ZIP_PATH"
(cd "$DIST_DIR" && zip -qry "$ZIP_PATH" .)

echo "Codex 启动器（macOS ${ARCH}）打包完成: ${ZIP_PATH}"
