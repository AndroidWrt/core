# AndroidWrt — Developer Handover (DEV.md)

> This document is for **whoever takes over this project next**. After reading it you should be able to continue development, building, deployment and troubleshooting on your own.
> For the user-facing introduction see [README.md](./README.md).

## 0. What this project does

It turns **any Android device into an OpenWrt-style router system**. The reference launch device is the Samsung **Galaxy 5G Mobile Wi-Fi (SCR01 / SM-H412J, au/KDDI variant)**.

> **Positioning (important): root is not the goal; the router system is.**
> With root → iptables tproxy gives the most complete transparent gateway; **without root → a tun proxy via Android VpnService**, which must also be usable.
> Both modes **share the same proxy engine** (nodes / subscriptions / routing / SmartDNS / panel / config); they differ only in the **interception layer** that decides how traffic gets into Xray.
> The interception layer is a pluggable backend (`Interceptor` in `intercept.go`):
> - `tproxy` (= `netrules.go` + dokodemo tproxy inbound), needs rebornd to run as root
> - `vpn` (planned = companion APK, VpnService + tun2socks → xray socks inbound). The plug point exists; until the app does, it reports `vpn_unavailable` and the panel's master switch stays disabled with that reason
> `supervisor.reconcile()` starts the cores, then calls the backend picked by `intercept` in etc/config.json (`auto` = tproxy when rebornd is root, vpn otherwise; `tproxy` / `vpn` force one). Everything else stays the same.

End goal: **any Android device / CPE, rooted or not, can be installed as a router system**.

Core features (modeled on OpenWrt + Passwall + SmartDNS):
- **Transparent proxy** (tproxy) of hotspot (SoftAP) traffic through Xray with split routing
- **SmartDNS** upstream groups / anti-poisoning / speed-tested IP selection
- Node subscriptions, shunt rules, ad blocking
- **Type-C WAN/LAN switching** (DHCP/Static/PPPoE)
- **Online updates** of core binaries
- **Web panel** (React, Aurora-style theme) with login authentication

Naming: product **AndroidWrt**; daemon **rebornd**; install path on device `/data/androidwrt`.

## 1. Key device facts (SCR01)

| Item | Value |
|---|---|
| Model | SCR01 / SM-H412J, `ro.build.fingerprint=KDDI/SCR01_jp_kdi/SCR01:11/.../SCR01KDU1AVK2` |
| SoC | MediaTek MT6853 (Dimensity 720), arm64-v8a |
| OS | Android 11 (SDK 30), kernel 4.14.186 |
| Bootloader | **Locked** (`flash.locked=1`, `vbmeta=locked`, carrier KDDI, `kg=0x7`) → **cannot be unlocked, cannot be flashed, no permanent root** |
| SELinux | **Permissive** (no SELinux policy work needed for the transparent proxy, which simplifies things a lot) |

### Network interfaces
- `swlan0` = hotspot SoftAP (client side, proxied by default). Has no IP while the hotspot is off.
- `wlan0` = Wi-Fi uplink (currently used as a Wi-Fi repeater, example address 10.0.50.149/24)
- `rmnet*` / `ccmni-lan` = cellular
- `swlan0`/`wlan0` are detected automatically by `detectAPInterface` / `detectUplink` in `netrules.go`.

### Type-C (confirmed on device)
- `/sys/class/typec/port0/data_role` = `host [device]`, `port_type=[dual]` → **dual-role, switchable**
- Kernel: `CONFIG_USB_MTU3_DUAL_ROLE=y`, `CONFIG_PPPOE=y`, `CONFIG_USB_RTL8152=y`, `CONFIG_USB_NET_AX8817X=y`, `CONFIG_USB_CONFIGFS_RNDIS=y`
- `/system/bin/pppd` and `/dev/ppp` exist → **PPPoE dial-up is possible**
- ⚠️ **Switching Type-C to host immediately drops USB/ADB.** Developing/testing netctl must go through a Wi-Fi control channel; never trigger a role switch while USB is your only connection.

## 2. Root method (SCRoot)

