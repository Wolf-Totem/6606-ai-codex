//go:build darwin

package updater

import (
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"syscall"
)

// CleanupLeftoverFiles 启动时顺手清理上次自动更新残留的 .old 包。
func CleanupLeftoverFiles() {
	exe, _ := os.Executable()
	if idx := strings.Index(exe, ".app/Contents/MacOS"); idx > 0 {
		_ = os.RemoveAll(exe[:idx+4] + ".old")
	}
}

// copyToVisibleDownloads 把临时目录的更新包复制到 ~/Downloads，方便在弹出安装包或用户手动重装时随时找到。
func copyToVisibleDownloads(srcPath string) string {
	home, err := os.UserHomeDir()
	if err != nil || strings.TrimSpace(home) == "" {
		return srcPath
	}
	downloadsDir := filepath.Join(home, "Downloads")
	if err := os.MkdirAll(downloadsDir, 0o755); err != nil {
		return srcPath
	}
	dst := filepath.Join(downloadsDir, filepath.Base(srcPath))
	if filepath.Clean(dst) == filepath.Clean(srcPath) {
		return srcPath
	}
	in, err := os.Open(srcPath)
	if err != nil {
		return srcPath
	}
	defer in.Close()
	tmp := dst + ".tmp"
	out, err := os.OpenFile(tmp, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0o644)
	if err != nil {
		return srcPath
	}
	if _, err := io.Copy(out, in); err != nil {
		_ = out.Close()
		_ = os.Remove(tmp)
		return srcPath
	}
	if err := out.Close(); err != nil {
		_ = os.Remove(tmp)
		return srcPath
	}
	if err := os.Rename(tmp, dst); err != nil {
		_ = os.Remove(tmp)
		return srcPath
	}
	return dst
}

// openPackageAndActivateFinder 可靠打开 .dmg/.zip 并将访达窗口强行置顶到屏幕最前，避免藏在主窗口背后。
func openPackageAndActivateFinder(pkgPath string) {
	_ = exec.Command("/usr/bin/xattr", "-d", "com.apple.quarantine", pkgPath).Run()
	low := strings.ToLower(pkgPath)
	if strings.HasSuffix(low, ".dmg") {
		out, err := exec.Command("/usr/bin/hdiutil", "attach", "-noverify", "-plist", pkgPath).Output()
		if err == nil {
			if vol := parseHdiutilMountPoint(out); vol != "" {
				_ = exec.Command("/usr/bin/open", vol).Run()
				_ = exec.Command("/usr/bin/osascript", "-e", `tell application "Finder" to activate`).Run()
				return
			}
		}
		_ = exec.Command("/usr/bin/open", pkgPath).Run()
		_ = exec.Command("/usr/bin/osascript", "-e", `tell application "Finder" to activate`).Run()
		return
	}
	_ = exec.Command("/usr/bin/open", "-R", pkgPath).Run()
	_ = exec.Command("/usr/bin/open", pkgPath).Run()
	_ = exec.Command("/usr/bin/osascript", "-e", `tell application "Finder" to activate`).Run()
}

// isBundleReplaceable 同时检查父目录和 .app 包内部 Contents 可写性：
// 新版 macOS（Ventura/Sonoma/Sequoia+）的「App 管理」隐私机制常允许向 /Applications 写普通文件，
// 但会拦截未签名应用修改 /Applications/*.app 内部文件；提前探出后直接弹出 .dmg 窗口更稳妥，绝不静默卡死。
func isBundleReplaceable(appPath string) bool {
	if !isDirWritable(filepath.Dir(appPath)) {
		return false
	}
	contentsDir := filepath.Join(appPath, "Contents")
	if fi, err := os.Stat(contentsDir); err != nil || !fi.IsDir() {
		return false
	}
	return isDirWritable(contentsDir)
}

// ApplyDownloadedUpdate 在 macOS 上自动处理 .dmg 或 .zip 更新包：
// 1. 若当前 .app 可直接静默替换，则通过脱离父进程组（Setsid）的后台脚本原子替换并重启，替换受阻时自动回滚并弹出安装包置顶；
// 2. 若受 macOS 系统权限（App 管理 / 只读卷 / AppTranslocation）限制，立即复制到 ~/Downloads 并置顶弹出安装窗口！
func ApplyDownloadedUpdate(downloadedPath string) (needQuit bool, message string, err error) {
	exe, _ := os.Executable()
	var currentApp string
	if idx := strings.Index(exe, ".app/Contents/MacOS"); idx > 0 {
		currentApp = exe[:idx+4]
	}

	visiblePkg := copyToVisibleDownloads(downloadedPath)

	if currentApp == "" || strings.Contains(currentApp, "/AppTranslocation/") || !isBundleReplaceable(currentApp) {
		openPackageAndActivateFinder(visiblePkg)
		return false, fmt.Sprintf("新版本安装包已自动弹出并保存到「%s」，将里面的应用图标拖进「应用程序」选择「替换」即可完成升级（所有密钥与配置均完整保留）！", visiblePkg), nil
	}

	pid := os.Getpid()
	shPath := filepath.Join(os.TempDir(), fmt.Sprintf("6606codex-apply-update-%d.sh", pid))
	script := buildDarwinUpdateScript(pid, currentApp, downloadedPath, visiblePkg)

	if err := os.WriteFile(shPath, []byte(script), 0o755); err != nil {
		openPackageAndActivateFinder(visiblePkg)
		return false, fmt.Sprintf("新版本安装包已自动弹出（%s），请拖入「应用程序」覆盖即可。", visiblePkg), nil
	}

	logFile, _ := os.OpenFile(filepath.Join(os.TempDir(), "6606codex-update.log"), os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0o644)
	cmd := exec.Command("/bin/sh", shPath)
	cmd.SysProcAttr = &syscall.SysProcAttr{Setsid: true}
	if logFile != nil {
		cmd.Stdout = logFile
		cmd.Stderr = logFile
	}
	if err := cmd.Start(); err != nil {
		if logFile != nil {
			_ = logFile.Close()
		}
		openPackageAndActivateFinder(visiblePkg)
		return false, fmt.Sprintf("新版本安装包已自动弹出（%s），请拖入「应用程序」覆盖即可。", visiblePkg), nil
	}
	if logFile != nil {
		_ = logFile.Close()
	}
	return true, "新版本已下载校验完成，程序正在自动替换并重启（若 macOS 系统拦截静默替换，会自动置顶弹出安装包窗口）...", nil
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
