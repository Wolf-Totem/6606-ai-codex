$ErrorActionPreference = "Stop"

$Root = Split-Path -Parent $PSScriptRoot
Set-Location $Root

$Env:PATH = "$Env:USERPROFILE\go\bin;$Env:PATH"
$BinDir = Join-Path $Root "internal\assets\bin"
New-Item -ItemType Directory -Force -Path $BinDir | Out-Null

# 若旧版预览窗口仍开着（含右下角托盘驻留），先自动关闭以免占用 build\bin\*
Get-Process -Name "6606Codex","CodexLauncher","CodexAgent" -ErrorAction SilentlyContinue | Stop-Process -Force -ErrorAction SilentlyContinue
Start-Sleep -Milliseconds 300

Write-Host "[1/4] 编译加密取 Key 组件 cwj-auth.exe ..." -ForegroundColor Cyan
$Env:CGO_ENABLED = "0"
$Env:GOOS = "windows"
$Env:GOARCH = "amd64"
go build -trimpath -ldflags="-s -w" -o (Join-Path $BinDir "cwj-auth.exe") .\cmd\cwj-auth
if ($LASTEXITCODE -ne 0) { exit $LASTEXITCODE }

Write-Host "[2/4] 编译生图与生视频 MCP 服务 cwj-media-mcp.exe ..." -ForegroundColor Cyan
go build -trimpath -ldflags="-s -w" -o (Join-Path $BinDir "cwj-media-mcp.exe") .\cmd\cwj-media-mcp
if ($LASTEXITCODE -ne 0) { exit $LASTEXITCODE }

Write-Host "[3/4] 编译全中文前端界面 ..." -ForegroundColor Cyan
Push-Location (Join-Path $Root "frontend")
pnpm install --frozen-lockfile 2>$null; if ($LASTEXITCODE -ne 0) { pnpm install }
pnpm run build
if ($LASTEXITCODE -ne 0) { Pop-Location; exit $LASTEXITCODE }
Pop-Location

$AppVer = if ($Env:APP_VERSION) { $Env:APP_VERSION.TrimStart('v') } else { ((Get-Content (Join-Path $Root "wails.json") -Raw) | ConvertFrom-Json).info.productVersion }
Write-Host "[4/4] 打包单文件 Windows 桌面程序 6606Codex.exe (v$AppVer) ..." -ForegroundColor Cyan
wails build -clean -platform windows/amd64 -s -trimpath -ldflags="-s -w -X main.appVersion=$AppVer"
if ($LASTEXITCODE -ne 0) { exit $LASTEXITCODE }

$OutExe = Join-Path $Root "build\bin\6606Codex.exe"
$Info = Get-Item $OutExe
Write-Host ""
Write-Host "打包完成: $OutExe ($([math]::Round($Info.Length / 1MB, 2)) MB)" -ForegroundColor Green
Write-Host "如需制作离线完整包，把官方原版 ChatGPT-x64.msix 与 6606Codex.exe 放在同一文件夹一起压缩即可。" -ForegroundColor Yellow