- Tool: **SCRoot** (github.com/hackintoanetwork/SCRoot), APK package `com.scr01.scroot`.
- How it works: GPU vulnerability **CVE-2022-38181** (Mali) → temporary root → loads **KernelSU-Next (LKM mode)**.
- **Root is temporary and lost on every reboot.** With "Run at boot" enabled in SCRoot, the exploit re-runs automatically about 60–90 s after boot (`BootTraceActivity` countdown; do not touch the device meanwhile). This is the closest to persistence this device allows.
- Only firmware `SCR01KDU1AVK2` is supported. If the exploit fails within a boot, do not retry; reboot first.

### ⚠️ KernelSU constraints (important, learned the hard way)
- **`/data/adb` is locked down at kernel level by KSU-Next**; even root (including `su -M`) gets `Permission denied`.
  → **You cannot install modules via `/data/adb/modules`.** Everything goes in `/data/androidwrt` (regular /data: writable, executable, persistent).
- `su` comes from KSU-Next. **Inline multi-command `su -c '...'` causes mount-namespace weirdness / lost privileges / EPERM.**
  → **Hard rule: always write a script file and run it with `adb shell su -M -c 'sh /data/local/tmp/xxx.sh'`.** `-M` = mount-master global namespace.
- `/data/local/tmp` is executable (Go/ELF binaries run there).

## 3. Code layout

```
AndroidWrt/                   project root (= git repo, all source + data live here)
├── README.md  DEV.md
├── reborn/                   Go daemon rebornd (backend + embedded frontend)
│   ├── main.go               entry: load config, restore state on boot, HTTP server, authMiddleware
│   ├── config.go             Config model + persistence (etc/config.json), hot reload of external edits (watchConfig)
│   ├── auth.go               login auth: sha256+salt passwords, token sessions, middleware
│   ├── api.go                all /api/* routes and handlers
│   ├── proxycfg.go           Passwall-aligned proxy model (global / shunt rules / rule lists / ACL / forwarding / subscriptions) and defaults
│   ├── xray.go               generates the xray config (tproxy + socks inbounds / node outbounds / shunt rules)
│   ├── geodata.go            reads the category codes actually present in geoip/geosite.dat; missing rules are skipped instead of breaking xray startup
│   ├── smartdns.go           generates smartdns.conf (upstream groups / anti-poisoning / speed test)
│   ├── links.go              vmess/vless/trojan/ss share link parsing
│   ├── subs.go               node subscriptions (filtering / migrating references by name / auto update); ping.go: TCPing
│   ├── rulesdl.go            rule list downloads (multi-source merge): gfwlist/chnlist/chnroute/geoip/geosite
│   ├── netrules.go           apply/clear tproxy iptables rules + AP detection
│   ├── supervisor.go         xray/smartdns process management + reconcile() unified state machine
│   ├── intercept.go          interception backends (tproxy / vpn plug point) and how reconcile() picks one
│   ├── status.go             dashboard status collection (processes / interfaces / clients / rules)
│   ├── sysinfo.go            system info /api/sysinfo
│   ├── netctl.go             Type-C/WAN management (dhcp/static/pppoe, guarded by execute), config in etc/network.json
│   ├── sshd.go               built-in SSH (Dropbear semantics: interface binding / password / public key / port forwarding) + PTY + SFTP
│   ├── backup.go             backup / restore / factory reset (archive of etc/, strict archive path validation)
│   ├── firewall.go           firewall (lan/wan zones + traffic rules + port forwards; switches between A/B chain sets with no gap)
│   ├── portfwd.go            port forwards (OpenWrt redirect / DNAT to a hotspot client, optionally following it by MAC)
│   ├── realtime.go           realtime graphs: on-demand sampler of load / interface counters / conntrack (3 s × 60)
│   ├── updater.go            online updates of xray/smartdns/geo (can go through the local socks proxy)
│   └── web/                  ← Vite build output (embedded via go:embed, do not edit by hand)
├── frontend/                 React + Vite source (LuCI structure / Aurora style; Passwall sub-pages in pages/proxy/)
│   ├── vite.config.js        outDir points to ../reborn/web
│   └── src/{main,App,api,hooks,styles}.jsx + components/ (LineChart.jsx: SVG chart, no chart library) + pages/
├── cores/                    core binaries (self-contained, large files git-ignored)
│   ├── MANIFEST.md           versions / sources / SHA-256
│   ├── fetch-cores.sh        re-download xray/smartdns/geo
│   ├── xray/{xray,geoip.dat,geosite.dat}
│   └── smartdns/smartdns
├── deploy/
│   ├── deploy.sh             Mac side: push + install + start (--full includes cores)
│   └── device/               device-side scripts (run as root)
│       ├── install.sh        first-time install into /data/androidwrt
│       ├── redeploy.sh       update rebornd and restart
│       └── boot.sh           start-on-boot stub
├── build.sh                  one-shot build (frontend → backend)
└── dist/                     build output rebornd (android/arm64)
```

