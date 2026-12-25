# Agora 一键试玩脚本（Windows PowerShell）
# 用法：powershell -ExecutionPolicy Bypass -File .\scripts\try-agora.ps1
param(
    [int]$Port = 8080,
    [switch]$NoBrowser
)

$ErrorActionPreference = "Stop"
$RootDir = Split-Path -Parent $PSScriptRoot
Set-Location $RootDir

Write-Host "============================================================" -ForegroundColor Cyan
Write-Host "  Agora 一键试玩启动器（Go + PostgreSQL + Redis 轻量知识社区）" -ForegroundColor Cyan
Write-Host "============================================================" -ForegroundColor Cyan

if (-not (Test-Path ".env") -and (Test-Path "deploy\docker.env.example")) {
    Write-Host "[1/4] 首次运行：复制 deploy\docker.env.example -> .env"
    Copy-Item "deploy\docker.env.example" ".env"
}

$useWinDocker = $null -ne (Get-Command docker -ErrorAction SilentlyContinue)
$useWslDocker = $false

if ($useWinDocker) {
    Write-Host "[2/4] 检测到 Windows Docker，正在启动 PostgreSQL + Redis + Agora..."
    docker compose up -d --build
} else {
    $wsl = Get-Command wsl -ErrorAction SilentlyContinue
    if ($null -ne $wsl) {
        $drive = $RootDir.Substring(0, 1).ToLower()
        $rel = $RootDir.Substring(2).Replace("\", "/")
        $wslPath = "/mnt/$drive$rel"
        Write-Host "[2/4] 尝试通过 WSL2 Docker 启动 PostgreSQL + Redis + Agora..."
        wsl -u root -- sh -c "cd '$wslPath' && docker compose up -d --build"
        if ($LASTEXITCODE -eq 0) {
            $useWslDocker = $true
        }
    }
}

if (-not $useWinDocker -and -not $useWslDocker) {
    Write-Host "[提示] 未检测到 Docker，回退到本地 Go + local-pg.ps1 模式..." -ForegroundColor Yellow
    powershell -ExecutionPolicy Bypass -File .\scripts\local-pg.ps1 -Action start
    Write-Host "请在新窗口运行：go run . -seed"
    exit 0
}

$healthUrl = "http://127.0.0.1:$Port/healthz"
Write-Host "[3/4] 等待服务就绪（$healthUrl）..."
$health = $null
for ($i = 0; $i -lt 45; $i++) {
    try {
        $health = Invoke-RestMethod -Uri $healthUrl -TimeoutSec 2
        if ($health.status -eq "ok") { break }
    } catch {
        Start-Sleep -Seconds 1
    }
}

if ($null -eq $health -or $health.status -ne "ok") {
    Write-Host "[警告] 服务启动超时，请运行 docker compose logs -f agora 排查。" -ForegroundColor Red
    exit 1
}

if ($health.posts -eq 0) {
    Write-Host "[4/4] 首次试玩库为空，正在写入演示数据（贴吧楼中楼、双链图谱、辩论台、胶囊）..."
    if ($useWinDocker) {
        docker compose exec -T agora /app/agora -migrate-only -seed
    } else {
        $drive = $RootDir.Substring(0, 1).ToLower()
        $rel = $RootDir.Substring(2).Replace("\", "/")
        $wslPath = "/mnt/$drive$rel"
        wsl -u root -- sh -c "cd '$wslPath' && docker compose exec -T agora /app/agora -migrate-only -seed"
    }
} else {
    Write-Host "[4/4] 检测到社区已有 $($health.posts) 篇内容，Redis 缓存状态：$($health.cache.backend)"
}

Write-Host ""
Write-Host "Agora 已就绪！" -ForegroundColor Green
Write-Host "  访问地址：  http://127.0.0.1:$Port"
Write-Host "  知识图谱：  http://127.0.0.1:$Port/graph"
Write-Host "  导出图谱：  http://127.0.0.1:$Port/api/v1/export/vault.zip"
Write-Host ""
Write-Host "本地试玩演示账号：" -ForegroundColor Yellow
Write-Host "  管理员：    admin / Admin1234!"
Write-Host "  普通成员：  linus_gopher / Member1234!"

if (-not $NoBrowser) {
    Start-Process "http://127.0.0.1:$Port"
}
