# LANcast Bilişim Sınıfı Kontrolü — Çapraz Derleme Betiği (Windows PowerShell)
$ErrorActionPreference = "Stop"

$goExe = (Get-Command go -ErrorAction SilentlyContinue).Source
if (-not $goExe) {
    $goExe = Join-Path $env:LOCALAPPDATA "Programs\Go\bin\go.exe"
}
if (-not (Test-Path $goExe)) {
    throw "Go bulunamadı. Lütfen Go 1.22+ kurun."
}

New-Item -ItemType Directory -Force -Path "dist" | Out-Null

Write-Host "[1/6] Bağımlılıklar doğrulanıyor (go mod tidy)..." -ForegroundColor Cyan
& $goExe mod tidy

Write-Host "[2/6] Windows Öğretmen Sunucusu (otomatik kurulumlu, penceresiz) -> dist\lancast.exe" -ForegroundColor Cyan
$env:CGO_ENABLED = "0"
$env:GOOS = "windows"
$env:GOARCH = "amd64"
& $goExe build -ldflags="-s -w -H=windowsgui" -o "dist\lancast.exe" .

Write-Host "[3/6] Windows Öğrenci Ajanı (konsollu) -> dist\lancast-agent.exe" -ForegroundColor Cyan
& $goExe build -ldflags="-s -w" -o "dist\lancast-agent.exe" ./cmd/agent

Write-Host "[4/6] Windows Öğrenci Ajanı (penceresiz arka plan) -> dist\lancast-agent-bg.exe" -ForegroundColor Cyan
& $goExe build -ldflags="-s -w -H=windowsgui" -o "dist\lancast-agent-bg.exe" ./cmd/agent

Write-Host "[5/6] Linux Öğretmen Sunucusu -> dist\lancast" -ForegroundColor Cyan
$env:GOOS = "linux"
& $goExe build -ldflags="-s -w" -o "dist\lancast" .

Write-Host "[6/6] Linux Öğrenci Ajanı -> dist\lancast-agent" -ForegroundColor Cyan
& $goExe build -ldflags="-s -w" -o "dist\lancast-agent" ./cmd/agent

Remove-Item Env:CGO_ENABLED, Env:GOOS, Env:GOARCH -ErrorAction SilentlyContinue
Write-Host "Derleme tamamlandı! Tüm dosyalar 'dist\' klasöründe." -ForegroundColor Green
Get-ChildItem dist | Select-Object Name, Length, LastWriteTime
