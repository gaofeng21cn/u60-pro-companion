<p align="center">
  <picture>
    <source media="(prefers-color-scheme: dark)" srcset="assets/branding/u60-pro-companion-logo-dark.webp" />
    <source media="(prefers-color-scheme: light)" srcset="assets/branding/u60-pro-companion-logo.webp" />
    <img src="assets/branding/u60-pro-companion-logo.webp" alt="U60 Pro Companion logo" width="132" decoding="async" />
  </picture>
</p>

<p align="center"><strong>English</strong> | <a href="./README.md">中文</a></p>

<h1 align="center">U60 Pro Companion</h1>

**U60 Pro Companion** is a **no-flash companion system** for the ZTE U60 Pro 5G Pocket Router (`MU5250` China Mainland firmware `B28` / `B31`). Running strictly inside the writable `/data` partition without modifying read-only `/rom`, it unites a native `320x480` touchscreen control center, a stock-merged `192.168.0.1` web console, Clash/Mihomo routing, Tailscale mesh networking, dual-band Wi-Fi WISP relay, pluggable eSIM management, driverless Mac USB tethering, and **Ed25519-signed 4-layer hot updates**.

> Current source & online channel release: **`v0.2.6`** ([GitHub Releases](https://github.com/gaofeng21cn/u60-pro-companion/releases) · [Changelog](docs/CHANGELOG.md)).

<p align="center">
  <picture>
    <source media="(prefers-color-scheme: dark)" srcset="assets/branding/u60-pro-companion-overview-dark.webp" />
    <source media="(prefers-color-scheme: light)" srcset="assets/branding/u60-pro-companion-overview.webp" />
    <img src="assets/branding/u60-pro-companion-overview.webp" alt="U60 Pro Companion architecture overview" width="100%" decoding="async" loading="lazy" />
  </picture>
</p>

## Why U60 Pro Companion

- **Zero Flashing & Instant Stock Toggle**: Leaves `/rom` untouched, toggles between the enhanced UI and stock UI via a double-press of the power button, and preserves an immutable stock baseline under `/data/u60-install-backups/` for one-click factory boot restoration.
- **One-Time USB Setup, Wireless Signed OTA Thereafter**: Organizes `/data/u60-runtime` into four orthogonal immutable slots (`L1` rules / `L2` UI & web ~4 MiB / `L3` core engines / `L4` boot shim) verified offline with an embedded Ed25519 public key. Hot updates keep Wi-Fi, proxy, and Mac USB online, pulling via `https://dl.medopl.com` (`ETag` 304 + `Range` 206) with GitHub Releases fallback and a 15-second health-probe atomic rollback.
- **Native Low-Overhead Touchscreen & Merged Stock Web UI**: Renders on the `320x480` screen via a C DRM shadow framebuffer (`1531`-glyph cache, Light & Dark themes, sub-second batched `ubus` reads) and integrates directly into `http://192.168.0.1/` using your existing router admin password.
- **Complete Pocket Travel Router Stack**: Includes Clash/Mihomo with live IPv4 TCP/DNS takeover self-tests, Tailscale mesh networking, 2.4G / non-DFS 5G Wi-Fi upstream relay (up to 8 saved profiles), driverless Mac USB ECM+ADB on B31, pluggable eUICC (`9eSIM`, `5ber`, `eSTK.me`) management, and a local SIM billing-cycle quota ledger.
- **Strict Privacy & Storage Hygiene**: Ships zero proprietary ZTE files in Git (synthesizing web assets on-device from read-only stock baselines), isolates credentials under `0700` `/data/u60-panel`, and retains at most two OTA slot generations with automatic GC.

## Touchscreen & Web Preview

![Touchscreen Home & Settings](release-assets/xiaohongshu/home-settings.webp)

![Touchscreen Overview](release-assets/xiaohongshu/overview.webp)

![eSIM Web Console](release-assets/xiaohongshu/esim-web.webp)

## Supported Firmware & Quick Start

| Firmware | `wa_inner_version` | Linux Kernel |
| --- | --- | --- |
| China `B28` | `BD_FLYMODEMMU5250V1.0.0B28` | `5.15.185-perf` |
| China `B31` | `BD_CNMU5250V1.0.0B31` | `5.15.194-perf` |

```sh
# 1. Connect U60 Pro over USB with root ADB enabled and prepare device-bound private bundle
cd u60-pro-enhanced-v0.2.6-companion  # Both v0.2.6 release archives extract here
adb devices
python3 prepare.py

# 2. Run preflight check, install (or in-place upgrade), and start
cd ../u60-prepared-private
python3 deploy-from-computer.py check
python3 deploy-from-computer.py install
python3 deploy-from-computer.py start
```

After initial installation, routine updates and rollbacks run wirelessly from **Settings -> System Update** on the `320x480` touchscreen or **Enhanced -> Tools** in `http://192.168.0.1/`.

## Build from Source & License

Requires Zig `0.14.1`, Go `1.26+`, Python 3, Rust `1.87+` (`aarch64-unknown-linux-musl`), C compiler, and Node.js:

```sh
ZIG=/path/to/zig-0.14.1/zig sh scripts/build.sh
sh scripts/test.sh
python3 scripts/package.py
```

Documentation: [Index](docs/README.md) · [Install](docs/INSTALL.md) · [Online Update](docs/ONLINE-UPDATE.md) · [Recovery](docs/RECOVERY.md) · [License](LICENSE) · [Third-Party Notices](THIRD_PARTY_NOTICES.md).
