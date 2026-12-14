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
echo "[4/4] 打包 macOS 桌面应用 6606Codex.app (v${APP_VER}) ..."
wails build -clean -platform "darwin/$ARCH" -s -trimpath -ldflags="-s -w -X main.appVersion=${APP_VER}"

APP_PATH="$ROOT/build/bin/6606Codex.app"
DMG_STAGE="$ROOT/build/dmg-main-${ARCH}"
DMG_PATH="$ROOT/build/6606Codex-macos-${ARCH}.dmg"
rm -rf "$DMG_STAGE" "$DMG_PATH"
mkdir -p "$DMG_STAGE"
cp -R "$APP_PATH" "$DMG_STAGE/6606Codex.app"
ln -s /Applications "$DMG_STAGE/Applications"
cp "$ROOT/scripts/macos-main-使用说明.txt" "$DMG_STAGE/使用说明.txt"
hdiutil create -volname "6606.ai Codex 管家" -srcfolder "$DMG_STAGE" -ov -format UDZO "$DMG_PATH"
rm -rf "$DMG_STAGE"

echo "打包完成: $DMG_PATH"
