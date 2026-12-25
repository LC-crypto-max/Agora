$ErrorActionPreference = "Stop"
Push-Location $PSScriptRoot
try {
    $env:CGO_ENABLED = "0"
    $env:GOOS = "windows"
    $env:GOARCH = "amd64"
    go mod tidy
    go build -trimpath -ldflags="-H=windowsgui -s -w" -o AgoraDesktop.exe .
    Write-Host "Built AgoraDesktop.exe successfully!" -ForegroundColor Green
} finally {
    Pop-Location
}
