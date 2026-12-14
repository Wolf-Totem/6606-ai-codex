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

const (
	createNewProcessGroup = 0x00000200
	createNoWindow        = 0x08000000
)

// CleanupLeftoverFiles 每次启动时顺手清理上次自动更新遗留的 .old / .new 临时文件，保持软件目录干净。
func CleanupLeftoverFiles() {
	currentExe, err := os.Executable()
	if err != nil || currentExe == "" {
		return
	}
	if resolved, rerr := filepath.EvalSymlinks(currentExe); rerr == nil && resolved != "" {
		currentExe = resolved
	}
	_ = os.Remove(currentExe + ".old")
	_ = os.Remove(currentExe + ".new")
}

// swapRunningExeAtomically 利用 Windows NTFS 允许原地重命名运行中 exe 的特性，
// 在纯 Go 内完成「旧版 -> .old，新版 -> 原路径」的原子切换：
// 绝不依赖外部脚本做文件替换，且天然兼容括号 (4)、方括号 [1]、空格与中文路径，不留 .new 残留。
func swapRunningExeAtomically(currentExe, stageExe string) (oldBackupPath string, err error) {
	exeDir := filepath.Dir(currentExe)
	stagedBeside := currentExe + ".new"
	oldBackupPath = currentExe + ".old"

	rawBytes, err := os.ReadFile(stageExe)
	if err != nil {
		return "", fmt.Errorf("读取新版本程序失败: %w", err)
	}
	if err := os.WriteFile(stagedBeside, rawBytes, 0o755); err != nil {
		return "", fmt.Errorf("当前目录（%s）没有写入权限，无法自动覆盖更新。请把软件放到桌面或 D 盘后再试，或手动打开已下载的新版：%s", exeDir, stageExe)
	}

	// 先清理可能残留的更早 .old 文件（如果恰好被占用则换一个带 PID 的临时旧名，绝不阻断更新）
	if _, serr := os.Stat(oldBackupPath); serr == nil {
		if rerr := os.Remove(oldBackupPath); rerr != nil {
			oldBackupPath = fmt.Sprintf("%s.%d.old", currentExe, os.Getpid())
		}
	}

	// 步骤 1：把当前运行中的旧版 exe 原地改名为 .old（Windows 支持重命名运行中的可执行文件）
	if err := os.Rename(currentExe, oldBackupPath); err != nil {
		_ = os.Remove(stagedBeside)
		return "", fmt.Errorf("替换旧程序失败（可能被杀毒软件锁定或目录只读）: %w", err)
	}

	// 步骤 2：立即把新版本 .new 原地改名为原程序名（此时原文件名已经是最新版本，.new 已消失）
	if err := os.Rename(stagedBeside, currentExe); err != nil {
		// 发生异常立刻把旧程序改回原名，保证软件完好无损
		_ = os.Rename(oldBackupPath, currentExe)
		_ = os.Remove(stagedBeside)
		return "", fmt.Errorf("写入新版本主程序失败（已自动回滚旧版）: %w", err)
	}

	return oldBackupPath, nil
}

