package updater

import (
	"fmt"
	"regexp"
	"strings"
)

var hdiutilMountPointRe = regexp.MustCompile(`<key>mount-point</key>\s*<string>([^<]+)</string>`)

// parseHdiutilMountPoint 从 `hdiutil attach -plist` 的 XML 输出中提取挂载卷路径（如 /Volumes/6606Codex）。
func parseHdiutilMountPoint(plistXML []byte) string {
	m := hdiutilMountPointRe.FindSubmatch(plistXML)
	if len(m) < 2 {
		return ""
	}
	return strings.TrimSpace(string(m[1]))
}

func shQuote(s string) string {
	return "'" + strings.ReplaceAll(s, "'", `'\''`) + "'"
}

// buildDarwinUpdateScript 生成 macOS 后台替换并重启脚本：
// 1. 严格检查 mv + ditto + 可执行目录完整性；
// 2. 任一步被系统（如 TCC App 管理）拦截时，自动回滚旧包、卸载隐藏挂载，并将安装包复制到 ~/Downloads 后在 Finder 置顶弹出，绝不静默失灵。
func buildDarwinUpdateScript(pid int, currentApp, downloadedPath, fallbackVisiblePath string) string {
	low := strings.ToLower(downloadedPath)
	commonFallback := `
fallback_open_pkg() {
  if [ ! -d "$TARGET" ] && [ -d "$TARGET.old" ]; then
    mv "$TARGET.old" "$TARGET" 2>/dev/null || true
  fi
  if [ -n "${MNT:-}" ]; then
    hdiutil detach "$MNT" -force -quiet 2>/dev/null || true
  fi
  VISIBLE="$FALLBACK_PKG"
  if [ -n "$VISIBLE" ] && [ "$VISIBLE" != "$PKG" ]; then
    mkdir -p "$(dirname "$VISIBLE")" 2>/dev/null || true
    cp -f "$PKG" "$VISIBLE" 2>/dev/null || VISIBLE="$PKG"
  else
    VISIBLE="$PKG"
  fi
  xattr -d com.apple.quarantine "$VISIBLE" 2>/dev/null || true
  case "$VISIBLE" in
    *.dmg|*.DMG)
      VOL="$(hdiutil attach -noverify -plist "$VISIBLE" 2>/dev/null | tr '\n' ' ' | sed -n 's/.*<key>mount-point<\/key>[[:space:]]*<string>\([^<]*\)<\/string>.*/\1/p')"
      if [ -n "$VOL" ] && [ -d "$VOL" ]; then
        open "$VOL" 2>/dev/null || open "$VISIBLE" 2>/dev/null || true
      else
        open "$VISIBLE" 2>/dev/null || true
      fi
      ;;
    *)
      open -R "$VISIBLE" 2>/dev/null || true
      open "$VISIBLE" 2>/dev/null || true
      ;;
  esac
  osascript -e 'tell application "Finder" to activate' 2>/dev/null || true
}
`

	if strings.HasSuffix(low, ".zip") {
		return fmt.Sprintf(`#!/bin/sh
PID=%d
TARGET=%s
PKG=%s
FALLBACK_PKG=%s
TMPDIR="$(mktemp -d)"
%s
i=0
while kill -0 "$PID" 2>/dev/null && [ "$i" -lt 80 ]; do
  sleep 0.25
  i=$((i+1))
done
sleep 0.4
UPDATED=0
if unzip -oq "$PKG" -d "$TMPDIR"; then
  NEWAPP="$(find "$TMPDIR" -maxdepth 2 -name '*.app' | head -n 1)"
  if [ -n "$NEWAPP" ] && [ -d "$NEWAPP" ]; then
    rm -rf "$TARGET.old" 2>/dev/null || true
    if mv "$TARGET" "$TARGET.old" && ditto "$NEWAPP" "$TARGET" && [ -d "$TARGET/Contents/MacOS" ]; then
      if [ -f "$TARGET.old/Contents/Resources/site.json" ]; then
        mkdir -p "$TARGET/Contents/Resources"
        cp "$TARGET.old/Contents/Resources/site.json" "$TARGET/Contents/Resources/site.json" 2>/dev/null || true
      fi
      xattr -cr "$TARGET" 2>/dev/null || true
      rm -rf "$TARGET.old" 2>/dev/null || true
      UPDATED=1
    fi
  fi
fi
if [ "$UPDATED" -eq 1 ]; then
  open -n "$TARGET" 2>/dev/null || open "$TARGET" 2>/dev/null || true
else
  fallback_open_pkg
fi
rm -rf "$TMPDIR" "$0" 2>/dev/null || true
`, pid, shQuote(currentApp), shQuote(downloadedPath), shQuote(fallbackVisiblePath), commonFallback)
	}

	return fmt.Sprintf(`#!/bin/sh
PID=%d
TARGET=%s
PKG=%s
FALLBACK_PKG=%s
MNT="$(mktemp -d)"
%s
i=0
while kill -0 "$PID" 2>/dev/null && [ "$i" -lt 80 ]; do
  sleep 0.25
  i=$((i+1))
done
sleep 0.4
xattr -d com.apple.quarantine "$PKG" 2>/dev/null || true
UPDATED=0
if hdiutil attach "$PKG" -nobrowse -noverify -quiet -mountpoint "$MNT"; then
  NEWAPP="$(find "$MNT" -maxdepth 1 -name '*.app' | head -n 1)"
  if [ -n "$NEWAPP" ] && [ -d "$NEWAPP" ]; then
    rm -rf "$TARGET.old" 2>/dev/null || true
    if mv "$TARGET" "$TARGET.old" && ditto "$NEWAPP" "$TARGET" && [ -d "$TARGET/Contents/MacOS" ]; then
      xattr -cr "$TARGET" 2>/dev/null || true
      rm -rf "$TARGET.old" 2>/dev/null || true
      hdiutil detach "$MNT" -quiet 2>/dev/null || true
      UPDATED=1
    fi
  fi
fi
if [ "$UPDATED" -eq 1 ]; then
  open -n "$TARGET" 2>/dev/null || open "$TARGET" 2>/dev/null || true
else
  fallback_open_pkg
fi
rmdir "$MNT" 2>/dev/null || true
rm -f "$0" 2>/dev/null || true
`, pid, shQuote(currentApp), shQuote(downloadedPath), shQuote(fallbackVisiblePath), commonFallback)
}
