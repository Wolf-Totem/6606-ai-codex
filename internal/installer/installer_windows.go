//go:build windows

package installer

import (
	"context"
	"encoding/base64"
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
	// 强制无 BOM UTF-8 输出（try/catch 保护避免无控制台 GUI 进程报句柄无效）
	utf8Prefix := "try { [Console]::OutputEncoding=[System.Text.UTF8Encoding]::new($false) } catch {}; $OutputEncoding=[System.Text.UTF8Encoding]::new($false);\n"
	cmd := exec.CommandContext(ctx, ps, "-NoLogo", "-NoProfile", "-NonInteractive", "-Command", utf8Prefix+script)
	cmd.SysProcAttr = &syscall.SysProcAttr{HideWindow: true}
	return cmd
}

func decodeBase64UTF8(raw []byte) []byte {
	s := strings.TrimSpace(string(raw))
	if s == "" {
		return nil
	}
	if b, err := base64.StdEncoding.DecodeString(s); err == nil {
		return b
	}
	return raw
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
	// 阶段 1：先向 Codex.exe 主窗口发送正常关闭信号（避免直接强杀触发 Electron/Windows 重启保护导致“越关越重启”）
	gracefulScript := `
$procs = Get-CimInstance Win32_Process -ErrorAction SilentlyContinue | Where-Object {
  $_.ProcessId -ne $PID -and
  $_.Name -ieq 'Codex.exe' -and ($_.ExecutablePath -match 'OpenAI\.Codex' -or $_.ExecutablePath -match 'WindowsApps')
}
foreach ($p in $procs) {
  try {
    $gp = Get-Process -Id $p.ProcessId -ErrorAction SilentlyContinue
    if ($gp -and $gp.MainWindowHandle -ne 0) { $null = $gp.CloseMainWindow() }
  } catch {}
}
$global:LASTEXITCODE = 0
exit 0
`
	_ = hiddenPowerShell(ctx, gracefulScript).Run()

	// 等待最多 2.5 秒让 Electron 正常退场并顺带关闭子进程，随后彻底清理所有 Codex 后台/数据库占用进程
	waitScript := `
function Get-CodexTargetProcs {
  @(Get-CimInstance Win32_Process -ErrorAction SilentlyContinue | Where-Object {
    if ($_.ProcessId -eq $PID) { return $false }
    $n = [string]$_.Name
    $ep = [string]$_.ExecutablePath
    $cl = [string]$_.CommandLine
    if ($n -imatch '6606Codex|CodexLauncher|CodexAgent|cwj-' -or $ep -imatch '6606Codex|CodexLauncher|CodexAgent') {
      return $false
    }
    return (
      ($n -imatch '^codex(\.exe|-.*\.exe)?$') -or
      ($ep -imatch 'OpenAI\.Codex|Programs\\Codex|AppData\\Local\\Codex|\\\.codex\\') -or
      ($cl -imatch 'OpenAI\.Codex|codex-app-server|codex\.db')
    )
  })
}

for ($i = 0; $i -lt 10; $i++) {
  $alive = Get-CodexTargetProcs
  if ($alive.Count -eq 0) { $global:LASTEXITCODE = 0; exit 0 }
  Start-Sleep -Milliseconds 250
}

# 阶段 2：若仍有残留进程（如后台托盘/沙箱守护/codex-app-server 占着 sqlite\codex.db），按进程树彻底终止
foreach ($img in @('Codex.exe', 'codex.exe', 'codex-app-server.exe', 'codex-windows-sandbox-server.exe', 'codex-code-mode-host.exe', 'codex-command-runner.exe')) {
  try {
    Start-Process -FilePath "$env:SystemRoot\System32\taskkill.exe" -ArgumentList '/F','/T','/IM',$img -WindowStyle Hidden -Wait -ErrorAction SilentlyContinue
  } catch {}
}
for ($i = 0; $i -lt 14; $i++) {
  $alive = Get-CodexTargetProcs
  if ($alive.Count -eq 0) {
    Start-Sleep -Milliseconds 350
    $global:LASTEXITCODE = 0
    exit 0
  }
  foreach ($p in $alive) {
    try {
      Start-Process -FilePath "$env:SystemRoot\System32\taskkill.exe" -ArgumentList '/F','/T','/PID',"$($p.ProcessId)" -WindowStyle Hidden -Wait -ErrorAction SilentlyContinue
    } catch {}
  }
  Start-Sleep -Milliseconds 250
}
$global:LASTEXITCODE = 0
exit 0
`
	_ = hiddenPowerShell(ctx, waitScript).Run()
	return nil
}