### reconcile() is the core state machine
`supervisor.go: reconcile(cfg)` acts on `cfg.Enabled`:
- On → pick the interception backend (refuse early if it cannot run here) → generate configs → start smartdns → start xray → confirm the cores survive startup (`Proc.settle`) → backend `Apply()` (tproxy: `applyTproxy()`); if any step fails, everything falls back to "off", never leaving TPROXY rules pointing at a dead port
- Off → every backend's `Clear()` (tproxy: `clearTproxy()` + `teardownRouting()`, which also removes leftovers of a previous rebornd) + kill processes
Almost every "Save & Apply" ends up calling it.

### Data flow (transparent proxy)
```
Hotspot client (swlan0) --PREROUTING TPROXY--> xray dokodemo (12345, tcp+udp)
                                                 ├─ routing: geosite:cn/geoip:cn → direct, everything else → proxy node
Client DNS (53) --nat REDIRECT (optional)--> smartdns (5335) --remote group via--> xray socks (1080)
Policy routing: fwmark 0x1 → table 233 (Android's rt_tables already names 100 as ippt, so it is avoided)
REBORN starts with -m conntrack --ctdir REPLY -j RETURN: replies of connections opened from outside (port forwards) never go to xray
```

### Data flow (port forward)
```
wan (wlan0 / ppp / eth / default cellular) --nat PREROUTING AWRT_PRE → AWRT_DNAT: DNAT--> hotspot client
filter FORWARD AWRT_FWD: -i <wan> --ctstate DNAT -j ACCEPT   (otherwise tetherctrl_FORWARD drops new wan → lan connections)
Route back to the client: Android puts the tethering subnet in its local_network table (expected from AOSP; to verify on the SCR01)
```

## 4. Build & deploy

### Prerequisites
- Host: Go 1.27+, Node 24+/npm, Android SDK platform-tools (adb).
- Device: rooted (SCRoot has obtained su), USB debugging enabled.

### One-shot build (frontend → backend)
```bash
./build.sh          # = Vite build into reborn/web + cross-compile reborn → dist/rebornd
```
Manual equivalent: `cd frontend && npm run build`, then `cd reborn && CGO_ENABLED=0 GOOS=android GOARCH=arm64 go build -ldflags="-s -w" -o ../dist/rebornd .`
Note: `GOOS=android` produces a PIE, dynamically linked (linker64) binary that runs on the device. xray uses the official `Xray-android-arm64-v8a`, smartdns uses `smartdns-aarch64` (static-pie); both are tested to run on bionic.
Core binaries are in `cores/` (`cores/fetch-cores.sh` re-downloads them, `cores/MANIFEST.md` lists versions and SHA-256).

### Deploy
```bash
./deploy/deploy.sh          # update rebornd only and restart
./deploy/deploy.sh --full   # also (re)install core binaries xray/smartdns/geo
```
`deploy.sh` does: push to `/data/local/tmp` → `su -M -c sh install/redeploy.sh` → `adb forward tcp:9000`.
Device-side scripts are in `deploy/device/`: `install.sh` (first-time setup of `/data/androidwrt/{bin,share,run,log}`), `redeploy.sh` (**pkill first, then overwrite**, otherwise "Text file busy"), `boot.sh` (start-on-boot stub).
Panel: `http://127.0.0.1:9000` (adb forward) or on the device at `http://<wlan0-ip>:9000`. Default **admin/admin**.

