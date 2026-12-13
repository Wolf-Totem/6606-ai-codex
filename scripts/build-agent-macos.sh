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

echo "[4/4] 打包代理商版 macOS 应用 CodexAgent.app ..."
wails build -platform "darwin/$ARCH" -s -trimpath -o CodexAgent -ldflags="-s -w -X main.buildEdition=agent"

DIST_DIR="$ROOT/build/agent-macos-${ARCH}"
rm -rf "$DIST_DIR"
mkdir -p "$DIST_DIR"

if [ -d "$ROOT/build/bin/CodexAgent.app" ]; then
  cp -R "$ROOT/build/bin/CodexAgent.app" "$DIST_DIR/CodexAgent.app"
elif [ -d "$ROOT/build/bin/6606Codex.app" ]; then
  cp -R "$ROOT/build/bin/6606Codex.app" "$DIST_DIR/CodexAgent.app"
fi
cp "$ROOT/agent/agent.json" "$DIST_DIR/agent.json"
cp "$ROOT/agent/使用说明-代理商.txt" "$DIST_DIR/使用说明-代理商.txt"

ZIP_PATH="$ROOT/build/CodexAgent-macos-${ARCH}.zip"
rm -f "$ZIP_PATH"
(cd "$DIST_DIR" && zip -qry "$ZIP_PATH" .)

echo "代理商版 macOS 打包完成: $ZIP_PATH"
