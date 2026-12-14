//go:build windows

package updater

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"syscall"
)

// ApplyDownloadedUpdate 在 Windows 上准备新版本 exe（zip 仅提取主程序，绝不覆盖 site.json），
// 启动后台自替换脚本：等当前进程退出 -> 原子替换原路径 exe -> 自动重新打开新版本。
// 返回 needQuit=true 表示调用方应立即退出自身以完成替换。
func ApplyDownloadedUpdate(downloadedPath string) (needQuit bool, message string, err error) {
	currentExe, err := os.Executable()
	if err != nil {
		return false, "", fmt.Errorf("无法获取当前程序路径: %w", err)
	}
	if resolved, rerr := filepath.EvalSymlinks(currentExe); rerr == nil && resolved != "" {
		currentExe = resolved
	}

	stageExe := downloadedPath
	if strings.HasSuffix(strings.ToLower(downloadedPath), ".zip") {
		extracted := filepath.Join(filepath.Dir(downloadedPath), "new-app-binary.exe")
		if err := extractExeFromZip(downloadedPath, extracted); err != nil {
			return false, "", err
		}
		stageExe = extracted
	}

	if err := verifyPEExecutable(stageExe); err != nil {
		return false, "", err
	}

	// 检查当前程序所在目录是否可写（若放在只读目录如 Program Files 则改由临时目录提示或复制）
	exeDir := filepath.Dir(currentExe)
	stagedBeside := currentExe + ".new"
	rawBytes, err := os.ReadFile(stageExe)
	if err != nil {
		return false, "", fmt.Errorf("读取新版本程序失败: %w", err)
	}
	if err := os.WriteFile(stagedBeside, rawBytes, 0o755); err != nil {
		return false, "", fmt.Errorf("当前目录（%s）没有写入权限，无法自动覆盖更新。请把软件放到桌面或 D 盘后再试，或手动打开已下载的新版：%s", exeDir, downloadedPath)
	}

	pid := os.Getpid()
	psScriptPath := filepath.Join(os.TempDir(), fmt.Sprintf("6606codex-apply-update-%d.ps1", pid))
	psContent := fmt.Sprintf(`$ErrorActionPreference = 'SilentlyContinue'
$oldPid = %d
$target = %s
$newExe = %s
$bakExe = "$target.old"

for ($i = 0; $i -lt 60; $i++) {
  if (-not (Get-Process -Id $oldPid -ErrorAction SilentlyContinue)) { break }
  Start-Sleep -Milliseconds 250
}
Start-Sleep -Milliseconds 400

if (Test-Path $bakExe) { Remove-Item -Force $bakExe }
for ($r = 0; $r -lt 20; $r++) {
  try {
    if (Test-Path $target) { Move-Item -Force $target $bakExe -ErrorAction Stop }
    Move-Item -Force $newExe $target -ErrorAction Stop
    break
  } catch {
    Start-Sleep -Milliseconds 300
  }
}

if (Test-Path $target) {
  Start-Process -FilePath $target -WorkingDirectory (Split-Path -Parent $target)
}
Start-Sleep -Seconds 2
if (Test-Path $bakExe) { Remove-Item -Force $bakExe }
Remove-Item -Force $PSCommandPath
`, pid, psSingleQuote(currentExe), psSingleQuote(stagedBeside))

	// 写入 UTF-8 BOM 以确保 Windows PowerShell 5.1 正确解析中文路径
	bom := []byte{0xEF, 0xBB, 0xBF}
	if err := os.WriteFile(psScriptPath, append(bom, []byte(psContent)...), 0o600); err != nil {
		_ = os.Remove(stagedBeside)
		return false, "", fmt.Errorf("生成更新启动脚本失败: %w", err)
	}

	psExe := filepath.Join(os.Getenv("SystemRoot"), `System32\WindowsPowerShell\v1.0\powershell.exe`)
	cmd := exec.Command(psExe, "-NoLogo", "-NoProfile", "-ExecutionPolicy", "Bypass", "-WindowStyle", "Hidden", "-File", psScriptPath)
	cmd.SysProcAttr = &syscall.SysProcAttr{
		HideWindow:    true,
		CreationFlags: 0x00000008, // DETACHED_PROCESS
	}
	if err := cmd.Start(); err != nil {
		_ = os.Remove(stagedBeside)
		_ = os.Remove(psScriptPath)
		return false, "", fmt.Errorf("启动自动替换进程失败: %w", err)
	}
	return true, "新版本已就绪，程序正在自动重启完成更新（您的所有密钥与 site.json 配置均完整保留）...", nil
}

func psSingleQuote(s string) string {
	return "'" + strings.ReplaceAll(s, "'", "''") + "'"
}
