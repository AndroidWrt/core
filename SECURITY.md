# Security Policy

## Reporting a Vulnerability

Please **do not** open a public GitHub issue for security vulnerabilities.

Instead, report security issues privately by email to **i@rua.moe** (AndroidWrt Foundation & Hikaru).

When reporting, please include:
- A description of the vulnerability and its potential impact
- Step-by-step reproduction instructions or a proof of concept
- The affected component and version (or commit hash)

## Scope

Security reports are especially welcome for:
- `rebornd` HTTP API authentication, session handling, and privilege boundaries
- Built-in SSH / SFTP server and port forwarding
- Firewall (`iptables`) and transparent proxy (`TPROXY`) rule generation
- Configuration backup / restore archive extraction
- Online core and Lite APK update verification (TLS / SHA-256 checks)
- `org.androidwrt.core` Android Lite app root helper, broadcast receivers, and in-process injection

## Deployment Security Notes

- **Change the default password**: new installations default to `admin` / `admin` for both the web panel and SSH. Change it immediately under **System → Administration**.
- **WAN isolation**: by default, the firewall rejects inbound traffic from WAN interfaces (`wan` zone) to the web panel, SSH, and local services.
- **Root privileges**: transparent gateway mode requires root (`rebornd` running as UID 0) to configure `iptables` and policy routing. Review root access grants carefully on your device.
