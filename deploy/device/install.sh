#!/system/bin/sh
# SPDX-License-Identifier: LicenseRef-AndroidWrt
# Copyright (C) 2026 AndroidWrt Foundation & Hikaru (i@rua.moe) - https://androidwrt.org
# Keep this notice in copies and derivative works; commercial use requires written permission (LICENSE).
set -e
B=/data/androidwrt
mkdir -p $B/bin $B/share $B/run $B/log
cp /data/local/tmp/rebornd  $B/bin/rebornd
cp /data/local/tmp/xray     $B/bin/xray
cp /data/local/tmp/smartdns $B/bin/smartdns
cp /data/local/tmp/geoip.dat   $B/share/geoip.dat
cp /data/local/tmp/geosite.dat $B/share/geosite.dat
chmod 0755 $B/bin/rebornd $B/bin/xray $B/bin/smartdns
echo "installed:"; ls -la $B/bin $B/share
