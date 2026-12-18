# Changelog

All notable changes to **Suture** will be documented in this file.

## [v0.1.0] - 2026-12-18

### Added
- **Symmetric Peer-to-Peer KVM**: No Host/Client distinction; any connected device's mouse/keyboard can seamlessly control any peer screen.
- **Unified Keyboard (全局键盘跟随)**: Type on PC A's keyboard while using PC B's mouse/touchpad simultaneously.
- **Native Zero-CGO Input Backends**:
  - Windows (`WM_INPUT` Raw Input zero-drift mouse capture, layered `WM_SETCURSOR` cursor hider, `PerMonitorAwareV2` DPI, `SendInput` with extended keys & scan codes)
  - Linux X11 (`jezek/xgb` + `XTest` + `XFixesHideCursor`)
  - macOS (`purego` + `CoreGraphics` + `kVK_*` keymap)
- **2D Screen Topology Canvas**: Smooth drag-to-arrange with edge snapping and bidirectional sync across peers.
- **Multi-Location Auto-Pairing**: Remember paired Office & Home desktops by `DeviceID` for automatic reconnection across DHCP networks.
- **Lazy Transfer Shared Clipboard**: Broadcast MIME & file/folder metadata first; stream images, files, and recursive folders on `Ctrl+V` via MyGo's native `transfer.Lazy` + `transfer.FileList` (`CF_HDROP` / `text/uri-list`).
- **Cross-Device SuperHub (跨端中转站)**: Drag files/folders in and out across OSes with on-demand lazy transfer.
- **Modern Native GPU UI**: Built with MyGo + Lobe MyGo using a warm alabaster & terracotta palette, English/Chinese i18n, system tray residency, auto-start on login, and in-app GitHub Release update checker with Changelog popup.
- **Cross-Platform Packaging & CI/CD**: Pure-Go `Makefile` packaging and GitHub Actions (`dev.yml` + `release.yml`) for Linux, Windows, and macOS (ARM64 & AMD64).