## 5. Current status (as of handover)

✅ Done and verified:
- SCRoot temporary root + KernelSU, `su` works, SELinux Permissive
- rebornd builds/deploys/runs, listens on :9000; root capability detection (`isRoot`) → Root / No root tag in the panel + root-only features greyed out without root
- Full login auth path (no token → 401, login returns a token, wrong password → 401, config does not leak the hash)
- **Proxy verified end to end**: imported a real VLESS-Reality node → through xray socks (1080) the measured egress IP = node IP, Google returns 200; smartdns (5335) resolves domestic and overseas domains correctly. The whole xray (reality) + smartdns + routing chain works.
- React panel: **clean Aurora/Vercel-style theme** (dark #05070e, small radii, thin borders, Tabler monochrome icons), **light/dark themes** with a toggle, embedded in rebornd
- **i18n**: the English source string is the msgid (same as LuCI gettext); `scripts/i18n.mjs` reuses the official LuCI translations (42 languages) and the official Passwall Simplified Chinese translation, everything else goes into `frontend/po/*/awrt.po`; the language setting is stored server-side (same as luci.main.lang)
- **The overview takes a router's point of view** (System → Network → Clients → Services); the proxy is just one section under Services — AndroidWrt is a router system, not an xray tool
- Pages: Overview / Routing / System Log / Proxy / Shunt / SmartDNS / Interfaces / Wireless / Type-C / System info / Core updates / Account; menus follow the OpenWrt LuCI structure (Status / Services / Network / System)

**Real bugs fixed in this round (read these, don't hit them again)**:
- xray DNS config: a DNS server with a port must be an object `{address,port}`; the string `"127.0.0.1:5353"` is parsed as a URL and fails.
- **smartdns default port changed to 5335**: 5353 is taken by Android mDNS and binding fails.
- **Do not set SO_MARK** on xray outbounds: Android uses per-network/per-uid routing tables, the main table has no default route, and marking leads to "network unreachable" (only swlan0 is proxied right now, there is no loopback, so no mark is needed).
- `Proc.alive()` must use `syscall.Signal(0)`; passing `nil` always reports the process as dead.
- `killStray` must wait for the process to actually exit before restarting, otherwise "Address in use"; on startup rebornd first runs `cleanupStaleCores()` to kill orphaned cores.
- **The SCR01 kernel has no xt_multiport**: every `-m multiport` fails, so port rules must be applied one `--dport` at a time (`ipt.portRules`).
- **xray refuses to start if a category is missing from the geo files** (the v2fly geosite bundled with xray has no `gfw`, and geoip has only 18 categories): check with `geoAvailable` before generating the config, and fall back to the downloaded gfwlist.txt for the GFW list.
- **IPv4-mapped prefixes like `::ffff:0:0/96` are rejected by xray as IPv4 prefixes**: filter them out when generating IP rules (iptables is unaffected).
- **A core startup failure must roll back**: previously, when xray failed to start, the TPROXY rules were still applied and hotspot clients lost connectivity.
- SFTP: after `sftp.Server.Serve()` returns, do not call `srv.Close()` first; that closes the channel before the client receives the exit status (scp reports 1).
- Always pass `-w` to iptables: netd often holds the xtables lock, and without waiting for it commands simply fail.
- Android has no /etc/protocols: protocol names like `-p igmp` are not recognized; use protocol numbers (igmp=2, esp=50).
- The firewall's wan zone contains only "uplink" interfaces (default network + wlan*/eth*/ppp*): non-default cellular networks (IMS, ePDG) are not in any zone, otherwise inbound SMS / VoLTE traffic would be blocked.
- The first firewall apply after a rebornd restart used to rebuild the chain set that was still live (`_A`): it flushed it while hotspot traffic was flowing and added a second INPUT jump to it. `fwActiveGen()` now reads which set is hooked into INPUT and builds the other one.
- With the transparent proxy on, the replies of a connection that entered from outside (a port forward to a hotspot client) arrived on swlan0 and were TPROXYed into xray, which has no socket for them. REBORN now returns REPLY-direction packets first.
- tproxy availability is `geteuid() == 0`, not "su works": rebornd runs iptables / ip itself, so a non-root rebornd with a working su could switch the proxy on and then fail half way.

✅ Added and tested in this round:
- **Passwall-aligned proxy app**: Basic Settings / Node List / Node Subscribe / Rule Manage / Access control / Other Settings. Single-node and shunt modes verified via socks + xray access logs (direct / default node / blackhole targets all follow the rules); 5 rule lists downloaded successfully through the proxy.
- **SSH**: password/public key login (including a negative test: rejected after the key is removed), PTY and window size, exec exit codes, SFTP, scp, -L/-R forwarding (binds only to 127.0.0.1 when gateway ports are off), password auth toggle, lan/wan interface restriction (connections to the wlan0 address are rejected).
- **Config**: moved to etc/ (old config.json and netctl.json are migrated automatically, mode 0600), external edits hot-reload within 2 seconds, invalid JSON is not applied.
- **Backup/restore/reset**: round-trip restore works; malicious archives (path traversal / absolute paths / symlinks / missing config.json) are all rejected; covered by unit tests that were confirmed to fail against a broken implementation.
- **Firewall**: tested from a Mac on the same Wi-Fi — before enabling, the panel was reachable over IPv4 and public IPv6; after enabling, both were rejected (same for SSH and the system's own 8080/8443); ping / ping6 allowed by the default rules; user rules allow only the specified subnets and ports; USB (adb) access unaffected; the device's own outbound traffic and the proxy work normally. Rule generation is covered by unit tests that were confirmed to fail against a broken implementation.

✅ Added in the round after handover (unit tests + a Linux build of rebornd driven through the panel; **not yet run on the SCR01**):
- **Port forwards** (Network → Firewall → Port Forwards, OpenWrt `redirect` with target DNAT): TCP/UDP, external port or range, optional source address restriction, internal address + port. A destination picked from the hotspot client list follows that client's MAC address (Android's DHCP server has no static leases), re-resolved by `fwWatch` every 5 s. IPv4 only; no NAT loopback. Rule generation, MAC following, neighbor parsing and validation (including injection attempts) are covered by `portfwd_test.go`.
- **Realtime Graphs** (Status → Realtime Graphs: Load / Bandwidth / Connections, LuCI strings and layout): a sampler reads /proc/loadavg, /proc/net/dev and /proc/net/nf_conntrack every 3 s, only while the page is open, and drops its history after a minute without viewers (like luci-bwc). Rates come from counter deltas; counter resets leave a gap instead of a spike. Parsers covered by `realtime_test.go`.
- **Interception backends** (`intercept.go`, section 0). No behavior change on a rooted device; without root (or with `intercept: "vpn"`) the switch is disabled with the reason, and `/api/toggle` answers `vpn_unavailable` instead of starting cores nothing feeds.
- Every new test (`portfwd_test.go`, `realtime_test.go`, `intercept_test.go`) was confirmed to fail against a deliberately broken implementation.

⚠️ Not verified / to do (**stated honestly, do not treat as done**):
- **Port forwards on the device**: the generated rules are unit-tested, but no connection from the wan side to a hotspot client has been made yet. Check on the SCR01 that the DNAT is hit (`iptables -t nat -vL AWRT_DNAT_A` / `_B`), that the reply leaves through wlan0, and that it still works with the transparent proxy on.
- **Connections graph on the device**: depends on the kernel exposing /proc/net/nf_conntrack (shows "No information available" otherwise). Byte counters are 0 unless `net.netfilter.nf_conntrack_acct=1`.
- **The hotspot client path has not been tested with a real client**: the socks path proves xray + node work; the tproxy (swlan0 PREROUTING) rules are applied, but a run with the hotspot on and a real client is needed to confirm forwarding.
- **netctl (Type-C WAN)**: code complete but **no real role switch has been performed** (it drops ADB; needs a Wi-Fi channel + a physical USB Ethernet adapter). The DHCP client depends on `udhcpc` (not shipped), PPPoE depends on the `rp-pppoe.so` plugin (presence not confirmed). Both are guarded by dry-run.
- **Start on boot is not done**: rebornd runs `reconcile` on startup to restore the last state, but "launch rebornd automatically after boot" is not implemented. Since `/data/adb` is locked, a KSU module cannot be used. Candidates: (1) a companion APK granted root by KSU that waits for su after `BOOT_COMPLETED` and then starts rebornd; (2) investigate whether SCRoot has a post-root hook. **This is the last piece of semi-persistence.**
- The panel is plain HTTP, no HTTPS (acceptable on the LAN).

## 6. How to extend

**Adding a panel page**:
1. Write the page in `frontend/src/pages/Xxx.jsx` (use `api` to call the backend, `useToast`)
2. Add `<Route path="/xxx" .../>` in `App.jsx`
3. Add an entry to `MENU` in `components/Layout.jsx` (with a Tabler icon `Ic` and a label `k`)
4. Backend: register `/api/xxx` in `api.go registerAPI` and write the handler
5. `cd frontend && npm run build && cd ../reborn && go build ...` → redeploy

**Adding an interception backend**: implement `Interceptor` in `intercept.go` (`Available` returns a coded error when it cannot run, `Clear` must be safe when nothing is applied), add it to `backends` and `interModes`, and add the error code to `frontend/src/messages.js`.

**Menus already follow the OpenWrt/LuCI grouping**: Status / Services / Network / System. Hang future features under the matching group, adding collapsible submenus if needed.

**Roadmap (by priority)**:
1. ⭐ **Rootless mode (VpnService + tun2socks)**: companion APK + filling in `vpnBackend` in `intercept.go` (the plug point and the panel gating are in place). This is the heart of the "usable without root" vision and takes priority over everything else. See section 0 for the interception layer abstraction.
2. **Start on boot** (last piece of semi-persistence, see section 5)
3. **Generic device adaptation layer**: abstract AP / uplink / root detection; a one-shot install script that detects KSU / Magisk / no root
4. End-to-end transparent proxy verification + real tproxy forwarding verification (the biggest unverified item right now)
5. Wi-Fi management (SSID / password / channel), DHCP server configuration, NAT loopback for port forwards (port forwards themselves are done)
6. ~~Real-time traffic charts~~ done: Status → Realtime Graphs (a Wireless tab with uplink signal / noise could follow)

## 7. Troubleshooting cheat sheet
- Panel won't open: `adb shell su -M -c 'pgrep -f rebornd'`; check `/data/androidwrt/log/reborn.log`
- New binary won't start: nine times out of ten it's "Text file busy" — run `pkill -f rebornd` first
- `su -c` behaves strangely: switch to a script file + `su -M -c 'sh ...'`
- xray/smartdns won't start: check `/data/androidwrt/log/{xray,smartdns}.log`; make sure `XRAY_LOCATION_ASSET=/data/androidwrt/share`
- Root is gone after a reboot: expected; wait for SCRoot to re-root automatically (or open SCRoot manually), only then can rebornd run
- Proxy is on but no traffic: look in reborn.log for `exited during startup` / `skipped rules missing from geo data files`
- Panel or SSH unreachable from the upstream Wi-Fi / cellular side: the firewall rejects inbound on wan by default, this is expected; reach the panel over USB (`adb forward tcp:9000 tcp:9000`) and open the port under "Network → Firewall → Traffic Rules"
- SSH won't connect: the "SSH Access" interface defaults to lan (hotspot / USB tethering / loopback), so connections from the Wi-Fi client side or cellular side are dropped immediately; after `adb forward tcp:2222 tcp:22`, connecting to 127.0.0.1:2222 always works
- Port forward not reachable: the uplink must be in the wan zone (Network → Firewall → General Settings lists the covered devices); a cellular uplink is usually behind carrier NAT and has no public IPv4; from the hotspot side there is no NAT loopback, so test from outside; a forward that follows a MAC needs the client to be in the neighbor table (`ip neigh show dev swlan0`)
- Realtime Graphs empty: the sampler starts with the page, so the graphs fill in from the right over 3 minutes; "No information available" under Connections means the kernel has no /proc/net/nf_conntrack
- etc/config.json broken by a manual edit: the running config is unaffected and the log shows a warning; fix and save, or restore from the automatic backups in /data/androidwrt/backup/