// InstallOrUpdateViaWinget 通过 Windows 内置 winget 直接从微软商店安装或升级官方最新 Codex（无需第三方离线包）。
func InstallOrUpdateViaWinget(ctx context.Context) (string, error) {
	wingetPath, err := exec.LookPath("winget.exe")
	if err != nil {
		return "", errors.New("当前电脑未检测到 winget 工具，请使用「打开微软商店安装」或下载离线安装包安装")
	}
	cmd := exec.CommandContext(ctx, wingetPath, "install", "--id", winStoreProductID, "--source", "msstore", "--accept-package-agreements", "--accept-source-agreements")
	cmd.SysProcAttr = &syscall.SysProcAttr{HideWindow: true}
	out, err := cmd.CombinedOutput()
	if err != nil {
		txt := strings.TrimSpace(string(out))
		if strings.Contains(strings.ToLower(txt), "already installed") || strings.Contains(txt, "已安装") {
			return "官方原版 Codex 已是最新版本。", nil
		}
		return "", fmt.Errorf("通过微软商店 winget 安装/更新失败，可改点「官方商店」手动点安装。详情: %s", txt)
	}
	after := Detect(ctx)
	return fmt.Sprintf("已通过微软商店安装/更新官方原版 Codex（当前版本 %s）。", after.Version), nil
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

// ScanAllCodexInstallations 全面扫描 Windows 上全部已安装的 Codex（官方商店版、其他发布者/魔改版、CodexPrimaryRuntime 运行库、传统桌面安装版、npm/pnpm CLI 版）。
func ScanAllCodexInstallations(ctx context.Context) []InstalledCodexItem {
	script := `
$items = New-Object System.Collections.ArrayList

# 1. All MSIX / AppX Codex packages (official Store + third-party/repacked + OpenAI.CodexPrimaryRuntime)
Get-AppxPackage -ErrorAction SilentlyContinue | Where-Object {
  $_.Name -like '*Codex*' -or $_.PackageFamilyName -like '*Codex*'
} | ForEach-Object {
  $isOff = ($_.PackageFamilyName -eq 'OpenAI.Codex_2p2nqsd0c76g0')
  $kindCode = if ($isOff) { 'official' } elseif ($_.Name -like '*PrimaryRuntime*') { 'runtime' } else { 'third_party_msix' }
  $null = $items.Add([ordered]@{
    name        = [string]$_.Name
    version     = [string]$_.Version
    kind        = $kindCode
    identifier  = [string]$_.PackageFullName
    location    = [string]$_.InstallLocation
    is_official = $isOff
  })
}

# 2. Classic desktop installers from Uninstall registry (exclude our launcher/manager & audio/video codecs)
$regPaths = @(
  'HKCU:\Software\Microsoft\Windows\CurrentVersion\Uninstall\*',
  'HKLM:\Software\Microsoft\Windows\CurrentVersion\Uninstall\*',
  'HKLM:\Software\WOW6432Node\Microsoft\Windows\CurrentVersion\Uninstall\*'
)
Get-ItemProperty $regPaths -ErrorAction SilentlyContinue | Where-Object {
  $dn = [string]$_.DisplayName
  $dn -match '(?i)\bCodex\b' -and $dn -notmatch '6606|CodexLauncher|CodexAgent' -and $dn -notlike '*管家*' -and $dn -notlike '*启动器*'
} | ForEach-Object {
  $uStr = if ($_.QuietUninstallString) { [string]$_.QuietUninstallString } else { [string]$_.UninstallString }
  $null = $items.Add([ordered]@{
    name        = [string]$_.DisplayName
    version     = [string]$_.DisplayVersion
    kind        = 'desktop_installer'
    identifier  = $uStr
    location    = [string]$_.InstallLocation
    is_official = $false
  })
}

# 3. Standalone portable / third-party install folders (only flag if actual executable exists; skip Store app's pure data/cache dir AppData\Local\Codex)
foreach ($dir in @(
  (Join-Path $env:LOCALAPPDATA 'Programs\Codex'),
  (Join-Path $env:LOCALAPPDATA 'Codex'),
  (Join-Path $env:ProgramFiles 'Codex')
)) {
  if (Test-Path $dir) {
    $hasExe = $false
    try {
      $exes = @(Get-ChildItem -Path $dir -Depth 2 -Filter '*.exe' -File -ErrorAction SilentlyContinue | Where-Object {
        $_.Name -imatch '^(Codex|codex|Update|Uninstall.*)\.exe$'
      })
      if ($exes.Count -gt 0) { $hasExe = $true }
    } catch {}
    if ($hasExe) {
      $null = $items.Add([ordered]@{
        name        = "Codex ($(Split-Path -Leaf $dir))"
        version     = ''
        kind        = 'local_dir'
        identifier  = $dir
        location    = $dir
        is_official = $false
      })
    }
  }
}

# 4. Global CLI codex outside WindowsApps official package
Get-Command codex -All -ErrorAction SilentlyContinue | Where-Object {
  $_.Source -and $_.Source -notmatch 'WindowsApps\\OpenAI\.Codex'
} | ForEach-Object {
  $null = $items.Add([ordered]@{
    name        = 'codex CLI'
    version     = ''
    kind        = 'cli'
    identifier  = [string]$_.Source
    location    = [string]$_.Source
    is_official = $false
  })
}

$json = if ($items.Count -eq 0) { '[]' } else { ConvertTo-Json -InputObject @($items) -Compress }
[Convert]::ToBase64String([System.Text.Encoding]::UTF8.GetBytes($json))
`
	out, err := hiddenPowerShell(ctx, script).Output()
	if err != nil {
		return nil
	}
	txt := strings.TrimPrefix(strings.TrimSpace(string(decodeBase64UTF8(out))), "\uFEFF")
	if txt == "" || txt == "null" {
		return nil
	}
	var list []InstalledCodexItem
	if err := json.Unmarshal([]byte(txt), &list); err != nil {
		var single InstalledCodexItem
		if json.Unmarshal([]byte(txt), &single) == nil && single.Name != "" {
			list = []InstalledCodexItem{single}
		} else {
			return nil
		}
	}
	for i := range list {
		list[i].Kind = mapWindowsKindLabel(list[i].Kind)
	}
	return list
}

func mapWindowsKindLabel(code string) string {
	switch code {
	case "official":
		return "微软商店官方版"
	case "runtime":
		return "其他版本运行库 (Runtime)"
	case "third_party_msix":
		return "其他/第三方 MSIX 版"
	case "desktop_installer":
		return "传统桌面安装版"
	case "local_dir":
		return "独立目录版/残留目录"
	case "cli":
		return "命令行 CLI 版"
	default:
		return code
	}
}

// UninstallAllCodex 彻底卸载 Windows 上全部版本的 Codex（官方版、第三方魔改版、历史运行库、传统安装版、CLI 及缓存目录）。
func UninstallAllCodex(ctx context.Context, deepClean bool) (*UninstallReport, error) {
	report := &UninstallReport{
		RemovedItems: make([]string, 0, 8),
		Warnings:     make([]string, 0, 4),
	}

	// 1. 先彻底结束全部 Codex 相关进程（严格排除本软件 6606Codex / CodexLauncher）
	_ = StopRunningCodex(ctx)

	psScript := `
$ErrorActionPreference = 'Continue'
$removed = New-Object System.Collections.ArrayList
$warnings = New-Object System.Collections.ArrayList

function Remove-DirWithRetry {
  param([string]$TargetDir, [int]$Attempts = 5)
  for ($a = 1; $a -le $Attempts; $a++) {
    if (-not (Test-Path $TargetDir)) { return $null }
    try {
      Remove-Item -LiteralPath $TargetDir -Recurse -Force -ErrorAction Stop
      if (-not (Test-Path $TargetDir)) { return $null }
    } catch {
      if ($a -eq $Attempts) { return $_.Exception.Message }
    }
    Start-Sleep -Milliseconds 400
  }
  if (Test-Path $TargetDir) { return '目录仍被占用，重启电脑后可彻底清除' }
  return $null
}

# 兜底清理任何仍活着的非本软件 Codex 进程（含 codex-app-server、子进程与占用 sqlite\codex.db 的进程）
for ($round = 0; $round -lt 6; $round++) {
  $procs = @(Get-CimInstance Win32_Process -ErrorAction SilentlyContinue | Where-Object {
    if ($_.ProcessId -eq $PID) { return $false }
    $n = [string]$_.Name
    $ep = [string]$_.ExecutablePath
    $cl = [string]$_.CommandLine
    if ($n -imatch '6606Codex|CodexLauncher|CodexAgent|cwj-' -or $ep -imatch '6606Codex|CodexLauncher|CodexAgent') {
      return $false
    }
    return (
      ($n -imatch '^codex(\.exe|-.*\.exe)?$') -or
      ($ep -imatch 'OpenAI\.Codex|Programs\\Codex|AppData\\Local\\Codex|\\\.codex\\') -or
      ($cl -imatch 'OpenAI\.Codex|codex-app-server|codex\.db')
    )
  })
  if ($procs.Count -eq 0) { break }
  foreach ($proc in $procs) {
    try {
      Start-Process -FilePath "$env:SystemRoot\System32\taskkill.exe" -ArgumentList '/F','/T','/PID',"$($proc.ProcessId)" -WindowStyle Hidden -Wait -ErrorAction SilentlyContinue
    } catch {}
  }
  Start-Sleep -Milliseconds 350
}
Start-Sleep -Milliseconds 400

# 2. 卸载全部 AppX / MSIX Codex 包（包括官方版、其他发布者版、所有 CodexPrimaryRuntime 运行库）
$pkgs = @(Get-AppxPackage -ErrorAction SilentlyContinue | Where-Object {
  $_.Name -like '*Codex*' -or $_.PackageFamilyName -like '*Codex*'
})
foreach ($p in $pkgs) {
  $uninstalled = $false
  $lastErr = ''
  for ($try = 1; $try -le 2; $try++) {
    try {
      Remove-AppxPackage -Package $p.PackageFullName -ErrorAction Stop
      $uninstalled = $true
      break
    } catch {
      $msg = [string]$_.Exception.Message
      if ($msg -match '0x80073CF1') {
        $uninstalled = $true
        break
      }
      $lastErr = $msg
      Start-Sleep -Milliseconds 600
    }
  }
  if ($uninstalled) {
    $null = $removed.Add("已卸载应用包: $($p.Name) v$($p.Version)")
  } else {
    $null = $warnings.Add("卸载应用包 $($p.Name) 遇到提示: $lastErr")
  }
}

# 3. 卸载传统桌面安装版（注册表卸载项）
$regPaths = @(
  'HKCU:\Software\Microsoft\Windows\CurrentVersion\Uninstall\*',
  'HKLM:\Software\Microsoft\Windows\CurrentVersion\Uninstall\*',
  'HKLM:\Software\WOW6432Node\Microsoft\Windows\CurrentVersion\Uninstall\*'
)
Get-ItemProperty $regPaths -ErrorAction SilentlyContinue | Where-Object {
  $dn = [string]$_.DisplayName
  $dn -match '(?i)\bCodex\b' -and $dn -notmatch '6606|管家|启动器|CodexLauncher|CodexAgent'
} | ForEach-Object {
  $dn = [string]$_.DisplayName
  $cmdStr = if ($_.QuietUninstallString) { [string]$_.QuietUninstallString } else { [string]$_.UninstallString }
  if ($cmdStr) {
    try {
      if ($cmdStr -match '(?i)msiexec') {
        $guid = [regex]::Match($cmdStr, '\{[0-9A-Fa-f-]+\}').Value
        if ($guid) {
          Start-Process -FilePath 'msiexec.exe' -ArgumentList '/x', $guid, '/qn', '/norestart' -WindowStyle Hidden -Wait -ErrorAction Stop
          $null = $removed.Add("已卸载传统安装版: $dn")
        }
      } else {
        $exe = ''
        $uninstArgs = ''
        if ($cmdStr.StartsWith('"')) {
          $idx = $cmdStr.IndexOf('"', 1)
          if ($idx -gt 1) {
            $exe = $cmdStr.Substring(1, $idx - 1)
            $uninstArgs = $cmdStr.Substring($idx + 1).Trim()
          }
        } else {
          $parts = $cmdStr.Split(' ', 2)
          $exe = $parts[0]
          if ($parts.Length -gt 1) { $uninstArgs = $parts[1] }
        }
        if ($exe -and (Test-Path $exe)) {
          if ($uninstArgs -notmatch '(?i)/S|--silent|/quiet|/qn') {
            $uninstArgs = ($uninstArgs + ' /S').Trim()
          }
          if ($uninstArgs) {
            Start-Process -FilePath $exe -ArgumentList $uninstArgs -WindowStyle Hidden -Wait -ErrorAction Stop
          } else {
            Start-Process -FilePath $exe -WindowStyle Hidden -Wait -ErrorAction Stop
          }
          $null = $removed.Add("已卸载传统安装版: $dn")
        }
      }
    } catch {
      $null = $warnings.Add("卸载 $dn 时需要人工确认或失败: $($_.Exception.Message)")
    }
  }
}

# 4. 卸载全局 npm / pnpm 安装的 @openai/codex CLI（如有）
$cliFound = @(Get-Command codex -All -ErrorAction SilentlyContinue | Where-Object { $_.Source -and $_.Source -notmatch 'WindowsApps\\OpenAI\.Codex' })
if ($cliFound.Count -gt 0) {
  if (Get-Command npm -ErrorAction SilentlyContinue) {
    try {
      $null = & npm uninstall -g @openai/codex 2>&1
      $null = $removed.Add('已尝试清理全局 npm @openai/codex')
    } catch {}
  }
  if (Get-Command pnpm -ErrorAction SilentlyContinue) {
    try {
      $null = & pnpm remove -g @openai/codex 2>&1
      $null = $removed.Add('已尝试清理全局 pnpm @openai/codex')
    } catch {}
  }
}

# 5. 清理微软商店包数据目录、桌面端缓存和常见独立安装目录残留（带重试防文件锁）
Get-ChildItem "$env:LOCALAPPDATA\Packages" -Filter '*Codex*' -ErrorAction SilentlyContinue | ForEach-Object {
  $rmErr = Remove-DirWithRetry -TargetDir $_.FullName -Attempts 4
  if (-not $rmErr) {
    $null = $removed.Add("已清理包缓存目录: $($_.Name)")
  } else {
    $null = $warnings.Add("未能完全清理目录 $($_.Name): $rmErr")
  }
}

foreach ($dir in @(
  (Join-Path $env:LOCALAPPDATA 'Programs\Codex'),
  (Join-Path $env:LOCALAPPDATA 'Codex'),
  (Join-Path $env:APPDATA 'Codex'),
  (Join-Path $env:LOCALAPPDATA 'codex-updater')
)) {
  if (Test-Path $dir) {
    $rmErr = Remove-DirWithRetry -TargetDir $dir -Attempts 5
    if (-not $rmErr) {
      $null = $removed.Add("已清理残留目录: $dir")
    } else {
      $null = $warnings.Add("未能清理目录 $dir: $rmErr")
    }
  }
}

$global:LASTEXITCODE = 0
$json = ([ordered]@{ removed = @($removed); warnings = @($warnings) } | ConvertTo-Json -Compress)
[Convert]::ToBase64String([System.Text.Encoding]::UTF8.GetBytes($json))
exit 0
`
	cmd := hiddenPowerShell(ctx, psScript)
	var stderrBuf strings.Builder
	cmd.Stderr = &stderrBuf
	out, err := cmd.Output()
	parsedOK := false
	if len(out) > 0 {
		var parsed struct {
			Removed  []string `json:"removed"`
			Warnings []string `json:"warnings"`
		}
		if json.Unmarshal(decodeBase64UTF8(out), &parsed) == nil {
			report.RemovedItems = append(report.RemovedItems, parsed.Removed...)
			report.Warnings = append(report.Warnings, parsed.Warnings...)
			parsedOK = true
		}
	}
	if err != nil && !parsedOK {
		detail := strings.TrimSpace(stderrBuf.String())
		if detail != "" {
			report.Warnings = append(report.Warnings, "卸载脚本执行遇到异常: "+err.Error()+"（"+detail+"）")
		} else {
			report.Warnings = append(report.Warnings, "卸载脚本执行遇到异常: "+err.Error())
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
