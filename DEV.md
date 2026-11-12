# AndroidWrt — Architecture & Development Guide

> Architecture, device notes, build/test workflow, and roadmap for AndroidWrt contributors.
> For the user-facing overview and quick start see [README.md](./README.md).

## 0. What this project does

It turns **any Android device into an OpenWrt-style router system**. The reference launch device is the Samsung **Galaxy 5G Mobile Wi-Fi (SCR01 / SM-H412J, au/KDDI variant)**.

> **Positioning (important): root is not the goal; the router system is.**
> With root → iptables tproxy gives the most complete transparent gateway; **without root → a tun proxy via Android VpnService**, which must also be usable.
> Both modes **share the same proxy engine** (nodes / subscriptions / routing / SmartDNS / panel / config); they differ only in the **interception layer** that decides how traffic gets into Xray.
> The interception layer is a pluggable backend (`Interceptor` in `internal/proxy/intercept.go`):
> - `tproxy` (= `internal/firewall/tproxy.go` + dokodemo tproxy inbound), needs rebornd to run as root
> - `vpn` (planned = companion APK, VpnService + tun2socks → xray socks inbound). The plug point exists; until the app does, it reports `vpn_unavailable` and the panel's master switch stays disabled with that reason
> `supervisor.Reconcile()` starts the cores, then calls the backend picked by `intercept` in etc/config.json (`auto` = tproxy when rebornd is root, vpn otherwise; `tproxy` / `vpn` force one). Everything else stays the same.

End goal: **any Android device / CPE, rooted or not, can be installed as a router system**.

### Editions
| Edition | What it is | Where |
|---|---|---|
| **Lite** (this repo) | An ordinary APK (`org.androidwrt.core`) on a stock, rooted Android. It carries rebornd and the cores as native libraries, installs them into `/data/androidwrt`, starts rebornd after boot and updates itself from a configurable source. | `android/` + `reborn/` |
| **AOSP** (full) | AndroidWrt built into a custom ROM: rebornd as a system service, no root dance, room for the package system (awpk, section 6) and system-level integration. | A separate repository, not started yet |

The Lite app stays a thin layer: it installs, starts and updates; every feature lives in rebornd and the panel. Nothing AOSP-specific (Android.bp, init .rc, sepolicy) goes into this repo.

Core features (modeled on OpenWrt + Passwall + SmartDNS):
- **Transparent proxy** (tproxy) of hotspot (SoftAP) traffic through Xray with split routing
- **SmartDNS** upstream groups / anti-poisoning / speed-tested IP selection
- Node subscriptions, shunt rules, ad blocking
- **Type-C WAN/LAN switching** (DHCP/Static/PPPoE); the built-in Ethernet port as LAN or WAN where Android can switch it (HTC 5G Hub)
- **Online updates** of core binaries and of the Lite app itself
- **Web panel** (React, Aurora-style theme) with login authentication
- **UPnP IGD + NAT-PMP / PCP** (miniupnpd semantics), **Dynamic DNS**, port forwards, firewall
- Status and tools as in LuCI: realtime graphs, processes, kernel log, firewall rules, diagnostics, scheduled tasks, reboot
- Device status: battery, cellular network, hotspot (SoftAP) settings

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
- `swlan0`/`wlan0` are detected automatically by `DetectAPInterface` / `DetectUplink` in `internal/netutil/iface.go`.

