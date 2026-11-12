# Core binary manifest

Third-party cores (arm64) that AndroidWrt depends on. These files are large and are not committed by default (see the root `.gitignore`);
re-download them with `./fetch-cores.sh`. All have been tested to run on the SCR01 (Android 11 / bionic).

| File | Component | Version | Source | SHA-256 |
|---|---|---|---|---|
| `xray/xray` | Xray-core | v26.10.21 (Android arm64) | XTLS/Xray-core releases `Xray-android-arm64-v8a.zip` | `c50408346deb5e38dbacb31e37aa09c64b7dd6eaf3c050c8cbac47e816464143` |
| `xray/geoip.dat` | GeoIP | Bundled with Xray | Same as above | `cbea6088e0ba9acee4b02f89365338e5f499eb51061e1a0700647da02e91b917` |
| `xray/geosite.dat` | GeoSite | Bundled with Xray | Same as above | `ef725a08ba804effd5b5b6e747c8c28eabc54ed068d786d7366d067d2e1a3849` |
| `smartdns/smartdns` | SmartDNS | Release48.4 | pymumu/smartdns releases `smartdns-aarch64` (static-pie) | `1208c5562046c71913c3df88ad4e3ed0a3410161ff77ce4a60cdd63936bf1b27` |
| `frida/frida-inject` | frida-inject (Frida) | 16.7.19 (android-arm64) | frida/frida releases `frida-inject-16.7.19-android-arm64.xz` | `5e5ad93e0f12538829b5f98fb65f1056a72da5f1eb380ada1ddf8a89716b5cc9` |

> Note: the `xray` binary is fairly large once extracted from the zip; the SHA-256 above is of the extracted file. Likewise for `frida-inject` (decompressed from the .xz).
> frida-inject stays on 16.x: 17.x aborts in its signal-chain check on the SCR01 (Android 11). rebornd uses it only to run the Lite app's patch classes inside com.android.phone (reborn/inject.go) and detaches right after each one; it is not updated from the panel.
> At runtime these files are deployed to `/data/androidwrt/{bin,share}` on the device; they can also be updated online from the panel under "System → Software".
