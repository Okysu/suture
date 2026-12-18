# Changelog

All notable changes to **Suture** will be documented in this file.

## [v0.1.3] - 2026-12-18

### Fixed
- **macOS pointer stuck / ~1fps when controlling other screens**: input capture rewritten around a `CGEventTap` (Deskflow-style). Raw mouse deltas with the cursor frozen replace the per-tick warp to screen center that triggered macOS' 250ms local-event suppression. Local keyboard, clicks and scrolling are no longer leaked to the Mac while controlling a remote screen; Unified Keyboard capture now works on macOS.
- **macOS injection**: drag events while a button is held, double-click counts, modifier flags on every event (Cmd/Shift shortcuts), and scrolling via the non-variadic `CGEventCreateScrollWheelEvent2` (arm64).
- **Dock "Quit" / Cmd+Q did nothing** when minimize-to-tray was on; every quit path now quits. Clicking the Dock icon re-shows a hidden window.
- **Dead connections**: 2s application heartbeat, peers silent for 8s are dropped so a grabbed cursor is released promptly (instead of ~90s TCP keepalive).
- **Input lag during clipboard transfers**: mouse/keyboard frames use a priority lane ahead of clipboard and SuperHub data.
- **Stuck keys/buttons** on the controlled device when the controlling peer disconnects abruptly.
- Several data races around peer names and config persistence.

### Changed
- Custom title bar on all platforms (no system title bar); the header row drags the window.
- macOS now asks for Accessibility & Input Monitoring permission and shows a notice when it is missing.
- Dev builds also produce `Suture.app` zips for macOS testers.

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
