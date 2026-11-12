#!/system/bin/sh
# SPDX-License-Identifier: LicenseRef-AndroidWrt
# Copyright (C) 2026 AndroidWrt Foundation & Hikaru (i@rua.moe) - https://androidwrt.org
# Keep this notice in copies and derivative works; commercial use requires written permission (LICENSE).
# AndroidWrt start-on-boot script (device side, must run as root)
#
# Purpose: start rebornd once SCRoot's automatic root at boot has completed.
# Start on boot is done by the AndroidWrt Lite app (android/lite: waits for root after BOOT_COMPLETED, then installs
# and starts rebornd). KernelSU-Next locks down /data/adb, so a KSU module cannot be used instead.
# This script remains for starting by hand after rooting: `su -M -c 'sh /data/androidwrt/boot.sh'`
B=/data/androidwrt

# Wait for root (SCRoot finishes about 60-90s after boot)
i=0
while [ $i -lt 60 ]; do
  if [ "$(id -u)" = "0" ]; then break; fi
  sleep 3; i=$((i+1))
done

# Exit if already running
pgrep -f "$B/bin/rebornd" >/dev/null 2>&1 && exit 0

cd "$B"
nohup "$B/bin/rebornd" >"$B/log/reborn.log" 2>&1 &
# On startup rebornd restores the transparent proxy automatically according to the saved config.json (Enabled)
