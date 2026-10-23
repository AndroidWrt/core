#!/system/bin/sh
# AndroidWrt start-on-boot script (device side, must run as root)
#
# Purpose: start rebornd once SCRoot's automatic root at boot has completed.
# Status: KernelSU-Next locks down /data/adb, so a standard KSU module cannot be used for autostart.
# Candidate approaches (see DEV.md section 5):
#   1) Companion APK: granted root by KSU, polls after BOOT_COMPLETED until su is available, then runs this script;
#   2) Investigate a post-root hook in SCRoot.
# For now, run it manually after rooting: `su -M -c 'sh /data/androidwrt/boot.sh'`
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
