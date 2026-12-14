$ErrorActionPreference = "Stop"

$Root = Split-Path -Parent $PSScriptRoot
Set-Location $Root

$Env:PATH = "$Env:USERPROFILE\go\bin;$Env:PATH"
$BinDir = Join-Path $Root "internal\assets\bin"
New-Item -ItemType Directory -Force -Path $BinDir | Out-Null

# 若旧版预览窗口仍开着，先自动关闭以免占用输出文件
Get-Process -Name "CodexLauncher","CodexAgent" -ErrorAction SilentlyContinue | Stop-Process -Force -ErrorAction SilentlyContinue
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
Write-Host "[4/4] 打包 Windows 版 Codex 启动器 (CodexLauncher.exe v$AppVer) ..." -ForegroundColor Cyan
wails build -platform windows/amd64 -s -trimpath -o CodexLauncher.exe -ldflags="-s -w -X main.buildEdition=agent -X main.appVersion=$AppVer"
if ($LASTEXITCODE -ne 0) { exit $LASTEXITCODE }

$DistDir = Join-Path $Root "build\codex-launcher-windows-x64"
if (Test-Path $DistDir) { Remove-Item -Recurse -Force $DistDir }
New-Item -ItemType Directory -Force -Path $DistDir | Out-Null
Copy-Item -Force (Join-Path $Root "build\bin\CodexLauncher.exe") (Join-Path $DistDir "CodexLauncher.exe")
Copy-Item -Force (Join-Path $Root "launcher\site.json") (Join-Path $DistDir "site.json")
Copy-Item -Force (Join-Path $Root "launcher\使用说明-Windows.txt") (Join-Path $DistDir "使用说明.txt")

$ZipPath = Join-Path $Root "build\CodexLauncher-windows-x64.zip"
if (Test-Path $ZipPath) { Remove-Item -Force $ZipPath }
Compress-Archive -Path (Join-Path $DistDir "*") -DestinationPath $ZipPath -CompressionLevel Optimal

$Info = Get-Item (Join-Path $DistDir "CodexLauncher.exe")
$ZipInfo = Get-Item $ZipPath
Write-Host ""
Write-Host "Codex 启动器（Windows 版）打包完成: $DistDir" -ForegroundColor Green
Write-Host "  - CodexLauncher.exe ($([math]::Round($Info.Length / 1MB, 2)) MB)" -ForegroundColor Green
Write-Host "  - site.json（只需填一行 domain 站点域名，其余品牌、Logo、线路全自动）" -ForegroundColor Yellow
Write-Host "  - 使用说明.txt" -ForegroundColor Yellow
Write-Host "  - 分发压缩包: $ZipPath ($([math]::Round($ZipInfo.Length / 1MB, 2)) MB)" -ForegroundColor Cyan
