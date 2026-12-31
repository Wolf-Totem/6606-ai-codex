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

func convertPlistToXML(ctx context.Context) func(string) []byte {
	return func(plistPath string) []byte {
		out, err := exec.CommandContext(ctx, "/usr/bin/plutil", "-convert", "xml1", "-o", "-", plistPath).Output()
		if err != nil {
			return nil
		}
		return out
	}
}

func macAppSearchDirs() []string {
	dirs := []string{"/Applications"}
	if home := strings.TrimSpace(os.Getenv("HOME")); home != "" {
		dirs = append(dirs, filepath.Join(home, "Applications"))
	} else if home, err := os.UserHomeDir(); err == nil && home != "" {
		dirs = append(dirs, filepath.Join(home, "Applications"))
	}
	return dirs
}

// findSpotlightOfficialCodexApps 通过 macOS Spotlight 索引查找安装在非标准目录（如桌面、下载或子目录）的 com.openai.codex。
// 会自动排除挂载中的 /Volumes/ 安装镜像和废纸篓，避免把尚未拖入应用程序的 DMG 误判成已安装。
func findSpotlightOfficialCodexApps(ctx context.Context) []macAppInfo {
	out, err := exec.CommandContext(ctx, "/usr/bin/mdfind", `kMDItemCFBundleIdentifier == 'com.openai.codex'`).Output()
	if err != nil || len(out) == 0 {
		return nil
	}
	reader := convertPlistToXML(ctx)
	seen := make(map[string]struct{})
	var res []macAppInfo
	for _, line := range strings.Split(string(out), "\n") {
		p := filepath.Clean(strings.TrimSpace(line))
		if p == "" || !strings.HasSuffix(strings.ToLower(p), ".app") {
			continue
		}
		if _, dup := seen[p]; dup {
			continue
		}
		seen[p] = struct{}{}
		if info, ok := inspectMacAppBundle(p, reader); ok && info.IsOfficial {
			res = append(res, info)
		}
	}
	return res
}

// findOfficialDarwinCodexApp 按「标准目录直查 -> 标准目录全量扫描 -> Spotlight 兜底」查找本机官方原版 Codex
// （同时兼容新版 ChatGPT.app 与旧版 Codex.app，均以 com.openai.codex 身份证精准识别）。
func findOfficialDarwinCodexApp(ctx context.Context) (macAppInfo, bool) {
	reader := convertPlistToXML(ctx)
	dirs := macAppSearchDirs()

	// 1. 优先快查最常见路径（兼容新版 ChatGPT.app 与旧版 Codex.app）
	for _, dir := range dirs {
		for _, name := range []string{"Codex.app", "ChatGPT.app"} {
			if info, ok := inspectMacAppBundle(filepath.Join(dir, name), reader); ok && info.IsOfficial {
				return info, true
			}
		}
	}

	// 2. 扫描应用程序目录下可能被用户改名或带序号的 .app（如 ChatGPT 2.app）
	for _, dir := range dirs {
		entries, err := os.ReadDir(dir)
		if err != nil {
			continue
		}
		for _, e := range entries {
			if !isMacCandidateAppFilename(e.Name()) {
				continue
			}
			if info, ok := inspectMacAppBundle(filepath.Join(dir, e.Name()), reader); ok && info.IsOfficial {
				return info, true
			}
		}
	}

	// 3. Spotlight 兜底（用户把官方应用放在 ~/Desktop、子文件夹等位置时也能识别）
	if spots := findSpotlightOfficialCodexApps(ctx); len(spots) > 0 {
		return spots[0], true
	}

	return macAppInfo{}, false
}

func findDarwinGlobalCodexCLI() string {
	if p, err := exec.LookPath("codex"); err == nil && !strings.Contains(p, ".app/") {
		return p
	}
	// macOS 图形界面启动的 .app 通常缺少 Homebrew PATH，补充常见全局 CLI 路径
	for _, cand := range []string{"/opt/homebrew/bin/codex", "/usr/local/bin/codex"} {
		if fi, err := os.Stat(cand); err == nil && !fi.IsDir() {
			return cand
		}
	}
	return ""
}

func isDarwinCodexRunning(ctx context.Context, info macAppInfo, foundOfficial bool) bool {
	if foundOfficial && info.Path != "" {
		pattern := filepath.Join(info.Path, "Contents", "MacOS") + "/"
		if info.Executable != "" {
			pattern = filepath.Join(info.Path, "Contents", "MacOS", info.Executable)
		}
		if exec.CommandContext(ctx, "/usr/bin/pgrep", "-f", pattern).Run() == nil {
			return true
		}
	}
	if exec.CommandContext(ctx, "/usr/bin/pgrep", "-ix", "Codex").Run() == nil {
		return true
	}
	return false
}

