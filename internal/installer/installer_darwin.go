//go:build darwin

package installer

import (
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
)

func Detect(ctx context.Context) CodexStatus {
	st := CodexStatus{
		Platform:           "darwin",
		OfflinePackagePath: FindOfflinePackage(),
	}
	for _, appPath := range []string{"/Applications/Codex.app", filepath.Join(os.Getenv("HOME"), "Applications", "Codex.app")} {
		if fi, err := os.Stat(appPath); err == nil && fi.IsDir() {
			st.Installed = true
			st.InstallPath = appPath
			if out, err := exec.CommandContext(ctx, "/usr/bin/defaults", "read", filepath.Join(appPath, "Contents", "Info.plist"), "CFBundleShortVersionString").Output(); err == nil {
				st.Version = strings.TrimSpace(string(out))
			}
			for _, rel := range []string{"Contents/Resources/codex", "Contents/MacOS/codex"} {
				p := filepath.Join(appPath, rel)
				if _, err := os.Stat(p); err == nil {
					st.CodexCLIPath = p
					break
				}
			}
			break
		}
	}
	if st.CodexCLIPath == "" {
		if p, err := exec.LookPath("codex"); err == nil {
			st.CodexCLIPath = p
		}
	}
	if err := exec.CommandContext(ctx, "/usr/bin/pgrep", "-ix", "Codex").Run(); err == nil {
		st.Running = true
	}
	return st
}

func FindOfflinePackage() string {
	for _, dir := range SearchDirsForOfflinePackage() {
		entries, err := os.ReadDir(dir)
		if err != nil {
			continue
		}
		for _, e := range entries {
			if e.IsDir() {
				continue
			}
			low := strings.ToLower(e.Name())
			if strings.HasSuffix(low, ".dmg") && (strings.Contains(low, "codex") || strings.Contains(low, "chatgpt")) {
				p := filepath.Join(dir, e.Name())
				if fi, err := os.Stat(p); err == nil && fi.Size() > 10*1024*1024 {
					return p
				}
			}
		}
	}
	return ""
}

func InstallOfflineIfNeeded(ctx context.Context, explicitPath, downloadURL string) (string, error) {
	st := Detect(ctx)
	if st.Installed {
		return fmt.Sprintf("已检测到官方原版 Codex（版本 %s），将保留现有版本且不影响官方自动更新。", st.Version), nil
	}
	pkg := strings.TrimSpace(explicitPath)
	if pkg == "" {
		pkg = st.OfflinePackagePath
	}
	if pkg == "" && strings.TrimSpace(downloadURL) != "" {
		tmpDst := filepath.Join(os.TempDir(), "6606Codex-Official.dmg")
		if err := DownloadFile(ctx, strings.TrimSpace(downloadURL), tmpDst); err != nil {
			return "", err
		}
		pkg = tmpDst
	}
	if pkg == "" {
		return "", errors.New("未找到 macOS 官方 Codex 离线包（.dmg）。请把官方 .dmg 放到本程序旁，或点「前往官方下载」先行安装。")
	}

	mountPoint, err := os.MkdirTemp("", "6606codex-dmg-*")
	if err != nil {
		return "", err
	}
	defer os.RemoveAll(mountPoint)

	attach := exec.CommandContext(ctx, "/usr/bin/hdiutil", "attach", pkg, "-nobrowse", "-quiet", "-mountpoint", mountPoint)
	if out, err := attach.CombinedOutput(); err != nil {
		return "", fmt.Errorf("挂载官方 DMG 镜像失败: %s", strings.TrimSpace(string(out)))
	}
	defer exec.Command("/usr/bin/hdiutil", "detach", mountPoint, "-quiet").Run()

	entries, err := os.ReadDir(mountPoint)
	if err != nil {
		return "", err
	}
	var srcApp string
	for _, e := range entries {
		if strings.HasSuffix(strings.ToLower(e.Name()), ".app") {
			srcApp = filepath.Join(mountPoint, e.Name())
			break
		}
	}
	if srcApp == "" {
		return "", errors.New("DMG 镜像中未找到 .app 应用程序")
	}

	dstApp := filepath.Join("/Applications", filepath.Base(srcApp))
	cp := exec.CommandContext(ctx, "/usr/bin/ditto", srcApp, dstApp)
	if out, err := cp.CombinedOutput(); err != nil {
		return "", fmt.Errorf("复制官方 Codex 到应用程序目录失败: %s", strings.TrimSpace(string(out)))
	}
	after := Detect(ctx)
	return fmt.Sprintf("官方原版 Codex（版本 %s）已安装到 /Applications，后续将自动跟随官方更新。", after.Version), nil
}

func OpenStoreInstall(ctx context.Context) error {
	return exec.CommandContext(ctx, "/usr/bin/open", "https://openai.com/codex/").Start()
}

func StopRunningCodex(ctx context.Context) error {
	// 先发正常退出信号，防止触发重启机制
	_ = exec.CommandContext(ctx, "/usr/bin/osascript", "-e", `tell application "Codex" to quit`).Run()
	_ = exec.CommandContext(ctx, "/bin/sh", "-c", `
for i in 1 2 3 4 5 6 7 8; do
  if ! pgrep -ix "Codex" >/dev/null 2>&1 && ! pgrep -x "codex" >/dev/null 2>&1; then
    exit 0
  fi
  sleep 0.25
done
pkill -TERM -ix "Codex" 2>/dev/null || true
pkill -TERM -x "codex" 2>/dev/null || true
sleep 0.5
pkill -KILL -ix "Codex" 2>/dev/null || true
pkill -KILL -x "codex" 2>/dev/null || true
`).Run()
	return nil
}

func InstallOrUpdateViaWinget(_ context.Context) (string, error) {
	return "", errors.New("macOS 请直接点击「下载官方最新 .dmg 安装包」一键下载安装")
}

func LaunchOfficialCodex(ctx context.Context) error {
	return exec.CommandContext(ctx, "/usr/bin/open", "-a", "Codex").Start()
}

// LaunchInstallerFile 自动打开下载好的官方 .dmg 离线安装包，交给用户拖入应用程序完成安装。
func LaunchInstallerFile(ctx context.Context, pkgPath string) error {
	if _, err := os.Stat(pkgPath); err != nil {
		return fmt.Errorf("未找到离线安装包: %s", pkgPath)
	}
	return exec.CommandContext(ctx, "/usr/bin/open", pkgPath).Start()
}
