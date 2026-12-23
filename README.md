<p align="center">
  <img src="assets/icon.png" alt="Suture" width="96" />
</p>

<h1 align="center">Suture</h1>

<p align="center">
  <strong>English</strong> | <a href="README.zh-CN.md">简体中文</a>
</p>

<p align="center">
  <strong>Pure-Go (Zero CGO) Symmetric Peer-to-Peer KVM, Screen Virtualization, Lazy Transfer Clipboard &amp; SuperHub</strong><br/>
  Built with <a href="https://mygo.run">MyGo</a> &amp; <a href="https://mygo.lobehub.com/">Lobe MyGo</a> · Native GPU Rendering · No Electron or WebView
</p>

<p align="center">
  <img alt="License: GPL-2.0" src="https://img.shields.io/badge/License-GPL--2.0-bd481b.svg" />
  <img alt="Go 1.27+" src="https://img.shields.io/badge/Go-1.27+-00ADD8.svg" />
  <img alt="Platform" src="https://img.shields.io/badge/Platform-Windows%20%7C%20Linux%20%7C%20macOS-33332f.svg" />
</p>

---

## Why Suture?

Working daily across Windows and Linux with traditional tools like **Deskflow + ClipShare** has three persistent pain points:
- Rigid **Host vs. Client** separation — you cannot freely switch between using PC A's keyboard and PC B's mouse;
- Eager clipboard syncing makes **large images unreliable**;
- File sharing across OSes is **not seamless**.

**Suture** solves all three in a single pure-Go (`CGO_ENABLED=0`) native desktop app with **Symmetric P2P KVM**, **Lazy Transfer Clipboard**, and a Huawei-style **SuperHub**.

## Key Features

### 1. Symmetric Peer-to-Peer KVM (No Host / Client Barrier)
- **Every device is an equal peer**: use PC A's mouse to control PC B, use PC B's mouse to control PC A, or enable **Unified Keyboard** to type on **PC A's keyboard while moving PC B's mouse simultaneously**.
- **Windows Native Backend** (`internal/input/backend_windows.go`): Uses `WM_INPUT` (Raw Input `RIDEV_INPUTSINK`) for **zero-drift, high-DPI hardware mouse deltas**, a transparent layered `WM_SETCURSOR` window to cleanly hide the local cursor when controlling a remote screen, plus `SendInput` with `PerMonitorAwareV2` DPI awareness and extended key support.
- **Linux X11 Native Backend** (`internal/input/backend_linux.go`): Pure-Go `jezek/xgb` + `XTest` with `XFixesHideCursor`, remote-injection echo guard, and automatic modifier key release.
- **macOS Native Backend** (`internal/input/backend_darwin.go`): Pure-Go (`purego` + `CoreGraphics`, zero CGO) supporting both **Apple Silicon (`arm64`)** and **Intel (`amd64`)**, native `CGDisplayHideCursor`, and full `kVK_*` keymap (grant Accessibility permission in *System Settings → Privacy & Security → Accessibility*).
- **2D Screen Topology Canvas**: Smoothly drag screen cards to arrange your exact physical desk layout (with edge snapping), synchronized bidirectionally across all connected peers.
- **Multi-Location Auto-Pairing**: Carry your laptop between **Office** and **Home** — Suture remembers paired desktops by `DeviceID` (immune to DHCP IP changes), auto-connects on LAN discovery, and keeps each desk's layout separate.
- **Zero-Config Networking**: TLS 1.3 encryption, SHA-256 certificate fingerprints, optional Pairing PIN, and deduplicated multi-NIC LAN auto-discovery (directed subnet broadcast + UDP multicast `239.255.248.1:24801`).

### 2. Lazy Transfer Shared Clipboard
- Pressing `Ctrl+C` broadcasts **only lightweight MIME & file/folder metadata** (zero wasted bandwidth for large screenshots or files).
- Bridges directly to MyGo's native delayed-rendering clipboard (`transfer.Lazy` + `transfer.FileList` / Windows `CF_HDROP` / Linux `text/uri-list`): images, files, and **recursive folders** are fetched **only when you press `Ctrl+V`** on the destination OS, files over up to four encrypted connections of their own, with progress, resume and cancel (big files arrive in the background, to be pasted once more), staged automatically in a configurable cache directory with 24-hour auto-cleanup.

### 3. Cross-Device SuperHub
- Drag & drop files or folders from Windows Explorer / Linux file managers straight into SuperHub, or capture the current clipboard in one click.
- Metadata syncs instantly to all peers; click **Copy** or **drag cards directly out** into any application on another OS.

### 4. Native GPU UI, Tray Residency, Auto-Start & Updates
- Rendered natively on the GPU via **MyGo + Lobe MyGo** with a warm alabaster & terracotta palette (Light/Dark modes, default Light).
- Full **English / 简体中文** i18n with automatic OS locale detection and instant switching.
- Native system tray with minimize-to-tray on close, plus cross-platform **Launch at Login** (Windows Registry `HKCU\...\Run`, Linux XDG Autostart, and macOS `~/Library/LaunchAgents`).
- **Automatic updates**: new versions from GitHub Releases are downloaded in the background, verified against a signature and installed for the next launch (can be turned off; AppImage, .deb and .rpm installations are only told about them).

---

## Download

Native installers and packages are automatically built on [GitHub Releases](https://github.com/Okysu/suture/releases):
- **Windows (`amd64`)**: `suture-setup-*-amd64.exe` (NSIS Setup Installer) & `suture-*-windows-amd64-portable.zip`
- **macOS (`arm64` Apple Silicon & `amd64` Intel)**: `suture-*-arm64.dmg` / `suture-*-amd64.dmg` & `.app` bundle zip
- **Linux (`amd64`)**: `suture-*-linux-amd64.AppImage`, `.deb`, `.rpm`, and `.tar.gz`

## Build & Package

Requires **Go 1.27.3+** (`CGO_ENABLED=0` — cross-compile Windows and macOS directly from Linux).

```bash
# Run unit tests and static analysis
make test
make vet

# Build standalone binaries
make build-linux
make build-windows
make build-darwin-arm64
make build-darwin-amd64

# Package release archives for all 4 targets (dist/*.tar.gz and dist/*.zip)
make package
```

## Quick Start

1. Launch **Suture** on your Windows, Linux, or macOS machines.
2. Under **LAN Auto-Discovery**, click **Connect** next to your other device (or enter `IP:24800` manually).
3. Drag the screen cards in **Screen Arrangement** (or use the Left / Right / Top / Bottom buttons) to match your physical monitors.
4. Move your mouse freely across the shared edge from either computer! Press `ScrollLock` to lock/unlock the cursor on the current screen.

## License

Licensed under the **GNU General Public License v2.0 (GPL-2.0)**, aligned with [Deskflow](https://github.com/deskflow/deskflow). See [LICENSE](LICENSE) for details.