// buildRelaunchPSScript 生成更新后的重启与清理脚本（所有文件操作严格使用 -LiteralPath，兼容括号/方括号/空格/中文路径）。
func buildRelaunchPSScript(oldPID int, targetExe, oldBackupExe string) string {
	return fmt.Sprintf(`$ErrorActionPreference = 'SilentlyContinue'
$oldPid = %d
$target = %s
$bakExe = %s
$workDir = [System.IO.Path]::GetDirectoryName($target)

# 1. 等待旧进程彻底退出，彻底释放 SingleInstanceLock 单实例互斥锁
for ($i = 0; $i -lt 30; $i++) {
  if (-not (Get-Process -Id $oldPid -ErrorAction SilentlyContinue)) { break }
  Start-Sleep -Milliseconds 200
}
# 若超过 6 秒旧进程仍卡住未退，主动结束旧进程以防阻塞新版本启动
if (Get-Process -Id $oldPid -ErrorAction SilentlyContinue) {
  Stop-Process -Id $oldPid -Force -ErrorAction SilentlyContinue
  Start-Sleep -Milliseconds 500
}

# 额外等待 Windows 释放命名管道与文件句柄
Start-Sleep -Milliseconds 600

# 2. 删除旧版备份文件（严格使用 -LiteralPath，兼容 CodexLauncher(4).exe 等特殊字符）
for ($r = 0; $r -lt 15; $r++) {
  if (-not (Test-Path -LiteralPath $bakExe)) { break }
  Remove-Item -LiteralPath $bakExe -Force -ErrorAction SilentlyContinue
  if (-not (Test-Path -LiteralPath $bakExe)) { break }
  Start-Sleep -Milliseconds 250
}

# 3. 启动已经原地替换为最新版的主程序（使用 .NET ProcessStartInfo + ShellExecuteExW，彻底绕开 PowerShell 通配符与括号/方括号/中文路径解析坑）
if ([System.IO.File]::Exists($target)) {
  $psi = New-Object System.Diagnostics.ProcessStartInfo
  $psi.FileName = $target
  $psi.WorkingDirectory = $workDir
  $psi.UseShellExecute = $true
  [System.Diagnostics.Process]::Start($psi) | Out-Null
}

# 4. 清理临时脚本与下载残留
Start-Sleep -Seconds 2
if (Test-Path -LiteralPath $bakExe) {
  Remove-Item -LiteralPath $bakExe -Force -ErrorAction SilentlyContinue
}
Remove-Item -LiteralPath $PSCommandPath -Force -ErrorAction SilentlyContinue
`, oldPID, psSingleQuote(targetExe), psSingleQuote(oldBackupExe))
}

// ApplyDownloadedUpdate 在 Windows 上原地原子替换为新版本 exe（zip 仅提取主程序，绝不覆盖 site.json），
// 启动后台脚本等旧进程退出并释放单实例锁后，删除 .old 备份并自动打开新版主程序。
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

	// 纯 Go 原地原子替换：立刻把新版换到原路径，不留 .new 残留！
	oldBackupPath, err := swapRunningExeAtomically(currentExe, stageExe)
	if err != nil {
		return false, "", err
	}

	pid := os.Getpid()
	psScriptPath := filepath.Join(os.TempDir(), fmt.Sprintf("6606codex-relaunch-%d.ps1", pid))
	psContent := buildRelaunchPSScript(pid, currentExe, oldBackupPath)

	// 写入 UTF-8 BOM 以确保 Windows PowerShell 5.1 正确解析中文路径
	bom := []byte{0xEF, 0xBB, 0xBF}
	if err := os.WriteFile(psScriptPath, append(bom, []byte(psContent)...), 0o600); err != nil {
		// 即使脚本写入失败，主程序也已经替换成功；提示用户重开即可
		return true, "新版本已覆盖安装完成！请重新双击打开程序即可使用最新版本。", nil
	}

	psExe := filepath.Join(os.Getenv("SystemRoot"), `System32\WindowsPowerShell\v1.0\powershell.exe`)
	cmd := exec.Command(psExe, "-NoLogo", "-NoProfile", "-ExecutionPolicy", "Bypass", "-File", psScriptPath)
	cmd.SysProcAttr = &syscall.SysProcAttr{
		HideWindow:    true,
		CreationFlags: createNewProcessGroup | createNoWindow,
	}
	if err := cmd.Start(); err != nil {
		_ = os.Remove(psScriptPath)
		return true, "新版本已覆盖安装完成！请重新双击打开程序即可使用最新版本。", nil
	}
	return true, "新版本已原地覆盖完成，正在自动重启打开新版本（您的所有密钥与 site.json 配置均完整保留）...", nil
}

func psSingleQuote(s string) string {
	return "'" + strings.ReplaceAll(s, "'", "''") + "'"
}
