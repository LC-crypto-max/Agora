param(
    [ValidateSet("init", "start", "stop", "status")]
    [string]$Action = "status",
    [int]$Port = 5433,
    [string]$PgBin = ""
)

$ErrorActionPreference = "Stop"
$RepoRoot = Split-Path -Parent $PSScriptRoot
$DataDir = Join-Path $RepoRoot ".pgdata"
$LogFile = Join-Path $RepoRoot "postgres-local.log"
$CredFile = Join-Path $RepoRoot "db-credentials.txt"
$EnvFile = Join-Path $RepoRoot ".env"

if (-not $PgBin -or -not (Test-Path (Join-Path $PgBin "pg_ctl.exe"))) {
    $found = Get-Command pg_ctl.exe -ErrorAction SilentlyContinue
    if ($found) {
        $PgBin = Split-Path -Parent $found.Source
    } else {
        $candidates = @(
            "D:\postgresql\bin",
            "C:\Program Files\PostgreSQL\19\bin",
            "C:\Program Files\PostgreSQL\18\bin",
            "C:\Program Files\PostgreSQL\17\bin",
            "C:\Program Files\PostgreSQL\16\bin"
        )
        foreach ($cand in $candidates) {
            if (Test-Path (Join-Path $cand "pg_ctl.exe")) {
                $PgBin = $cand
                break
            }
        }
    }
}

if (-not $PgBin -or -not (Test-Path (Join-Path $PgBin "pg_ctl.exe"))) {
    throw "未找到 PostgreSQL 可执行目录，请将 PostgreSQL bin 加入 PATH 或通过 -PgBin 指定路径。"
}

$InitDB = Join-Path $PgBin "initdb.exe"
$PgCtl = Join-Path $PgBin "pg_ctl.exe"
$Psql = Join-Path $PgBin "psql.exe"

function New-RandomPassword([int]$Length = 20) {
    $chars = "ABCDEFGHJKLMNPQRSTUVWXYZabcdefghijkmnopqrstuvwxyz23456789"
    $bytes = New-Object byte[] $Length
    [System.Security.Cryptography.RandomNumberGenerator]::Create().GetBytes($bytes)
    $sb = New-Object System.Text.StringBuilder
    for ($i = 0; $i -lt $Length; $i++) {
        [void]$sb.Append($chars[$bytes[$i] % $chars.Length])
    }
    return $sb.ToString()
}

switch ($Action) {
    "init" {
        if (-not (Test-Path (Join-Path $DataDir "PG_VERSION"))) {
            $password = New-RandomPassword 20
            $pwFile = [System.IO.Path]::GetTempFileName()
            try {
                [System.IO.File]::WriteAllText($pwFile, $password, [System.Text.UTF8Encoding]::new($false))
                & $InitDB -D $DataDir -U agora -A scram-sha-256 --pwfile=$pwFile -E UTF8 --no-locale
                if ($LASTEXITCODE -ne 0) { throw "initdb 失败 (exit $LASTEXITCODE)" }
            } finally {
                Remove-Item -Force -ErrorAction SilentlyContinue $pwFile
            }

            Add-Content -Path (Join-Path $DataDir "postgresql.conf") -Value "`nlisten_addresses = '127.0.0.1'`nport = $Port`n"

            & $PgCtl -D $DataDir -l $LogFile -w start
            if ($LASTEXITCODE -ne 0) { throw "pg_ctl start 失败 (exit $LASTEXITCODE)" }

            $env:PGPASSWORD = $password
            try {
                & $Psql -h 127.0.0.1 -p $Port -U agora -d postgres -v ON_ERROR_STOP=1 -c "CREATE DATABASE agora;"
                if ($LASTEXITCODE -ne 0) { throw "创建 agora 数据库失败" }
            } finally {
                Remove-Item Env:PGPASSWORD -ErrorAction SilentlyContinue
            }

            $dsn = "postgres://agora:${password}@127.0.0.1:${Port}/agora?sslmode=disable"
            $credContent = @"
# Agora 本地专用 PostgreSQL 凭据（已被 .gitignore 忽略，切勿提交到 Git）
Host:     127.0.0.1
Port:     $Port
Database: agora
Username: agora
Password: $password
DSN:      $dsn

# 启动本地数据库：
#   powershell -ExecutionPolicy Bypass -File .\scripts\local-pg.ps1 -Action start
# 停止本地数据库：
#   powershell -ExecutionPolicy Bypass -File .\scripts\local-pg.ps1 -Action stop
# 连接命令行：
#   `$env:PGPASSWORD='$password'; & '$Psql' -h 127.0.0.1 -p $Port -U agora -d agora
"@
            [System.IO.File]::WriteAllText($CredFile, $credContent, [System.Text.UTF8Encoding]::new($false))
            [System.IO.File]::WriteAllText($EnvFile, "DATABASE_URL=$dsn`nAGORA_ADDR=127.0.0.1:8080`n", [System.Text.UTF8Encoding]::new($false))
            Write-Output "本地 PostgreSQL 初始化完成，已创建 agora 库并保存凭据到 db-credentials.txt 与 .env。"
        } else {
            Write-Output "数据目录 .pgdata 已存在，直接检查启动状态..."
            & $PgCtl -D $DataDir status 2>$null
            if ($LASTEXITCODE -ne 0) {
                & $PgCtl -D $DataDir -l $LogFile -w start
            }
        }
    }
    "start" {
        & $PgCtl -D $DataDir -l $LogFile -w start
    }
    "stop" {
        & $PgCtl -D $DataDir -w stop
    }
    "status" {
        & $PgCtl -D $DataDir status
    }
}
