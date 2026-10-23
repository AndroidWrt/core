#!/usr/bin/env bash
# AndroidWrt deploy (Mac side): push the cores and rebornd to the device, install and start
# Requires: device rooted (SCRoot), visible to adb, build.sh already run
# Usage: ./deploy/deploy.sh [--full]   --full also (re)installs the core binaries
set -euo pipefail
cd "$(dirname "$0")/.."

FULL=0
[ "${1:-}" = "--full" ] && FULL=1

command -v adb >/dev/null || { echo "adb not found"; exit 1; }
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
