#!/usr/bin/env bash
# SPDX-License-Identifier: LicenseRef-AndroidWrt
# Copyright (C) 2026 AndroidWrt Foundation & Hikaru (i@rua.moe) - https://androidwrt.org
# Keep this notice in copies and derivative works; commercial use requires written permission (LICENSE).
# AndroidWrt deploy (Mac side): push the cores and rebornd to the device, install and start
# Requires: device rooted (SCRoot), visible to adb, build.sh already run
# Usage: ./deploy/deploy.sh [--full | --apk]
#   --full  also (re)installs the core binaries
#   --apk   installs the AndroidWrt Lite app instead (./android/build.sh), which installs and starts everything itself
set -euo pipefail
cd "$(dirname "$0")/.."

FULL=0
APK=0
case "${1:-}" in
  "") ;;
  --full) FULL=1 ;;
  --apk) APK=1 ;;
  *) echo "usage: $0 [--full | --apk]"; exit 1 ;;
esac

command -v adb >/dev/null || { echo "adb not found"; exit 1; }

if [ "$APK" = "1" ]; then
  [ -f dist/androidwrt-lite.apk ] || { echo "dist/androidwrt-lite.apk is missing; run ./build.sh && ./android/build.sh first"; exit 1; }
  echo "==> Installing AndroidWrt Lite"
  # Not incremental: build.sh writes an .idsig next to the APK, and adb's incremental install hangs on Android 11
  adb install --no-incremental -r dist/androidwrt-lite.apk
  echo "==> Starting AndroidWrt (allow AndroidWrt Lite if the root manager asks)"
  # The service is not exported; root may start it anyway
  adb shell su -M -c "'am start-foreground-service -n org.androidwrt.core/.boot.StarterService --es reason manual'"
  adb forward tcp:9000 tcp:9000 >/dev/null || true
  echo "==> Done. Panel: http://127.0.0.1:9000 (default admin/admin) once the app reports it running"
  exit 0
fi
[ -f dist/rebornd ] || { echo "dist/rebornd is missing; run ./build.sh first"; exit 1; }

echo "==> Pushing rebornd"
adb push dist/rebornd /data/local/tmp/rebornd >/dev/null
adb push deploy/device/redeploy.sh deploy/device/install.sh /data/local/tmp/ >/dev/null

if [ "$FULL" = "1" ]; then
  echo "==> Pushing core binaries (xray/smartdns/geo)"
  adb push cores/xray/xray /data/local/tmp/xray >/dev/null
  adb push cores/xray/geoip.dat /data/local/tmp/geoip.dat >/dev/null
  adb push cores/xray/geosite.dat /data/local/tmp/geosite.dat >/dev/null
  adb push cores/smartdns/smartdns /data/local/tmp/smartdns >/dev/null
  echo "==> Installing on device"
  adb shell su -M -c 'sh /data/local/tmp/install.sh'
fi

echo "==> Restarting rebornd"
adb shell su -M -c 'sh /data/local/tmp/redeploy.sh'

echo "==> adb forward tcp:9000"
adb forward tcp:9000 tcp:9000 >/dev/null || true
echo "==> Done. Panel: http://127.0.0.1:9000 (default admin/admin)"
