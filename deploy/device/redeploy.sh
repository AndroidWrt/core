#!/system/bin/sh
# SPDX-License-Identifier: LicenseRef-AndroidWrt
# Copyright (C) 2026 AndroidWrt Foundation & Hikaru (i@rua.moe) - https://androidwrt.org
# Keep this notice in copies and derivative works; commercial use requires written permission (LICENSE).
B=/data/androidwrt
pkill -f rebornd 2>/dev/null
# Wait for the port to be released / the process to exit
i=0; while pgrep -f rebornd >/dev/null 2>&1 && [ $i -lt 10 ]; do sleep 1; i=$((i+1)); done
cp /data/local/tmp/rebornd $B/bin/rebornd
chmod 0755 $B/bin/rebornd
cd $B
nohup $B/bin/rebornd >$B/log/reborn.log 2>&1 &
sleep 2
echo "pid: $(pgrep -f rebornd)"
cat $B/log/reborn.log | tail -3
