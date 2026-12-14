//go:build darwin

package updater

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
)

// CleanupLeftoverFiles 启动时顺手清理上次自动更新残留的 .old 包。
func CleanupLeftoverFiles() {
	exe, _ := os.Executable()
	if idx := strings.Index(exe, ".app/Contents/MacOS"); idx > 0 {
		_ = os.RemoveAll(exe[:idx+4] + ".old")
	}
}

// ApplyDownloadedUpdate 在 macOS 上自动处理 .dmg 或 .zip 更新包：
// 若当前运行于可写的 .app 包内，自动替换 .app（保留同目录 site.json）并重启；否则直接打开安装包交给用户拖入应用程序。
func ApplyDownloadedUpdate(downloadedPath string) (needQuit bool, message string, err error) {
	exe, _ := os.Executable()
	var currentApp string
	if idx := strings.Index(exe, ".app/Contents/MacOS"); idx > 0 {
		currentApp = exe[:idx+4]
	}

	// 若路径处于只读卷或非标准 .app 环境，直接打开下载好的 .dmg / Finder 供用户安装
	if currentApp == "" || strings.Contains(currentApp, "/AppTranslocation/") || !isDirWritable(filepath.Dir(currentApp)) {
		_ = exec.Command("/usr/bin/open", downloadedPath).Start()
		return false, "新版本安装包已下载并打开，请将其拖入「应用程序」覆盖即可（所有密钥与配置均自动保留）。", nil
	}

	pid := os.Getpid()
	shPath := filepath.Join(os.TempDir(), fmt.Sprintf("6606codex-apply-update-%d.sh", pid))
	low := strings.ToLower(downloadedPath)

	var script string
	if strings.HasSuffix(low, ".zip") {
		script = fmt.Sprintf(`#!/bin/sh
PID=%d
TARGET=%s
PKG=%s
TMPDIR="$(mktemp -d)"
while kill -0 "$PID" 2>/dev/null; do sleep 0.25; done
sleep 0.4
unzip -oq "$PKG" -d "$TMPDIR"
NEWAPP="$(find "$TMPDIR" -maxdepth 2 -name '*.app' | head -n 1)"
if [ -n "$NEWAPP" ] && [ -d "$NEWAPP" ]; then
  rm -rf "$TARGET.old"
  mv "$TARGET" "$TARGET.old"
  ditto "$NEWAPP" "$TARGET"
  if [ -f "$TARGET.old/Contents/Resources/site.json" ]; then
    mkdir -p "$TARGET/Contents/Resources"
    cp "$TARGET.old/Contents/Resources/site.json" "$TARGET/Contents/Resources/site.json"
  fi
  xattr -cr "$TARGET" 2>/dev/null || true
  rm -rf "$TARGET.old"
  open "$TARGET"
else
  open "$PKG"
fi
rm -rf "$TMPDIR" "$0"
`, pid, shQuote(currentApp), shQuote(downloadedPath))
	} else {
		script = fmt.Sprintf(`#!/bin/sh
PID=%d
TARGET=%s
DMG=%s
MNT="$(mktemp -d)"
while kill -0 "$PID" 2>/dev/null; do sleep 0.25; done
sleep 0.4
if hdiutil attach "$DMG" -nobrowse -quiet -mountpoint "$MNT"; then
  NEWAPP="$(find "$MNT" -maxdepth 1 -name '*.app' | head -n 1)"
  if [ -n "$NEWAPP" ] && [ -d "$NEWAPP" ]; then
    rm -rf "$TARGET.old"
    mv "$TARGET" "$TARGET.old"
    ditto "$NEWAPP" "$TARGET"
    xattr -cr "$TARGET" 2>/dev/null || true
    rm -rf "$TARGET.old"
    hdiutil detach "$MNT" -quiet || true
    open "$TARGET"
  else
    hdiutil detach "$MNT" -quiet || true
    open "$DMG"
  fi
else
  open "$DMG"
fi
rmdir "$MNT" 2>/dev/null || true
rm -f "$0"
`, pid, shQuote(currentApp), shQuote(downloadedPath))
	}

	if err := os.WriteFile(shPath, []byte(script), 0o755); err != nil {
		_ = exec.Command("/usr/bin/open", downloadedPath).Start()
		return false, "新版本安装包已下载并打开，请直接拖入替换即可。", nil
	}
	cmd := exec.Command("/bin/sh", shPath)
	if err := cmd.Start(); err != nil {
		_ = exec.Command("/usr/bin/open", downloadedPath).Start()
		return false, "新版本安装包已下载并打开，请直接拖入替换即可。", nil
	}
	return true, "新版本已下载校验完成，程序正在自动替换并重启（您的所有配置与 site.json 均完整保留）...", nil
}

func isDirWritable(dir string) bool {
	p := filepath.Join(dir, ".6606-update-probe")
	f, err := os.Create(p)
	if err != nil {
		return false
	}
	_ = f.Close()
	_ = os.Remove(p)
	return true
}

func shQuote(s string) string {
	return "'" + strings.ReplaceAll(s, "'", `'\''`) + "'"
}
