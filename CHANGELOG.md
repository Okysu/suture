# Changelog

All notable changes to **Suture** will be documented in this file.

## [Unreleased]

### Fixed
- A device that reconnected at the moment its old connection closed could count as offline, so that the pointer could not reach it.

## [v0.3.2] - 2026-12-29

### Added
- macOS: when a permission is missing, Suture says which one, opens the right page of System Settings, and starts to work as soon as it is granted.

### Fixed
- **macOS: the pointer was locked in the middle of the screen** when Suture could not read the input, for example because the permission was granted to an earlier version. Suture now leaves the pointer alone then, and gives it back if macOS stops sending input.
- Two devices whose pointers crossed at the same moment took control of each other, which left both mice dead.
- **Linux: the pointer drifted and jumped** while it controlled another device, because the same movement was counted more than once.
- The arrangement of screens could differ between two devices after they connected, so that an edge led to the wrong place or nowhere.
- The pointer stuttered and then replayed old movements after a short stall, and stood still while a copied item was being taken over.
- The pointer flickered between two screens at their shared edge.
- Dragging against an edge switched screens and left the mouse button held down.
- After the connection broke, the pointer came back in a different place, and a button could stay pressed.
- Changes of resolution and of connected displays are noticed while Suture runs. macOS: all displays can be reached, not just the main one.
- Linux: scrolling with a touchpad or a precise wheel was far too fast.
- Linux: on Wayland, where it cannot work, Suture says so instead of trying to capture the mouse.
- Windows: tablets and the mouse of a virtual machine can control other devices.

## [v0.3.1] - 2026-12-23

### Added
- When the app crashes, the reason is written to `suture.log`.

### Fixed
- Suture crashed when the quick history window opened, or a search changed, while another program such as an input method, a translator or a screen reader was reading its windows.

## [v0.3.0] - 2026-12-23

### Added
- **Transfer progress**: files on their way, received and sent, show how much is done, the speed and the time left, and can be canceled on either device.
- **Big files no longer freeze the app you paste into**: what does not arrive within about two seconds goes on in the background, with a small progress window in the corner; paste once more when it says so.
- Transfers go on where they stopped after the connection breaks.
- **Automatic updates**: new versions are downloaded in the background, checked against a signature and installed, for the next launch or a restart right away. Settings turns it off; on macOS it is off at first, as an update may need the input permissions again. AppImage, .deb and .rpm installations are still told about new versions only.

### Changed
- **Faster file transfers**: files travel over up to four encrypted connections of their own, apart from the mouse and keyboard. Both devices need this version; with an older one, files are sent the old way.
- Big images travel over a connection of their own too, so a screenshot no longer holds up the mouse.
- The staging folder is cleaned every hour rather than at launch only. Files in use are kept.

### Fixed
- Folders with more than 2000 files arrived incomplete without a word. Up to 20000 files are sent now, and more are refused with a notification.
- A transfer that does not fit on the disk is refused before it starts.
- Files that took longer than 90 seconds always failed.
- Items on the SuperHub could no longer be fetched after some 20 further copies.
- A file that changed after it was copied is refused rather than sent in a mix of versions.

## [v0.2.0] - 2026-12-22

### Added
- **Clipboard history** is now what the app opens on: text, links, images and files copied here or on connected devices, by day. It is kept for 30 days, encrypted, with its key in the system credential store; Settings changes how long, or keeps it in memory only.
- **Search and locate**: "Locate" on a result shows it in the full timeline, among what was copied before and after it.
- **Quick window**: `Alt+Shift+V` opens the history over any app; `Enter` copies and closes.
- **Configurable shortcuts** for opening the history, locking the pointer and locating a result.
- Likely passwords are hidden until shown, and copies that password managers mark as private are not recorded.
- Appearance can follow the system.

### Changed
- **New layout**: devices moved to a panel beside the history that can be collapsed, with their own page for arranging screens and connecting; the SuperHub is a tab of the history; settings are grouped by topic.

### Fixed
- **Linux pointer stayed visible** on a machine that is only controlled by others (X11): it is hidden while the pointer is on another screen, and comes back as soon as a local mouse moves.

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
- macOS now needs Accessibility & Input Monitoring permission (System Settings → Privacy & Security) and shows a notice when it is missing.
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
