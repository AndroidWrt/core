<div align="center">

<picture>
  <source media="(prefers-color-scheme: dark)" srcset="docs/AndroidWrt-dark.svg">
  <img src="docs/AndroidWrt.svg" width="300" alt="AndroidWrt">
</picture>

**Turn an Android device into an OpenWrt-style router**

LuCI-style web panel · Firewall · UPnP / PCP · Dynamic DNS · SSH · Transparent proxy · SmartDNS · Type-C WAN

Launch device: Samsung SCR01 (au 5G Mobile Wi-Fi)

[androidwrt.org](https://androidwrt.org)

</div>

---

## What is this

AndroidWrt aims to **turn any Android device into a reasonably complete router system**, managed from a single **web panel** (menus and terminology aligned with OpenWrt LuCI, Aurora-style UI), with a feature set modeled on **OpenWrt + Passwall + SmartDNS**.

> **Root is a means, not the goal.** The core of the project is the Android router system itself. On **rooted** devices it delivers the most complete transparent proxy gateway; devices **without root** should still be usable (via Android VpnService, see "Operating modes" below).

Core features:

- 🖥️ **LuCI-style panel**: four menu groups (Status / Services / Network / System), reuses the official LuCI translations, 42 languages (including RTL)
- 🧱 **Firewall**: OpenWrt-aligned zones (lan accept / wan reject) and traffic rules; blocks access from the public network to the panel, SSH and other local services by default
- 🔀 **Port forwards**: open a port on the uplink to a hotspot client (DNAT, TCP/UDP, port ranges); a forward can follow a client by MAC address, since Android's hotspot has no static DHCP leases
- 🎮 **UPnP IGD & PCP**: hotspot clients (consoles, P2P apps) open their own port maps via UPnP IGD, NAT-PMP or PCP, limited by an access control list, as with miniupnpd
- 🏷️ **Dynamic DNS**: keeps a host name on the changing public address (Cloudflare, Alibaba Cloud DNS, DNSPod, DuckDNS or a custom update URL)
- 📶 **Device status**: battery, cellular network (operator, LTE / 5G signal, data usage) and the hotspot's own settings (SSID, password, band, clients)
- 📨 **SMS**: conversations in the panel, sending and receiving through the Lite app, an unread badge and a notification on the device. On builds that ship with SMS turned off (the SCR01), AndroidWrt turns it back on inside the running phone service after every boot, without restarting it; builds with SMS on are left alone
- 📱 **Cellular management**: SIM slots and the data SIM on dual-SIM phones, mobile data and roaming switches, the APN list; a data plan per SIM with a monthly allowance, a warning and an optional cut-off, with alerts in the panel, the system log and as a notification on the device
- 🔑 **SSH**: built-in SSH server (Dropbear-like behavior: interface binding, password/public key login, port forwarding), with SFTP / scp
- 🗂️ **Config files**: everything lives under `etc/`; edit directly over SSH/SFTP and changes apply on save; one-click backup / restore / factory reset in the panel
- 🌐 **Transparent proxy**: hotspot (SoftAP) client traffic is routed through Xray (TPROXY) with smart split routing, no per-device setup needed
- 🧭 **Proxy and routing**: structure mirrors Passwall (Basic Settings / Node List / Node Subscribe / Rule Manage / Access control / Other Settings), with shunt rules, GFW / China lists and per-client access control
- 🛡️ **SmartDNS**: separate domestic and overseas upstream groups, overseas queries over the proxy to avoid DNS poisoning, speed-tested fastest IP selection, caching
- ⇄ **Node management**: VMess / VLESS / Trojan / Shadowsocks / SOCKS, import via share links and subscriptions
- 🔌 **Type-C WAN/LAN**: the Type-C port can act as WAN (USB Ethernet adapter, DHCP/static/PPPoE) or LAN (USB tethering)
- 🔀 **Ethernet port LAN/WAN**: on devices whose Android can switch its built-in Ethernet port (HTC 5G Hub), the port is either LAN (devices on it get addresses and share the connection) or WAN (an uplink over DHCP)
- 📈 **Realtime graphs**: load, per-interface bandwidth and active connections, as in LuCI (sampled only while the page is open)
- 🧰 **System tools**: processes, kernel log, firewall rule view, diagnostics (ping / traceroute / nslookup), scheduled tasks (cron), reboot
- ↻ **Online updates**: one-click update of Xray / SmartDNS / Geo data; the Lite app updates itself
- ⛔ **Nothing hidden**: what a device cannot do stays visible, greyed out, with the reason
- 🔐 **Authentication**: panel protected by username and password

## Operating modes

| Mode | Traffic interception | Root required | Coverage | Status |
|---|---|---|---|---|
| **Root transparent gateway** | iptables TPROXY + policy routing | Yes | Device + all hotspot clients (fully transparent) | ✅ Implemented |
| **Rootless VPN** | Android VpnService + tun2socks | No | Device traffic; hotspot clients depending on Android version/OEM | 🚧 Planned |

> Both modes **share the same proxy engine** (nodes / subscriptions / routing / SmartDNS / panel); only the layer that decides "how traffic gets into Xray" differs. In code this layer is a pluggable interception backend (`reborn/internal/proxy/intercept.go`, see [DEV.md](./DEV.md)); the VPN backend is a placeholder until the companion app exists.

## Editions

| Edition | What it is | Status |
|---|---|---|
| **AndroidWrt Lite** | An app (APK) for stock, rooted Android: carries AndroidWrt, starts it after boot, updates itself | This repository |
| **AndroidWrt (AOSP)** | Built into a custom ROM: full system integration and a package system | Planned, separate repository |

## Supported devices

- **Rooted** (KernelSU/Magisk): full transparent gateway mode. Reference device **Samsung SCR01 (SM-H412J)** (au/KDDI, Android 11); its bootloader is locked, so temporary root is obtained via [SCRoot](https://github.com/hackintoanetwork/SCRoot).
- **HTC 5G Hub** (Android 9, bootloader unlocked, Magisk): runs AndroidWrt, with its Ethernet port switchable between LAN and WAN.
- **Without root**: any Android device, using VpnService mode (in development).

> Vision: any Android device or CPE can become a router, with or without root. Generic device support is in progress.

## Quick start

### 1. Root the device
Use SCRoot to obtain root on the SCR01 (enable "Run at boot" to re-root automatically after each boot). See [DEV.md](./DEV.md).

### 2. Fetch cores & build
```bash
./cores/fetch-cores.sh   # download xray / smartdns / geo (first time only)
./build.sh               # build frontend + backend → dist/rebornd
```

### 3. Install & start
**With the Lite app** (recommended):
```bash
./android/build.sh          # → dist/androidwrt-lite.apk (needs the Android SDK, see DEV.md)
./deploy/deploy.sh --apk    # install the app and start AndroidWrt
```
Or copy the APK to the device and install it there; open **AndroidWrt Lite**, allow root when KernelSU asks, and tap "Start AndroidWrt". With "Start at boot" on, it brings AndroidWrt back after every reboot as soon as root is available again.

**Without the app** (development):
```bash
./deploy/deploy.sh --full   # push cores + rebornd, install and start (use --full the first time)
# afterwards, to update rebornd only: ./deploy/deploy.sh
```

### 4. Open the panel
Browse to `http://127.0.0.1:9000` (via adb forward) or the device's LAN address `http://<device-ip>:9000`.

Default credentials are **admin / admin**; change them under "System → Administration" after logging in.

SSH: `ssh root@<device-ip>`, same password as the panel.

> By default the firewall rejects inbound connections from the wan zone (cellular, upstream Wi-Fi, Type-C WAN), so the panel and SSH are only reachable from the hotspot / USB tethering side or via `adb forward`. To allow access from the upstream network, open the relevant ports under "Network → Firewall → Traffic Rules".

### 5. Use it
1. **Services → Proxy → Node List**: import share links, or add a subscription under "Node Subscribe"
2. **Basic Settings**: pick a proxy node (or "Shunt") and adjust DNS and mode as needed
3. **Rule Manage → Rule status**: on first use, run "Manually update" for the GFW / China lists and Geo data
4. Turn on the **Transparent proxy** switch in the top bar
5. Connect other devices to this device's hotspot; their traffic goes through the proxy automatically

## Configuration files

All user configuration lives in `/data/androidwrt/etc/` on the device (the equivalent of OpenWrt's `/etc/config`) and can be read and written directly over SSH / SFTP:

```
etc/config.json       main config (system, proxy, routing, DNS, SSH …)
etc/network.json      Type-C / WAN (firewall config is in the firewall section of config.json)
etc/ssh/              SSH host keys and authorized_keys
etc/profile, banner   SSH login shell profile and welcome banner
```

- Changes take effect within 2 seconds of saving; if a file is not valid JSON, the running config is kept and a warning is written to the system log.
- "System → Backup / Flash Firmware" lets you download a backup (an archive of `etc/`), upload one to restore, or reset to factory defaults; before a restore or reset, a copy is automatically saved to `/data/androidwrt/backup/` (the 5 most recent are kept).

## Tech stack

| Layer | Technology |
|---|---|
| Backend daemon | Go (single `rebornd` binary with the frontend and all logic embedded) |
| Proxy core | [Xray-core](https://github.com/XTLS/Xray-core) |
| DNS | [SmartDNS](https://github.com/pymumu/smartdns) |
| Frontend | React + Vite + react-icons (LuCI structure / Aurora style) |
| SSH | Built in (golang.org/x/crypto/ssh + PTY + SFTP), no extra binaries |
| Root | KernelSU-Next (via SCRoot) |
| Transparent proxy | iptables TPROXY + policy routing |

## Layout

```
frontend/   React + Vite frontend source
reborn/     Go daemon (backend + embedded web)
android/    AndroidWrt Lite app (APK) and its build script
deploy/     install / deploy scripts
cores/      core binary cache
dist/       build output
DEV.md      developer handover doc (architecture / build / troubleshooting / roadmap)
```

## Status

Verified on the SCR01: the web panel, authentication, SSH, backup/restore, proxy/routing (end to end over socks), the Lite app (install, root grant, start and restart, start on boot while locked, updates through the APK, the in-app panel) and cellular management (SIMs, mobile data and roaming switches, APNs, data plan warning and cut-off). Port forwards, realtime graphs, UPnP / PCP, dynamic DNS and the system tools are unit-tested and were exercised through the panel on a Linux build. Start on boot works before the first unlock (direct boot). Still outstanding on the device: saving the hotspot settings and dual band, real-client tests of the hotspot transparent proxy, port forwards and UPnP, Type-C WAN, counting real cellular traffic, and full-cone NAT (blocked on a kernel check). The official update source for the Lite app is not set up yet. SMS on the SCR01, whose firmware has it turned off, is turned back on in the phone service after every boot (checked with a message injected into the telephony stack, and a send that reached the modem); a real message over the air has not been tested yet, as the SIM in it never registers. See "Current status" in [DEV.md](./DEV.md).

## License

Copyright (C) 2026 AndroidWrt Foundation & Hikaru (i@rua.moe) · [androidwrt.org](https://androidwrt.org)

AndroidWrt is released under the [AndroidWrt License](./LICENSE). You may use, modify and share it for non-commercial purposes, provided the copyright notices and the link to androidwrt.org are kept: in the source files, in builds and in the user interface. **Commercial use, such as selling it, preinstalling it on devices that are sold or offering it as a paid service, requires written permission from AndroidWrt Foundation.** The AndroidWrt name and logos are not licensed. Third-party components keep their own licenses; see [NOTICE](./NOTICE).

## Acknowledgements

[SCRoot](https://github.com/hackintoanetwork/SCRoot) · [Xray-core](https://github.com/XTLS/Xray-core) · [SmartDNS](https://github.com/pymumu/smartdns) · [KernelSU](https://github.com/tiann/KernelSU)

---
*AndroidWrt — Android as a Router, reborn.*
