$ErrorActionPreference = "Stop"

$Root = Split-Path -Parent $PSScriptRoot
Set-Location $Root

$Env:PATH = "$Env:USERPROFILE\go\bin;$Env:PATH"
$BinDir = Join-Path $Root "internal\assets\bin"
New-Item -ItemType Directory -Force -Path $BinDir | Out-Null

# 若旧版代理商预览窗口仍开着，先自动关闭
Get-Process -Name "CodexAgent" -ErrorAction SilentlyContinue | Stop-Process -Force -ErrorAction SilentlyContinue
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

Write-Host "[4/4] 打包代理商版 Windows 程序 CodexAgent.exe ..." -ForegroundColor Cyan
wails build -platform windows/amd64 -s -trimpath -o CodexAgent.exe -ldflags="-s -w -X main.buildEdition=agent"
if ($LASTEXITCODE -ne 0) { exit $LASTEXITCODE }

$DistDir = Join-Path $Root "build\agent-windows-x64"
New-Item -ItemType Directory -Force -Path $DistDir | Out-Null
Copy-Item -Force (Join-Path $Root "build\bin\CodexAgent.exe") (Join-Path $DistDir "CodexAgent.exe")
Copy-Item -Force (Join-Path $Root "agent\agent.json") (Join-Path $DistDir "agent.json")
Copy-Item -Force (Join-Path $Root "agent\使用说明-代理商.txt") (Join-Path $DistDir "使用说明-代理商.txt")

$Info = Get-Item (Join-Path $DistDir "CodexAgent.exe")
Write-Host ""
Write-Host "代理商版打包完成: $DistDir" -ForegroundColor Green
Write-Host "  - CodexAgent.exe ($([math]::Round($Info.Length / 1MB, 2)) MB)" -ForegroundColor Green
Write-Host "  - agent.json（代理商只需在里面填一行 domain 域名，其余全自动）" -ForegroundColor Yellow
Write-Host "  - 使用说明-代理商.txt" -ForegroundColor Yellow
