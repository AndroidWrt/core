#!/usr/bin/env bash
# Download the core binaries (arm64) AndroidWrt needs into cores/
# Usage: ./fetch-cores.sh
set -euo pipefail
cd "$(dirname "$0")"

XRAY_VER="v26.10.21"
SMARTDNS_VER="Release48.4"

mkdir -p xray smartdns tmp

echo "==> Downloading Xray-core $XRAY_VER (Android arm64)"
curl -fsSL -o tmp/xray.zip \
  "https://github.com/XTLS/Xray-core/releases/download/${XRAY_VER}/Xray-android-arm64-v8a.zip"
unzip -o tmp/xray.zip -d tmp/xray >/dev/null
cp tmp/xray/xray xray/xray
cp tmp/xray/geoip.dat xray/geoip.dat
cp tmp/xray/geosite.dat xray/geosite.dat
chmod +x xray/xray

echo "==> Downloading SmartDNS $SMARTDNS_VER (aarch64)"
curl -fsSL -o smartdns/smartdns \
  "https://github.com/pymumu/smartdns/releases/download/${SMARTDNS_VER}/smartdns-aarch64"
chmod +x smartdns/smartdns

rm -rf tmp
echo "==> Done. Checksums:"
shasum -a 256 xray/xray smartdns/smartdns xray/geoip.dat xray/geosite.dat
