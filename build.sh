#!/usr/bin/env bash
# AndroidWrt one-shot build: frontend (Vite) -> backend (Go, android/arm64)
# Output: dist/rebornd (frontend embedded)
set -euo pipefail
cd "$(dirname "$0")"

echo "==> [1/2] Building frontend (Vite -> reborn/web)"
cd frontend
[ -d node_modules ] || npm install --no-audit --no-fund
npm run build
cd ..

echo "==> [2/2] Cross-compiling backend (android/arm64)"
cd reborn
CGO_ENABLED=0 GOOS=android GOARCH=arm64 go build -ldflags="-s -w" -o ../dist/rebornd .
cd ..

echo "==> Done: dist/rebornd ($(du -h dist/rebornd | cut -f1))"
