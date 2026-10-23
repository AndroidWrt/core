#!/system/bin/sh
set -e
B=/data/androidwrt
# Remove old files
rm -rf /data/scrpass 2>/dev/null
mkdir -p $B/bin $B/share $B/run $B/log
cp /data/local/tmp/rebornd  $B/bin/rebornd
cp /data/local/tmp/xray     $B/bin/xray
cp /data/local/tmp/smartdns $B/bin/smartdns
cp /data/local/tmp/geoip.dat   $B/share/geoip.dat
cp /data/local/tmp/geosite.dat $B/share/geosite.dat
chmod 0755 $B/bin/rebornd $B/bin/xray $B/bin/smartdns
echo "installed:"; ls -la $B/bin $B/share
