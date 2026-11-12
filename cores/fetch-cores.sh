#!/usr/bin/env bash
# SPDX-License-Identifier: LicenseRef-AndroidWrt
# Copyright (C) 2026 AndroidWrt Foundation & Hikaru (i@rua.moe) - https://androidwrt.org
# Keep this notice in copies and derivative works; commercial use requires written permission (LICENSE).
# Download the core binaries (arm64) AndroidWrt needs into cores/
# Usage: ./fetch-cores.sh
set -euo pipefail
cd "$(dirname "$0")"

XRAY_VER="v26.10.21"
SMARTDNS_VER="Release48.4"
# 16.x: 17.x's injector aborts in its signal-chain check on the SCR01 (Android 11)
FRIDA_VER="16.7.19"

mkdir -p xray smartdns frida tmp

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

echo "==> Downloading frida-inject $FRIDA_VER (android-arm64)"
curl -fsSL -o tmp/frida-inject.xz \
  "https://github.com/frida/frida/releases/download/${FRIDA_VER}/frida-inject-${FRIDA_VER}-android-arm64.xz"
xz -dc tmp/frida-inject.xz > frida/frida-inject
chmod +x frida/frida-inject

rm -rf tmp
echo "==> Done. Checksums:"
shasum -a 256 xray/xray smartdns/smartdns xray/geoip.dat xray/geosite.dat frida/frida-inject
