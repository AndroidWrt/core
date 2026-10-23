<div align="center">

<picture>
  <source media="(prefers-color-scheme: dark)" srcset="docs/AndroidWrt-dark.svg">
  <img src="docs/AndroidWrt.svg" width="300" alt="AndroidWrt">
</picture>

**Turn an Android device into an OpenWrt-style router**

LuCI-style web panel · Firewall · SSH · Transparent proxy · SmartDNS · Type-C WAN

Launch device: Samsung SCR01 (au 5G Mobile Wi-Fi)

</div>

---

## What is this

AndroidWrt aims to **turn any Android device into a reasonably complete router system**, managed from a single **web panel** (menus and terminology aligned with OpenWrt LuCI, Aurora-style UI), with a feature set modeled on **OpenWrt + Passwall + SmartDNS**.

> **Root is a means, not the goal.** The core of the project is the Android router system itself. On **rooted** devices it delivers the most complete transparent proxy gateway; devices **without root** should still be usable (via Android VpnService, see "Operating modes" below).

Core features:

- 🖥️ **LuCI-style panel**: four menu groups (Status / Services / Network / System), reuses the official LuCI translations, 42 languages (including RTL)
- 🧱 **Firewall**: OpenWrt-aligned zones (lan accept / wan reject) and traffic rules; blocks access from the public network to the panel, SSH and other local services by default
- 🔀 **Port forwards**: open a port on the uplink to a hotspot client (DNAT, TCP/UDP, port ranges); a forward can follow a client by MAC address, since Android's hotspot has no static DHCP leases
- 🔑 **SSH**: built-in SSH server (Dropbear-like behavior: interface binding, password/public key login, port forwarding), with SFTP / scp
- 🗂️ **Config files**: everything lives under `etc/`; edit directly over SSH/SFTP and changes apply on save; one-click backup / restore / factory reset in the panel
- 🌐 **Transparent proxy**: hotspot (SoftAP) client traffic is routed through Xray (TPROXY) with smart split routing, no per-device setup needed
- 🧭 **Proxy and routing**: structure mirrors Passwall (Basic Settings / Node List / Node Subscribe / Rule Manage / Access control / Other Settings), with shunt rules, GFW / China lists and per-client access control
- 🛡️ **SmartDNS**: separate domestic and overseas upstream groups, overseas queries over the proxy to avoid DNS poisoning, speed-tested fastest IP selection, caching
- ⇄ **Node management**: VMess / VLESS / Trojan / Shadowsocks / SOCKS, import via share links and subscriptions
- 🔌 **Type-C WAN/LAN**: the Type-C port can act as WAN (USB Ethernet adapter, DHCP/static/PPPoE) or LAN (USB tethering)
- 📈 **Realtime graphs**: load, per-interface bandwidth and active connections, as in LuCI (sampled only while the page is open)
- ↻ **Online updates**: one-click update of Xray / SmartDNS / Geo data
- 🔐 **Authentication**: panel protected by username and password

## Operating modes

| Mode | Traffic interception | Root required | Coverage | Status |
|---|---|---|---|---|
| **Root transparent gateway** | iptables TPROXY + policy routing | Yes | Device + all hotspot clients (fully transparent) | ✅ Implemented |
| **Rootless VPN** | Android VpnService + tun2socks | No | Device traffic; hotspot clients depending on Android version/OEM | 🚧 Planned |

> Both modes **share the same proxy engine** (nodes / subscriptions / routing / SmartDNS / panel); only the layer that decides "how traffic gets into Xray" differs. In code this layer is a pluggable interception backend (`reborn/intercept.go`, see [DEV.md](./DEV.md)); the VPN backend is a placeholder until the companion app exists.

## Supported devices

- **Rooted** (KernelSU/Magisk): full transparent gateway mode. Reference device **Samsung SCR01 (SM-H412J)** (au/KDDI, Android 11); its bootloader is locked, so temporary root is obtained via [SCRoot](https://github.com/hackintoanetwork/SCRoot).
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
deploy/     install / deploy scripts
cores/      core binary cache
dist/       build output
DEV.md      developer handover doc (architecture / build / troubleshooting / roadmap)
```

## Status

The web panel, authentication, SSH, backup/restore, and proxy/routing (tested end to end over socks) are all verified. Port forwards and realtime graphs are unit-tested and were exercised through the panel on a Linux build, but have not yet run on the device. **Real-client testing of the hotspot transparent proxy and port forwards, Type-C WAN, and start on boot** are still outstanding; see "Current status" in [DEV.md](./DEV.md).

## Acknowledgements

[SCRoot](https://github.com/hackintoanetwork/SCRoot) · [Xray-core](https://github.com/XTLS/Xray-core) · [SmartDNS](https://github.com/pymumu/smartdns) · [KernelSU](https://github.com/tiann/KernelSU)

---
*AndroidWrt — Android as a Router, reborn.*
