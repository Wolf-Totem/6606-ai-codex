//go:build windows

package installer

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"syscall"
)

const (
	winPackageFamilyName = "OpenAI.Codex_2p2nqsd0c76g0"
	winStoreProductID    = "9PLM9XGG6VKS"
)

func hiddenPowerShell(ctx context.Context, script string) *exec.Cmd {
	ps := filepath.Join(os.Getenv("SystemRoot"), `System32\WindowsPowerShell\v1.0\powershell.exe`)
	cmd := exec.CommandContext(ctx, ps, "-NoLogo", "-NoProfile", "-NonInteractive", "-Command", script)
	cmd.SysProcAttr = &syscall.SysProcAttr{HideWindow: true}
	return cmd
}

func Detect(ctx context.Context) CodexStatus {
	st := CodexStatus{
		Platform:           "windows",
		OfflinePackagePath: FindOfflinePackage(),
	}

	script := `$a = Get-AppxPackage -Name OpenAI.Codex -ErrorAction SilentlyContinue | Where-Object { $_.PackageFamilyName -eq 'OpenAI.Codex_2p2nqsd0c76g0' } | Select-Object -First 1;
$running = @(Get-Process -Name codex,Codex -ErrorAction SilentlyContinue).Count -gt 0;
$obj = [ordered]@{ installed = ($null -ne $a -and [string]$a.Status -eq 'Ok'); version = if($a){[string]$a.Version}else{''}; install_path = if($a){[string]$a.InstallLocation}else{''}; running = $running };
$obj | ConvertTo-Json -Compress`
	out, err := hiddenPowerShell(ctx, script).Output()
	if err == nil {
		var res struct {
			Installed   bool   `json:"installed"`
			Version     string `json:"version"`
			InstallPath string `json:"install_path"`
			Running     bool   `json:"running"`
		}
		if json.Unmarshal(out, &res) == nil {
			st.Installed = res.Installed
			st.Version = res.Version
			st.InstallPath = res.InstallPath
			st.Running = res.Running
		}
	}

	if st.InstallPath != "" {
		cli := filepath.Join(st.InstallPath, "app", "resources", "codex.exe")
		if _, err := os.Stat(cli); err == nil {
			st.CodexCLIPath = cli
		}
	}
	if st.CodexCLIPath == "" {
		if p, err := exec.LookPath("codex.exe"); err == nil {
			st.CodexCLIPath = p
		}
	}
	return st
}

func FindOfflinePackage() string {
	candidates := []string{"ChatGPT-x64.msix", "Codex-x64.msix", "OpenAI.Codex.msix"}
	for _, dir := range SearchDirsForOfflinePackage() {
		for _, name := range candidates {
			p := filepath.Join(dir, name)
			if fi, err := os.Stat(p); err == nil && !fi.IsDir() && fi.Size() > 10*1024*1024 {
				return p
			}
		}
		entries, err := os.ReadDir(dir)
		if err != nil {
			continue
		}
		for _, e := range entries {
			if e.IsDir() {
				continue
			}
			low := strings.ToLower(e.Name())
			if (strings.HasSuffix(low, ".msix") || strings.HasSuffix(low, ".msixbundle")) &&
				(strings.Contains(low, "codex") || strings.Contains(low, "chatgpt")) {
				p := filepath.Join(dir, e.Name())
				if fi, err := os.Stat(p); err == nil && fi.Size() > 10*1024*1024 {
					return p
				}
			}
		}
	}
	return ""
}

// InstallOfflineIfNeeded 仅在电脑尚未安装官方 Codex 时自动安装离线包（绝不降级已安装版本）。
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
		tmpDst := filepath.Join(os.TempDir(), "6606Codex-Official.msix")
		if err := DownloadFile(ctx, strings.TrimSpace(downloadURL), tmpDst); err != nil {
			return "", err
		}
		pkg = tmpDst
	}
	if pkg == "" {
		return "", errors.New("未找到官方 Codex 离线包（如 ChatGPT-x64.msix）。请把官方 .msix 安装包放到本程序同目录，或点「打开微软商店安装」先安装官方原版。")
	}
	if _, err := os.Stat(pkg); err != nil {
		return "", fmt.Errorf("离线安装包不存在: %s", pkg)
	}

	cmd := hiddenPowerShell(ctx, `$ErrorActionPreference='Stop'; Add-AppxPackage -Path $env:CWJ_MSIX_PATH`)
	cmd.Env = append(os.Environ(), "CWJ_MSIX_PATH="+pkg)
	out, err := cmd.CombinedOutput()
	if err != nil {
		return "", fmt.Errorf("安装官方 Codex 离线包失败，请尝试右键双击原版 .msix 查看系统提示。详情: %s", strings.TrimSpace(string(out)))
	}

	after := Detect(ctx)
	if !after.Installed {
		return "", errors.New("安装命令已结束但系统尚未确认 OpenAI.Codex 就绪，请稍后重试或双击原版 .msix 安装")
	}
	return fmt.Sprintf("官方原版 Codex（版本 %s）已静默安装完成，后续将自动跟随官方更新。", after.Version), nil
}

func OpenStoreInstall(ctx context.Context) error {
	cmd := exec.CommandContext(ctx, "cmd", "/c", "start", "", "ms-windows-store://pdp/?productid="+winStoreProductID)
	cmd.SysProcAttr = &syscall.SysProcAttr{HideWindow: true}
	return cmd.Start()
}

func StopRunningCodex(ctx context.Context) error {
	_ = hiddenPowerShell(ctx, `Get-Process -Name codex,Codex -ErrorAction SilentlyContinue | Stop-Process -Force -ErrorAction SilentlyContinue`).Run()
	return nil
}

func LaunchOfficialCodex(ctx context.Context) error {
	// 通过微软商店包族名直接拉起官方原版 Codex 桌面应用
	cmd := exec.CommandContext(ctx, "explorer.exe", `shell:AppsFolder\`+winPackageFamilyName+`!App`)
	return cmd.Start()
}

// LaunchInstallerFile 自动打开下载好的官方 .msix 离线安装包（弹出微软官方图形安装界面，由用户点击安装）。
func LaunchInstallerFile(ctx context.Context, pkgPath string) error {
	if _, err := os.Stat(pkgPath); err != nil {
		return fmt.Errorf("未找到离线安装包: %s", pkgPath)
	}
	cmd := exec.CommandContext(ctx, "explorer.exe", pkgPath)
	return cmd.Start()
}