func Detect(ctx context.Context) CodexStatus {
	st := CodexStatus{
		Platform:           "darwin",
		OfflinePackagePath: FindOfflinePackage(),
	}

	officialInfo, foundOfficial := findOfficialDarwinCodexApp(ctx)
	if foundOfficial {
		st.Installed = true
		st.InstallPath = officialInfo.Path
		st.Version = officialInfo.Version
		st.CodexCLIPath = officialInfo.CLIPath
	}
	if st.CodexCLIPath == "" {
		st.CodexCLIPath = findDarwinGlobalCodexCLI()
	}
	st.Running = isDarwinCodexRunning(ctx, officialInfo, foundOfficial)

	all := ScanAllCodexInstallations(ctx)
	st.AllInstallations = all
	for _, it := range all {
		if !it.IsOfficial {
			st.OtherVersionsCount++
		}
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
	officialInfo, foundOfficial := findOfficialDarwinCodexApp(ctx)

	// 1. 先按官方 Bundle ID（com.openai.codex）温和退出，同时兼容旧版 Codex 名称；绝不误杀普通版 ChatGPT（com.openai.chat）
	_ = exec.CommandContext(ctx, "/usr/bin/osascript", "-e", `tell application id "com.openai.codex" to quit`).Run()
	_ = exec.CommandContext(ctx, "/usr/bin/osascript", "-e", `tell application "Codex" to quit`).Run()

	bundlePattern := ""
	if foundOfficial && officialInfo.Path != "" {
		bundlePattern = filepath.Join(officialInfo.Path, "Contents") + "/"
	}

	cmd := exec.CommandContext(ctx, "/bin/sh", "-c", `
BUNDLE_PAT="$1"
is_alive() {
  if [ -n "$BUNDLE_PAT" ] && pgrep -f "$BUNDLE_PAT" >/dev/null 2>&1; then
    return 0
  fi
  if pgrep -ix "Codex" >/dev/null 2>&1 || pgrep -x "codex" >/dev/null 2>&1; then
    return 0
  fi
  return 1
}
for i in 1 2 3 4 5 6 7 8; do
  if ! is_alive; then
    exit 0
  fi
  sleep 0.25
done
if [ -n "$BUNDLE_PAT" ]; then
  pkill -TERM -f "$BUNDLE_PAT" 2>/dev/null || true
fi
pkill -TERM -ix "Codex" 2>/dev/null || true
pkill -TERM -x "codex" 2>/dev/null || true
sleep 0.5
if [ -n "$BUNDLE_PAT" ]; then
  pkill -KILL -f "$BUNDLE_PAT" 2>/dev/null || true
fi
pkill -KILL -ix "Codex" 2>/dev/null || true
pkill -KILL -x "codex" 2>/dev/null || true
`, "stop-codex", bundlePattern)
	_ = cmd.Run()
	return nil
}

func InstallOrUpdateViaWinget(_ context.Context) (string, error) {
	return "", errors.New("macOS 请直接点击「下载官方最新 .dmg 安装包」一键下载安装")
}

func LaunchOfficialCodex(ctx context.Context) error {
	if info, ok := findOfficialDarwinCodexApp(ctx); ok && info.Path != "" {
		return exec.CommandContext(ctx, "/usr/bin/open", "-a", info.Path).Start()
	}
	// 兜底直接按官方 Bundle ID 拉起（兼容 ChatGPT.app 与 Codex.app）
	return exec.CommandContext(ctx, "/usr/bin/open", "-b", macOfficialCodexBundleID).Start()
}

// LaunchInstallerFile 自动挂载并打开下载好的官方 .dmg 离线安装包，同时激活访达（Finder）将其强行置顶到屏幕最前，
// 避免 DMG 已挂载过或窗口被挡在后面导致用户以为没有弹出。
func LaunchInstallerFile(ctx context.Context, pkgPath string) error {
	if _, err := os.Stat(pkgPath); err != nil {
		return fmt.Errorf("未找到离线安装包: %s", pkgPath)
	}
	_ = exec.CommandContext(ctx, "/usr/bin/xattr", "-d", "com.apple.quarantine", pkgPath).Run()

	if strings.HasSuffix(strings.ToLower(pkgPath), ".dmg") {
		if out, err := exec.CommandContext(ctx, "/usr/bin/hdiutil", "attach", "-noverify", "-plist", pkgPath).Output(); err == nil {
			if vol := parseDarwinDMGMountPoint(out); vol != "" {
				if oerr := exec.CommandContext(ctx, "/usr/bin/open", vol).Run(); oerr == nil {
					_ = exec.CommandContext(ctx, "/usr/bin/osascript", "-e", `tell application "Finder" to activate`).Run()
					return nil
				}
			}
		}
	}

	if err := exec.CommandContext(ctx, "/usr/bin/open", pkgPath).Run(); err != nil {
		// 兜底在访达中高亮显示下载好的安装包，方便用户直接双击
		_ = exec.CommandContext(ctx, "/usr/bin/open", "-R", pkgPath).Run()
		_ = exec.CommandContext(ctx, "/usr/bin/osascript", "-e", `tell application "Finder" to activate`).Run()
		return err
	}
	_ = exec.CommandContext(ctx, "/usr/bin/osascript", "-e", `tell application "Finder" to activate`).Run()
	return nil
}

// ScanAllCodexInstallations 扫描 macOS 上全部已安装的官方 Codex（兼容新版 ChatGPT.app 与旧版 Codex.app）、
// 其他第三方变体 .app 以及全局命令行 CLI；普通版 ChatGPT（com.openai.chat）会被精确跳过。
func ScanAllCodexInstallations(ctx context.Context) []InstalledCodexItem {
	out := make([]InstalledCodexItem, 0, 4)
	seenPaths := make(map[string]struct{})
	reader := convertPlistToXML(ctx)

	addApp := func(info macAppInfo) {
		clean := filepath.Clean(info.Path)
		if _, dup := seenPaths[clean]; dup {
			return
		}
		seenPaths[clean] = struct{}{}
		kind := "其他/第三方 macOS 应用"
		if info.IsOfficial {
			kind = "macOS 官方原版应用"
		}
		out = append(out, InstalledCodexItem{
			Name:       formatMacCodexDisplayName(info),
			Version:    info.Version,
			Kind:       kind,
			Identifier: clean,
			Location:   clean,
			IsOfficial: info.IsOfficial,
		})
	}

	for _, dir := range macAppSearchDirs() {
		entries, err := os.ReadDir(dir)
		if err != nil {
			continue
		}
		for _, e := range entries {
			if !isMacCandidateAppFilename(e.Name()) {
				continue
			}
			if info, ok := inspectMacAppBundle(filepath.Join(dir, e.Name()), reader); ok && info.IsCodexRelated {
				addApp(info)
			}
		}
	}

	// 补充 Spotlight 索引里发现的官方 com.openai.codex（若装在标准应用程序目录以外）
	for _, info := range findSpotlightOfficialCodexApps(ctx) {
		addApp(info)
	}

	if p := findDarwinGlobalCodexCLI(); p != "" {
		out = append(out, InstalledCodexItem{
			Name:       "codex CLI",
			Kind:       "命令行 CLI 版",
			Identifier: p,
			Location:   p,
			IsOfficial: false,
		})
	}
	return out
}

// UninstallAllCodex 彻底卸载 macOS 上全部 Codex 应用（含新版 ChatGPT.app com.openai.codex）、CLI 与缓存目录。
func UninstallAllCodex(ctx context.Context, deepClean bool) (*UninstallReport, error) {
	report := &UninstallReport{
		RemovedItems: make([]string, 0, 8),
		Warnings:     make([]string, 0, 4),
	}
	_ = StopRunningCodex(ctx)

	for _, it := range ScanAllCodexInstallations(ctx) {
		if strings.HasSuffix(strings.ToLower(it.Location), ".app") {
			if err := os.RemoveAll(it.Location); err != nil {
				report.Warnings = append(report.Warnings, fmt.Sprintf("未能直接删除 %s（可拖到废纸篓）: %v", it.Location, err))
			} else {
				report.RemovedItems = append(report.RemovedItems, fmt.Sprintf("已卸载应用: %s %s", it.Name, it.Version))
			}
		} else if it.Kind == "命令行 CLI 版" {
			_ = exec.CommandContext(ctx, "npm", "uninstall", "-g", "@openai/codex").Run()
			_ = exec.CommandContext(ctx, "pnpm", "remove", "-g", "@openai/codex").Run()
			report.RemovedItems = append(report.RemovedItems, "已尝试清理全局 CLI: "+it.Location)
		}
	}

	home := os.Getenv("HOME")
	if home == "" {
		home, _ = os.UserHomeDir()
	}
	if home != "" {
		cachePatterns := []string{
			filepath.Join(home, "Library", "Application Support", "Codex"),
			filepath.Join(home, "Library", "Application Support", "com.openai.codex"),
			filepath.Join(home, "Library", "Logs", "Codex"),
			filepath.Join(home, "Library", "Caches", "com.openai.codex*"),
			filepath.Join(home, "Library", "Preferences", "com.openai.codex*.plist"),
			filepath.Join(home, "Library", "Saved Application State", "com.openai.codex*"),
			filepath.Join(home, "Library", "WebKit", "com.openai.codex*"),
		}
		for _, pat := range cachePatterns {
			matches, _ := filepath.Glob(pat)
			for _, m := range matches {
				if err := os.RemoveAll(m); err == nil {
					report.RemovedItems = append(report.RemovedItems, "已清理缓存: "+filepath.Base(m))
				}
			}
		}
	}

	if deepClean {
		rem, warn := CleanUserCodexData(true)
		report.RemovedItems = append(report.RemovedItems, rem...)
		report.Warnings = append(report.Warnings, warn...)
	}

	report.Remaining = ScanAllCodexInstallations(ctx)
	return report, nil
}
