#!/usr/bin/env bash
set -euo pipefail

mkdir -p dist

echo "[1/6] Bağımlılıklar doğrulanıyor (go mod tidy)..."
go mod tidy

echo "[2/6] Linux Öğretmen Sunucusu -> dist/lancast"
CGO_ENABLED=0 GOOS=linux GOARCH=amd64 go build -ldflags="-s -w" -o dist/lancast .

echo "[3/6] Linux Öğrenci Ajanı -> dist/lancast-agent"
CGO_ENABLED=0 GOOS=linux GOARCH=amd64 go build -ldflags="-s -w" -o dist/lancast-agent ./cmd/agent

echo "[4/6] Windows Öğretmen Sunucusu -> dist/lancast.exe"
CGO_ENABLED=0 GOOS=windows GOARCH=amd64 go build -ldflags="-s -w -H=windowsgui" -o dist/lancast.exe .

echo "[5/6] Windows Öğrenci Ajanı -> dist/lancast-agent.exe"
CGO_ENABLED=0 GOOS=windows GOARCH=amd64 go build -ldflags="-s -w" -o dist/lancast-agent.exe ./cmd/agent

echo "[6/6] Windows Öğrenci Ajanı (penceresiz) -> dist/lancast-agent-bg.exe"
CGO_ENABLED=0 GOOS=windows GOARCH=amd64 go build -ldflags="-s -w -H=windowsgui" -o dist/lancast-agent-bg.exe ./cmd/agent

echo "Derleme tamamlandı! Dosyalar 'dist/' klasöründe."