### Type-C (confirmed on device)
- `/sys/class/typec/port0/data_role` = `host [device]`, `port_type=[dual]` → **dual-role, switchable**
- Kernel: `CONFIG_USB_MTU3_DUAL_ROLE=y`, `CONFIG_PPPOE=y`, `CONFIG_USB_RTL8152=y`, `CONFIG_USB_NET_AX8817X=y`, `CONFIG_USB_CONFIGFS_RNDIS=y`
- `/system/bin/pppd` and `/dev/ppp` exist → **PPPoE dial-up is possible**
### Modem (confirmed on device)
- Samsung's own RIL on the MediaTek modem: `rild` talks Samsung IPC over `/dev/umts_ipc0` / `umts_ipc1`, not AT. Mobile data, SIMs and APNs therefore go through the Android framework (Lite helper, `content` tool), not a modem port.
- The MTK AT channel `/dev/ttyC0` (`gsm0710muxd_device`) is unused but does not answer `AT`. ⚠️ **Do not write to it**: after one write the port stays EBUSY until the next reboot (the tty waits forever to drain).
- Single-SIM configuration (`persist.radio.multisim.config=ss`, one modem), no eSIM.
- **No SMS, by firmware** (reverse-engineered and tested on the device): `config_sms_capable=false` comes from the static `android.auto_generated_rro_product__` overlay. AOSP's `telephony.sms.send / receive` properties (set with `resetprop -n`: init refuses `setprop`, see below) plus a restart of `com.android.phone` get past AOSP's checks, but Samsung checks again: `SMSDispatcher.sendRawPdu` refuses unless `TelephonyManager.isSmsCapable()` ("[us cdma tablet] Device does not support sending sms.", GENERIC_FAILURE on a real send), and `InboundSmsHandler` needs the IMS SMS setting `sms_receive_sms_without_smscapable`, which its SmsConfig loads seconds after the handler is built (so even patching it through imsservice's `files/smkconfig.json` does not help). Only code injected into the phone process changes that, and `reborn/internal/cellular/sms.go` does so after every boot (`android/lite` `SmsPatch` through `reborn/internal/platform/inject.go`; section 5).
- **Frida**: 16.7.19 works (frida-server and frida-inject); 17.x aborts in `frida_sigchain_compat_validate_signal`. A crash of system_server is fatal here until a reboot (zygote, see the hotspot note below), so whatever runs inside it must catch everything.
- `setprop` from root fails with "SELinux permission check failed": SCRoot switches the kernel to permissive behind init's back, and init's own AVC still enforces. KernelSU-Next's `/data/adb/ksu/bin/resetprop -n` writes the property area directly.

### Wi-Fi and the hotspot (confirmed on device)
- One access point interface (`swlan0`); `vendor.wifi.dualconcurrent.interface` and `vendor.wifiap.wifisharinglite` mean Samsung's Wi-Fi sharing (client + hotspot at once, the repeater setup), not two access points. Android 11 has no bridged AP, so the hotspot runs on **one band at a time**; the radio does 5 GHz as a client (5220 MHz). Wi-Fi country code: CN.
- ⚠️ **Do not start a test hotspot with `cmd wifi start-softap`.** It crashed the tethering module (`ClassCastException: Inet6Address cannot be cast to Inet4Address` in `IpServer`), system_server restarted, and zygote then aborted on every start (`Unsupported st_mode for FD`, a descriptor left behind by SCRoot's KernelSU injection) until a full reboot.
- The system WebView is the AOSP one, **Chromium 83**, never updated (Chrome 121 is installed but cannot be the WebView provider on Android 10+). The Lite app's in-app panel runs on it; see "Old WebViews" in section 6.
- ⚠️ **Keep Wi-Fi on at boot.** `wpa_supplicant` fails to register its HIDL service when it starts after SCRoot has loaded KernelSU (`Failed to register as service supplicant interface`), so Wi-Fi that is off at boot cannot be turned on until the next reboot. Wi-Fi that is on at boot starts before SCRoot and keeps working.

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
├── scripts/                  i18n.mjs (LuCI catalog sync/build), check.sh (SPDX + Go tests/vet + full build)
├── reborn/                   Go daemon rebornd (module github.com/AndroidWrt/core/reborn)
│   ├── main.go               thin entrypoint: embed web/, parse flags, call server.Run
│   ├── internal/
│   │   ├── sys/              paths, exec helpers, atomic fs writes, coded errors, text helpers
│   │   ├── config/           Config/NetCfg models, defaults, persistence + hot reload (etc/config.json, etc/network.json)
│   │   ├── httpx/            JSON response helpers, SHA-256 auth + token sessions + auth middleware
│   │   ├── netutil/          interface/AP/uplink detection, /proc/net parsers, HTTP client, Android DNS resolver
│   │   ├── firewall/         TPROXY rules (tproxy.go), A/B chain firewall (firewall.go), MAC-following port forwards (portfwd.go)
│   │   ├── platform/         Platform interface, root agent IPC (agent.go), frida inject (inject.go), capability map (caps.go), Android cellular/SMS/procs/diag/realtime/sysinfo
│   │   ├── network/          interfaces, Type-C/WAN (typec.go), built-in Ethernet LAN/WAN switch (ethport.go)
│   │   ├── cellular/         SIMs, APNs, per-SIM data plan usage/cut-off/alerts (cellular.go), SMS spool/send/patch (sms.go)
│   │   ├── proxy/            Xray/SmartDNS config, geoip/geosite probing, links, subscriptions, TCPing, rule lists, interception backends (intercept.go), supervisor Reconcile loop
│   │   ├── services/         built-in SSH/SFTP (sshd.go), UPnP IGD + NAT-PMP/PCP (upnp*.go), Dynamic DNS (ddns.go), Vixie cron (cron.go)
│   │   ├── ops/              backup/restore/reset (backup.go), core updater (updater.go), Lite APK self-update (liteupdate.go)
│   │   └── server/           wiring hooks (daemon.go), dashboard status snapshot (status.go), HTTP routes/handlers (routes.go)
│   └── web/                  ← Vite build output (embedded via go:embed, do not edit by hand)
├── frontend/                 React + Vite source (LuCI structure / Aurora style)
│   ├── vite.config.js        @ alias → frontend/src, Chromium 83 CSS/JS fallbacks, outDir → ../reborn/web
│   └── src/
│       ├── main.jsx  App.jsx  styles.css
│       ├── lib/              api, format, hooks, i18n, messages, theme
│       ├── components/       Layout, Logo, Form (incl. ListBox), Gate, LineChart, Modal, RichText, Table, Tabs, Toast, Copyright
│       ├── pages/            Login + status/, services/ (incl. services/proxy/), network/, system/
│       └── locales/          generated JSON catalogs (scripts/i18n.mjs)
├── cores/                    core binaries (self-contained, large files git-ignored)
│   ├── MANIFEST.md           versions / sources / SHA-256
│   ├── fetch-cores.sh        re-download xray/smartdns/geo/frida-inject
│   ├── xray/{xray,geoip.dat,geosite.dat}
│   ├── smartdns/smartdns
│   └── frida/frida-inject
├── android/
│   ├── build.sh              Lite APK build without Gradle (aapt2 / javac / d8 / zipalign / apksigner) + update manifest
│   └── lite/                 the AndroidWrt Lite app (org.androidwrt.core), plain Java, no AndroidX
│       ├── hidden/           hidden-API subclass (org/androidwrt/core/sms/SmsTelephonyManager.java), built against hidden/stubs
│       └── src/org/androidwrt/core/
│           ├── ui/           MainActivity (status/root/autostart screen), PanelActivity (in-app WebView + download bridge)
│           ├── boot/         BootReceiver, StarterService (wait root + install + start rebornd), AlertReceiver
│           ├── helper/       app_process root helper (Helper, Hotspot, Telephony)
│           ├── sms/          SmsReceiver (spool), SmsSender (broadcast send), SmsPatch (com.android.phone in-memory patch)
│           └── util/         Prefs, Root, Installer, Hidden
├── deploy/
│   ├── deploy.sh             Mac side: push + install + start (--full includes cores, --apk installs the Lite app instead)
│   └── device/               device-side scripts (run as root)
│       ├── install.sh        first-time install into /data/androidwrt
│       ├── redeploy.sh       update rebornd and restart
│       └── boot.sh           start-on-boot stub
├── build.sh                  one-shot build (frontend → backend)
└── dist/                     build output rebornd (android/arm64)
```

### Reconcile() is the core state machine
`internal/proxy/supervisor.go: Reconcile(cfg)` acts on `cfg.Enabled`:
- On → pick the interception backend (refuse early if it cannot run here) → generate configs → start smartdns → start xray → confirm the cores survive startup (`sys.Proc.Settle`) → backend `Apply()` (tproxy: `firewall.ApplyTproxy()`); if any step fails, everything falls back to "off", never leaving TPROXY rules pointing at a dead port
- Off → every backend's `Clear()` (tproxy: `firewall.ClearTproxy()` + `firewall.TeardownRouting()`, which also removes leftovers of a previous rebornd) + kill processes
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
Unit tests: run directly on macOS/Linux via `cd reborn && go test -race ./...` (Linux-only `syscall.IPMreqn` socket options are isolated in `internal/services/upnp_mcast_linux.go`) and check Android compilation with `GOOS=android GOARCH=arm64 go vet ./...`. On-device runs can also compile `go test -c` for `android/arm64` per internal package.
Core binaries are in `cores/` (`cores/fetch-cores.sh` re-downloads them, `cores/MANIFEST.md` lists versions and SHA-256).

### Deploy
```bash
./deploy/deploy.sh          # update rebornd only and restart
./deploy/deploy.sh --full   # also (re)install core binaries xray/smartdns/geo
```
`deploy.sh` does: push to `/data/local/tmp` → `su -M -c sh install/redeploy.sh` → `adb forward tcp:9000`.
Device-side scripts are in `deploy/device/`: `install.sh` (first-time setup of `/data/androidwrt/{bin,share,run,log}`), `redeploy.sh` (**pkill first, then overwrite**, otherwise "Text file busy"), `boot.sh` (start-on-boot stub).
Panel: `http://127.0.0.1:9000` (adb forward) or on the device at `http://<wlan0-ip>:9000`. Default **admin/admin**.

### Lite APK
```bash
./build.sh && ./android/build.sh
./deploy/deploy.sh --apk    # adb install -r + start; or install the APK on the device and tap "Start AndroidWrt"
```
- Needs the Android SDK (`ANDROID_HOME`, auto-detecting `~/Android/Sdk` and `~/Library/Android/sdk`) with `build-tools;35.0.0` and `platforms;android-30`, and a JDK. It bundles `dist/rebornd`, `LICENSE`, and `NOTICE` (in `assets/`), plus xray / smartdns / geo from `cores/` when present (a missing one is skipped with a warning, so run `cores/fetch-cores.sh` before a release). Vite also copies `LICENSE` and `NOTICE` into `reborn/web/` during `./build.sh`.
- Output: `dist/androidwrt-lite.apk`, the same file as `dist/androidwrt-lite-<version>.apk`, and the update manifest `dist/androidwrt-lite.json` (`versionCode`, `versionName`, relative `url`, `sha256`, `size`).
- `VERSION_NAME` / `VERSION_CODE` come from the environment; **`VERSION_CODE` must grow with every release**, otherwise no update is offered.
- Signing: releases set `LITE_KEYSTORE`, `LITE_KEYSTORE_PASS`, `LITE_KEY_ALIAS` (and `LITE_KEY_PASS` if it differs). Android installs an update only over an APK signed with the same key, so **keep the release key safe and never change it**. Without these variables the build is signed with a local debug key (`~/.android/androidwrt-debug.keystore`) and says so: fine for testing, never publish it.
- On first start, grant root to the app in KernelSU / Magisk. "Start at boot" (on by default) waits up to 15 minutes for root after boot (SCRoot needs about a minute), then installs and starts.

### Publishing a Lite update
Upload `androidwrt-lite-<version>.apk` and `androidwrt-lite.json` into the same directory of the update source: the manifest's `url` is relative, so the two only need to sit next to each other (an absolute URL works too). The manifest is the only file replaced in place, so serve it with a short cache lifetime (e.g. `Cache-Control: max-age=300`); versioned APKs can be cached forever.
**The official source (a Cloudflare R2 bucket) does not exist yet.** `defaultLiteSource` in `reborn/internal/ops/liteupdate.go` is empty; until it is set, or a source is entered under System → Software → AndroidWrt Lite, "Check for updates" and "Install update" are greyed out with "No update source is configured yet."
What an update does: rebornd downloads the APK to /data/local/tmp, checks its size and SHA-256 against the manifest, runs `pm install -r` as root, then starts the app's StarterService. The app copies the new rebornd / cores into /data/androidwrt/bin and restarts rebornd, only if its binary changed. With "Install updates automatically" on (default), rebornd checks once a day.

## 5. Current status

### Verified subsystems
- SCRoot temporary root + KernelSU, `su` works, SELinux Permissive
- rebornd builds/deploys/runs, listens on :9000; root capability detection (`isRoot`) → Root / No root tag in the panel + root-only features greyed out without root
- Full login auth path (no token → 401, login returns a token, wrong password → 401, config does not leak the hash)
- **Proxy verified end to end**: imported a real VLESS-Reality node → through xray socks (1080) the measured egress IP = node IP, Google returns 200; smartdns (5335) resolves domestic and overseas domains correctly. The whole xray (reality) + smartdns + routing chain works.
- React panel: **clean Aurora/Vercel-style theme** (dark #05070e, small radii, thin borders, Tabler monochrome icons), **light/dark themes** with a toggle, embedded in rebornd
- **i18n**: the English source string is the msgid (same as LuCI gettext); `scripts/i18n.mjs` reuses the official OpenWrt LuCI translations (42 languages), with AndroidWrt-specific strings maintained in `frontend/po/*/awrt.po`; the language setting is stored server-side (same as luci.main.lang)
- **The overview takes a router's point of view** (System → Network → Clients → Services); the proxy is just one section under Services — AndroidWrt is a router system, not an xray tool
- Pages: Overview / Routing / System Log / Proxy / Shunt / SmartDNS / Interfaces / Wireless / Type-C / System info / Core updates / Account; menus follow the OpenWrt LuCI structure (Status / Services / Network / System)
- **Passwall-aligned proxy app**: Basic Settings / Node List / Node Subscribe / Rule Manage / Access control / Other Settings. Single-node and shunt modes verified via socks + xray access logs (direct / default node / blackhole targets all follow the rules); 5 rule lists downloaded successfully through the proxy.
- **SSH**: password/public key login (including a negative test: rejected after the key is removed), PTY and window size, exec exit codes, SFTP, scp, -L/-R forwarding (binds only to 127.0.0.1 when gateway ports are off), password auth toggle, lan/wan interface restriction (connections to the wlan0 address are rejected).
- **Config**: moved to etc/ (old config.json and netctl.json are migrated automatically, mode 0600), external edits hot-reload within 2 seconds, invalid JSON is not applied.
- **Backup/restore/reset**: round-trip restore works; malicious archives (path traversal / absolute paths / symlinks / missing config.json) are all rejected; covered by unit tests that were confirmed to fail against a broken implementation.
- **Firewall**: tested from a Mac on the same Wi-Fi — before enabling, the panel was reachable over IPv4 and public IPv6; after enabling, both were rejected (same for SSH and the system's own 8080/8443); ping / ping6 allowed by the default rules; user rules allow only the specified subnets and ports; USB (adb) access unaffected; the device's own outbound traffic and the proxy work normally. Rule generation is covered by unit tests that were confirmed to fail against a broken implementation.

**Unit-tested + exercised on a Linux build (not yet verified end-to-end on the SCR01):**
- **Port forwards** (Network → Firewall → Port Forwards, OpenWrt `redirect` with target DNAT): TCP/UDP, external port or range, optional source address restriction, internal address + port. A destination picked from the hotspot client list follows that client's MAC address (Android's DHCP server has no static leases), re-resolved by `FirewallWatch` every 5 s. IPv4 only; no NAT loopback. Rule generation, MAC following, neighbor parsing and validation (including injection attempts) are covered by `internal/firewall/portfwd_test.go`.
- **Realtime Graphs** (Status → Realtime Graphs: Load / Bandwidth / Connections, LuCI strings and layout): a sampler reads /proc/loadavg, /proc/net/dev and /proc/net/nf_conntrack every 3 s, only while the page is open, and drops its history after a minute without viewers (like luci-bwc). Rates come from counter deltas; counter resets leave a gap instead of a spike. Parsers covered by `internal/platform/realtime_test.go`.
- **Interception backends** (`internal/proxy/intercept.go`, section 0). No behavior change on a rooted device; without root (or with `intercept: "vpn"`) the switch is disabled with the reason, and `/api/toggle` answers `vpn_unavailable` instead of starting cores nothing feeds.
- **Capability model** (`internal/platform/caps.go`, `status.caps`): a feature the device cannot do stays visible, greyed out, with the reason (no root, Lite app missing, no battery / modem / conntrack, tool missing, no update source). `Gate` / `CapButton` in the frontend. Each Lite update state is produced in `internal/platform/caps_test.go`.
- **Device status**: battery card on the Overview (sysfs, dumpsys fallback), Network → Cellular Network (operator, RAT, LTE / NR signal with quality bars, data usage). The telephony parser is tested with samples written from the AOSP 11 `toString()` formats, not with a dump captured on the SCR01.
- **Network → Wireless**: hotspot overview, SoftAP settings (SSID, password, security, band, channel, hidden, max clients, auto shutdown) and blocking a client, through the Lite app's helper (`IWifiManager.get/setSoftApConfiguration` via app_process as root, restart through TetheringManager). Validation is tested; the helper itself has not run on any device.
- **Services → UPnP IGD & PCP** (luci-app-upnp layout): IGDv1 SSDP / SOAP, NAT-PMP, PCP MAP / ANNOUNCE; ACL (default: 1024-65535 allowed, everything else denied), secure mode, static port forwards take precedence, at most 256 maps, lease expiry, a warning when the uplink is behind carrier NAT. `internal/services/upnp_test.go` includes a loopback run over real sockets (M-SEARCH → description → SOAP AddPortMapping → NAT-PMP).
- **Services → Dynamic DNS**: Cloudflare, Alibaba Cloud DNS (signature checked against the documentation's worked example), DNSPod (Tencent Cloud TC3 signature; only self-consistent, the documentation's sample keys are masked), DuckDNS, custom URL. Address from a web echo service or an interface; optional via the proxy. Tested against mock servers, not with real accounts.
- **Status → Processes / Kernel Log / Firewall**, **Network → Diagnostics** (ping, traceroute, nslookup), **System → Scheduled Tasks** (Vixie cron: day-of-month / day-of-week OR rule, names, `@reboot`; invalid lines are rejected), **System → Reboot**.
- **Lite app** (section 4): built and inspected (aapt2 badging, dex contents). Its install script was run on Linux against a temporary directory: fresh install → started; unchanged → left running; new binary → replaced and restarted. The update path was run end to end against a local HTTP server serving the real build output (manifest → download → checksum → install step stubbed).

**Verified on the SCR01 (cellular management, Lite app, direct boot, WebView & SMS):**
- **Lite app on the device**: installed, root granted in KernelSU-Next (Superuser → AndroidWrt Lite; KernelSU never prompts), started rebornd. An `adb install -r` of a newer APK triggers `MY_PACKAGE_REPLACED`: with an unchanged rebornd it is left running, with a new one it is replaced and restarted within seconds. A manual start (`reason manual`, the app's Restart button, `deploy.sh --apk`) always restarts rebornd.
- **Lite main screen**: designed with panel colors, light / dark theme, root state, and a root help card with a button to the root manager. Checked on the device in every state: dark and light, without root (red chip, help card, its button opens KernelSU-Next) and with root, running and not running; its Start button brings rebornd up through the app's own root.
- **SIMs**: the slot list (one slot here), mobile data and data roaming switched off and on through the API, each step confirmed in `settings global mobile_data` / `data_roaming`; setting the data SIM runs on the device but switches nothing on a single-SIM phone.
- **APNs**: list, add, edit, set preferred and back, delete through the API, each step confirmed with `content query`; values with colons and commas survive; deleting another operator's APN is refused (400).
- **Data plans**: the whole state machine on the device by setting the counter (no cellular service here, so no real traffic): warning at the threshold, limit → mobile data off, the user turning it back on is respected, raising the limit re-arms, lowering it cuts off again, raising it while cut off restores. Each step confirmed in `mobile_data`, the system log and the notifications the Lite app posted. Unit tests cover the cycle dates, counter deltas (first sample, recreated interface, reboot), the content tool's output and the state machine.
- **Dual band**: the helper reports the bands the access point supports and whether it can run 2.4 and 5 GHz at once (bridged AP, Android 12+ with driver support); Network → Wireless offers only those bands, and "2.4 GHz and 5 GHz at the same time" with a channel per band where supported. Name and password stay shared between the bands: Android's SoftApConfiguration has one of each. On the SCR01 (Android 11, one AP interface) the choice is one band at a time: on the device the helper reports bands 2.4 / 5 GHz and no dual band, and Network → Wireless offers exactly auto / 2.4 / 5 GHz with the one-band note.
- **Start on boot before the first unlock**: the boot receiver, the starter service and the alert receiver are direct-boot aware; settings, the extracted geo data and the start script live in device-protected storage. Found on the SCR01: with a lock screen PIN, Android sends BOOT_COMPLETED only after the first unlock, so AndroidWrt stayed down after a reboot until someone unlocked the device. On the SCR01: rebooted with the PIN set and left locked (RUNNING_LOCKED, lock screen showing): root after about 57 s, rebornd about 1 s later (`start (boot): 0 started`), transparent proxy restored, panel answering, proxy egress through the node.
- **Panel inside the app**: "Open web panel" opens a WebView instead of the browser; links that leave the panel still go to the browser; file uploads go through the system picker and backup downloads through the `AndroidWrtApp.saveFile` bridge (a WebView ignores blob: download links), saved to Download/AndroidWrt on Android 10+ (the SCR01's document picker has no storage locations, so "save as" cannot save there). On the SCR01: login, the menu, the overview bars, a backup saved and compared with the API's backup (same files, same config.json; deleted afterwards), the restore picker opened and cancelled twice.
- **Old WebViews** (found through the above: the SCR01's WebView is Chromium 83): the sidebar menu could not scroll on a phone (a column flex item without `min-height:0`, plus logical insets the engine lacks), progress bars had no fill (color-mix()), spacing was missing (flexbox gap). A build-time PostCSS plugin in frontend/vite.config.js now adds fallbacks, and the JS target includes chrome83.
- **License**: LICENSE (AndroidWrt License), NOTICE, copyright headers on all source files, the notice in the panel, the app and the SSH banner.
- **SMS design & in-process patch on the SCR01**:
  - The Lite app holds RECEIVE_SMS / SEND_SMS (hard-restricted; rebornd grants them as root and, for an APK installed through the system installer, has the helper allow them first). It is not the default SMS app, so messages are kept by rebornd (sms/messages.json), not in the telephony provider. Incoming: SmsReceiver writes one JSON file per message into its device-protected spool directory, rebornd collects it every 2 s. Outgoing: rebornd → `am broadcast` → SmsSender → SmsManager; each part's result comes back through the spool; no result in 3 min = failed.
  - Panel: conversations, thread view, sending with a part counter (GSM 7-bit / UCS-2), statuses and failure reasons, unread badge in the menu, settings and a reception test; checked in a desktop and a phone-width browser with sample data through a local proxy.
  - Mechanism (`reborn/internal/platform/inject.go`): frida-inject 16.7.19 (shipped in the APK, installed as `bin/frida-inject`) loads a short script into the target, which opens the Lite APK in a class loader whose parent is the target's own (telephony) and calls `<patch>.apply()`. The patch changes objects in memory and returns JSON (the helper's reply format); rebornd then ends frida-inject with SIGTERM, which unloads Frida from the target. On the SCR01: SmsPatch 1.2 s in `com.android.phone`, no `frida` mapping left in the process afterwards, not restarted. The APK grows from 21 to 43 MB.
  - `SmsPatch` (`internal/cellular/sms.go`): only where `config_sms_capable` is false; builds with SMS on are never injected (a test fails if they are). In each phone process: `mSmsReceiveDisabled=false` on the GSM / CDMA inbound handlers; `mSmsSendDisabled=false`, `mSmsCapable=true` and a TelephonyManager subclass whose `isSmsCapable()` is true (`SmsTelephonyManager`, built against a stub for the hidden constructor) on the GSM / CDMA / IMS dispatchers. Samsung's `sendRawPdu` reads that field, so the swap is enough and nothing stays hooked. A new phone process (pid) is patched again; a failure is retried twice, 30 s apart. The probe waits for the first unlock: before it the framework keeps incoming messages in its raw table (and shows its own "new message" notification) and delivers them at the unlock. On the SCR01: an injected message went framework → `SMS_RECEIVED` → `SmsReceiver`; a send went through `GsmSMSDispatcher.sendSms` to the RIL and failed only for no service (`SS=1`), no "[us cdma tablet]" any more.

**Verified on the HTC 5G Hub (Ethernet LAN/WAN switching):**
- **Device**: HTC 5G Hub (`htc_rtx`, Snapdragon 855, Android 9, A/B, legacy system-as-root), bootloader unlocked, Magisk (31.1). The RJ45 port is `eth0` (r8152 on an internal USB bus). Magisk 31.1 has no root prompt: the Lite app's uid is granted in Magisk's `policies` table ahead of time.
- **How HTC switches the port** (its `ethernet-service`, read from the vdex with the SDK's dexdump): whenever the link comes up, `persist.sys.eth_tether=true` starts tethering type 4 on the port (Android's DHCP server and NAT: LAN), anything else creates the Ethernet network with Android's DHCP client (WAN). The value is read only at link up. AOSP's ethernet-service has no such property: there the port is always WAN.
- **`internal/network/ethport.go`**: supported only where the vendor service contains the property and an `eth` interface exists (otherwise greyed out with the reason). A switch takes the link down under the old value (the service ends tethering, or its network and DHCP client), sets the property (setprop, resetprop as fallback), and brings the link back up, also when setting failed. In LAN mode the firewall puts the port in the lan zone, so its clients reach DHCP, DNS and the panel; other Ethernet interfaces stay wan. Panel: Network → Type-C / WAN → Ethernet port. On the device without a cable: LAN → WAN → LAN, the property followed, the service saw link down / up, the firewall moved eth0 between the zones within a second; the role survives a reboot, and AndroidWrt starts on boot under Magisk 31.1.
- **Not yet**: the transparent proxy intercepts one interface (the hotspot), so devices on the port in LAN mode go out directly, not through the proxy. WAN mode is DHCP only (Android's client); static and PPPoE on this port are not wired up.

### Android & kernel implementation notes
- xray DNS config: a DNS server with a port must be an object `{address,port}`; the string `"127.0.0.1:5353"` is parsed as a URL and fails.
- **smartdns default port is 5335**: 5353 is taken by Android mDNS and binding fails.
- **Do not set SO_MARK** on xray outbounds: Android uses per-network/per-uid routing tables, the main table has no default route, and marking leads to "network unreachable" (only swlan0 is proxied right now, there is no loopback, so no mark is needed).
- `Proc.alive()` must use `syscall.Signal(0)`; passing `nil` always reports the process as dead.
- `killStray` must wait for the process to actually exit before restarting, otherwise "Address in use"; on startup rebornd first runs `cleanupStaleCores()` to kill orphaned cores.
- **The SCR01 kernel has no xt_multiport**: every `-m multiport` fails, so port rules must be applied one `--dport` at a time (`ipt.portRules`).
- **xray refuses to start if a category is missing from the geo files** (the v2fly geosite bundled with xray has no `gfw`, and geoip has only 18 categories): check with `geoAvailable` before generating the config, and fall back to the downloaded gfwlist.txt for the GFW list.
- **IPv4-mapped prefixes like `::ffff:0:0/96` are rejected by xray as IPv4 prefixes**: filter them out when generating IP rules (iptables is unaffected).
- **A core startup failure must roll back**: when xray fails to start, TPROXY rules are rolled back so hotspot clients never lose connectivity.
- SFTP: after `sftp.Server.Serve()` returns, do not call `srv.Close()` first; that closes the channel before the client receives the exit status (scp reports 1).
- Always pass `-w` to iptables: netd often holds the xtables lock, and without waiting for it commands simply fail.
- Android has no /etc/protocols: protocol names like `-p igmp` are not recognized; use protocol numbers (igmp=2, esp=50).
- The firewall's wan zone contains only "uplink" interfaces (default network + wlan*/eth*/ppp*): non-default cellular networks (IMS, ePDG) are not in any zone, otherwise inbound SMS / VoLTE traffic would be blocked.
- `fwActiveGen()` reads which chain set (`_A` or `_B`) is hooked into INPUT and builds the other one, preventing traffic disruption on restarts.
- With the transparent proxy on, replies of connections opened from outside (port forwards to a hotspot client) arrive on swlan0; REBORN returns REPLY-direction packets first so they are not TPROXYed into xray.
- tproxy availability is `geteuid() == 0`, not "su works": rebornd runs iptables / ip itself.
- **rebornd's own DNS lookups on Android**: with `CGO_ENABLED=0`, Go reads `/etc/resolv.conf` (absent on Android) and falls back to `127.0.0.1:53`. `internal/netutil/resolver.go` routes rebornd's lookups to SmartDNS when running, then configured plain-IP upstreams, then `1.1.1.1` / `8.8.8.8`.

### Pending hardware verification & known limitations
- **SMS on a device whose build has SMS on**: there is none here. A real send with a result from the modem, and a real incoming message, have not run anywhere yet (the SCR01's SIM never registers). Messages that arrive between boot and the patch (about a minute) are dropped by the SCR01's framework.
- **Hotspot settings & in-app restore**: saving hotspot settings (avoiding the tethering crash noted in section 1) and an actual restore from the in-app panel remain unverified on-device. Dual band needs an Android 12+ device whose driver supports a bridged AP.
- **Counting real cellular traffic**: the SIM in the SCR01 never registered (out of service since boot), so usage has only been driven through the counter correction and the unit tests.
- **Choosing the data SIM on a dual-SIM phone**: there is no second slot on the SCR01.
- **APN "Reset to defaults"**: not run on the device, as it would remove the manually added APNs.
- **Additional SCR01 checks**: start after boot with SCRoot's delayed root, self-update via `pm install`, hotspot helper on Samsung's Android 11, battery/cellular parsing on real output, UPnP/PCP with a real hotspot client, DDNS with real accounts, and `svc power reboot`.
- **rebornd surviving the app being killed**: with an in-place su (KernelSU style) the start script would sit in the app's process group, which Android kills together with the app; the script therefore moves itself to the root cgroups before starting rebornd. Check on the SCR01 that rebornd survives force-stopping the app (`am force-stop org.androidwrt.core`).
- **Full-cone NAT: blocked.** It needs kernel support (`xt_FULLCONENAT` or an nftables fullcone module), which the SCR01's stock kernel is unlikely to have; check `/proc/net/ip_tables_targets` on the device before choosing an approach. Until then UPnP / NAT-PMP / PCP cover the common cases (games, P2P) with explicit maps.
- **Port forwards on the device**: the generated rules are unit-tested, but no connection from the wan side to a hotspot client has been made yet. Check on the SCR01 that the DNAT is hit (`iptables -t nat -vL AWRT_DNAT_A` / `_B`), that the reply leaves through wlan0, and that it still works with the transparent proxy on.
- **Connections graph on the device**: depends on the kernel exposing `/proc/net/nf_conntrack` (shows "No information available" otherwise). Byte counters are 0 unless `net.netfilter.nf_conntrack_acct=1`.
- **The hotspot client path has not been tested with a real client**: the socks path proves xray + node work; the tproxy (swlan0 PREROUTING) rules are applied, but a run with the hotspot on and a real client is needed to confirm forwarding.
- **netctl (Type-C WAN)**: code complete but **no real role switch has been performed** (it drops ADB; needs a Wi-Fi channel + a physical USB Ethernet adapter). The DHCP client depends on `udhcpc` (not shipped), PPPoE depends on the `rp-pppoe.so` plugin (presence not confirmed). Both are guarded by dry-run.
- **Start on boot after SCRoot fails**: SCRoot's exploit can fail in a boot (`RECLAIM_MISS`, retries blocked until reboot); then there is no root and AndroidWrt stays down until the next reboot. `deploy/device/boot.sh` remains for starting by hand.
- The panel is plain HTTP, no HTTPS (acceptable on the LAN).

## 6. How to extend

**Adding a panel page**:
1. Write the page in `frontend/src/pages/<group>/Xxx.jsx` (use `api` from `@/lib/api`, `useToast`)
2. Add `<Route path="/xxx" .../>` in `frontend/src/App.jsx`
3. Add an entry to `MENU` in `frontend/src/components/Layout.jsx` (with a Tabler icon `Ic` and a label `k`)
4. Backend: register `/api/xxx` in `internal/server/routes.go` `RegisterRoutes` and write the handler
5. `cd frontend && npm run build && cd ../reborn && go build ...` → redeploy

**Old WebViews**: the in-app panel must work on Chromium 83 (section 1). frontend/vite.config.js adds fallbacks at build time, before each original: physical insets for logical ones (with [dir="rtl"] rules), -start / -end longhands for the padding- / margin-inline / -block shorthands, translucent tokens for color-mix() (which moves under @supports, because a declaration holding var() is valid at parse time and would override the fallback), and margins for flexbox gap under `html.no-flex-gap`, set by src/main.jsx. Flex items next to bare text need a hand-written `.no-flex-gap` rule (end of styles.css). Check a page at phone width in the app, not only in a desktop browser.

**Copyright headers**: every source file starts with the three-line header (`SPDX-License-Identifier: LicenseRef-AndroidWrt`, the copyright line, the reminder of the terms), in the comment style of its language; after a shebang, an XML declaration or a doctype. New files carry it too. LICENSE is the AndroidWrt License; NOTICE lists the third-party components with their licenses and has to be updated when a dependency, a bundled binary or reused text is added. The panel (sidebar, login page), the Lite app and the SSH banner show the copyright notice and the link to androidwrt.org, as LICENSE section 3b requires of every build.

**Adding a capability**: compute it in `ComputeCaps()` (`internal/platform/caps.go`) as `Cap{OK}` or `Cap{Reason: "<code>"}`, add the code to `ERRORS` in `frontend/src/lib/messages.js`, and wrap the control in `<Gate cap={status.caps.x}>` or use `<CapButton cap=…>`. Never hide a feature the device lacks.

**Adding an interception backend**: implement `Interceptor` in `internal/proxy/intercept.go` (`Available` returns a coded error when it cannot run, `Clear` must be safe when nothing is applied), add it to `backends` and `interModes`, and add the error code to `frontend/src/lib/messages.js`.

**Menus already follow the OpenWrt/LuCI grouping**: Status / Services / Network / System. Hang future features under the matching group, adding collapsible submenus if needed.

**Roadmap (by priority)**:
1. ⭐ **Rootless mode (VpnService + tun2socks)**: VpnService in the Lite app + filling in `vpnBackend` in `internal/proxy/intercept.go` (the plug point and the panel gating are in place). This is the heart of the "usable without root" vision. See section 0 for the interception layer abstraction.
2. **Verify round 3 on the SCR01** (section 5): Lite app, start on boot, self-update, hotspot helper, UPnP, DDNS
3. **Official update source**: once the Cloudflare R2 bucket exists, set `defaultLiteSource` in `reborn/internal/ops/liteupdate.go`
4. End-to-end transparent proxy verification + real tproxy forwarding verification
5. **Full-cone NAT** after the kernel check (section 5)
6. **Generic device adaptation layer**: started as the `Platform` interface (`internal/platform/platform.go`); next, AP / uplink detection behind it and KSU / Magisk / no-root detection
7. DHCP server configuration, NAT loopback for port forwards
8. **AOSP edition** (separate repo) with the package system below

### Package system (awpk): design only, for the AOSP edition
Decided: a hybrid model, built in the AOSP edition. The Lite APK gets no package system.
- An `.awpk` is a signed zip: `manifest.json` (id, version, API level, declared permissions, menu entries), optional `main.js` (TypeScript compiled to JS), optional `ui/` (a panel page bundle), optional `bin/<abi>/` (native services).
- Scripts run inside rebornd in a JS sandbox (goja, pure Go, so `CGO_ENABLED=0` stays): no file system or process access, only a capability-scoped API (its own config section, HTTP routes under `/api/pkg/<id>/`, timers, logging, the firewall / DNS hooks it declared).
- Native services are supervised by rebornd like xray / smartdns (start, stop, restart, logs); their binaries are checked against the hashes in the manifest.
- Android components (APKs) inside a package: a later (2.0) extension of the AOSP edition, where the system can install them as part of the package.
- Packages and the repository index are signed (ed25519). System → Software becomes the package manager (the luci-app-package-manager strings are already reused).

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
- A control is greyed out: the label on it says why (`status.caps`). "Needs the AndroidWrt Lite app" → install the APK; "Requires root" → rebornd is not running as root
- The Lite app does not bring AndroidWrt up after boot: grant root to the app in KernelSU; the notification says "Waiting for root…" until SCRoot has finished (it gives up after 15 minutes); `adb logcat -s AndroidWrt`
- KernelSU-Next lists an app that is gone, or not the one just installed (e.g. after the package name changed): its Superuser list is cached; `adb shell am force-stop com.rifsxd.ksunext` and open it again
- A Lite update fails with `INSTALL_FAILED_UPDATE_INCOMPATIBLE`: the installed app was signed with another key (debug vs release). Uninstall the app once and install the release build; `/data/androidwrt` (config, logs) is outside the app and stays
- UPnP maps are refused: the page warns when the uplink address is private (carrier NAT); ports below 1024 are denied by the default ACL; in secure mode a client can only map to itself
- etc/config.json broken by a manual edit: the running config is unaffected and the log shows a warning; fix and save, or restore from the automatic backups in /data/androidwrt/backup/
