<p align="center">
  <img src="assets/icon.png" alt="Suture" width="96" />
</p>

<h1 align="center">Suture</h1>

<p align="center">
  <a href="README.md">English</a> | <strong>简体中文</strong>
</p>

<p align="center">
  <strong>纯 Go（零 CGO）无主从对等键鼠共享、屏幕虚拟化、按需传输剪切板与跨端中转站</strong><br/>
  基于 <a href="https://mygo.run/zh">MyGo</a> &amp; <a href="https://mygo.lobehub.com/">Lobe MyGo</a> · GPU 原生渲染 · 无需 Electron / WebView
</p>

<p align="center">
  <img alt="License: GPL-2.0" src="https://img.shields.io/badge/License-GPL--2.0-bd481b.svg" />
  <img alt="Go 1.27+" src="https://img.shields.io/badge/Go-1.27+-00ADD8.svg" />
  <img alt="Platform" src="https://img.shields.io/badge/Platform-Windows%20%7C%20Linux%20%7C%20macOS-33332f.svg" />
</p>

---

## 为什么做 Suture？

日常同时使用 Windows 与 Linux 时，传统的 **Deskflow + ClipShare** 组合存在三个痛点：
- 必须严格区分**主控端 / 受控端**，不能随手切换用 A 电脑的键盘和 B 电脑的鼠标；
- 传统剪切板同步遇到**大图极不稳定**；
- 跨系统传文件**不够无感**。

**Suture** 用纯 Go（`CGO_ENABLED=0`）从零实现了**无主从对等 KVM（Symmetric P2P）**、**Lazy Transfer 按需传输剪切板**和类似华为 **SuperHub（跨端中转站）** 的文件流转能力。

## 核心特性

### 1. 无主从对等键鼠共享（Symmetric P2P KVM）
- **取消主控端 / 受控端限制**：所有设备均为对等节点。你可以用 A 电脑的鼠标滑到 B 电脑，也可以随时用 B 电脑的鼠标滑到 A 电脑；开启**全局键盘跟随（Unified Keyboard）**后，甚至可以**同时用 A 电脑的键盘打字、用 B 电脑的鼠标/触控板操作**！
- **Windows 原生后端**（[backend_windows.go](internal/input/backend_windows.go)）：基于 `WM_INPUT`（Raw Input `RIDEV_INPUTSINK`）采集硬件原始相对位移（高 DPI 零漂移）+ 透明顶层 `WM_SETCURSOR` 窗口彻底隐藏本机光标 + `SendInput`（支持 `PerMonitorAwareV2` 高 DPI、扩展键位与硬件扫描码）。
- **Linux X11 原生后端**（[backend_linux.go](internal/input/backend_linux.go)）：基于纯 Go `jezek/xgb` + `XTest` + `XFixesHideCursor` 隐藏本机指针，自带远程注入防回环机制与修饰键自动释放。
- **macOS 原生后端**（[backend_darwin.go](internal/input/backend_darwin.go)）：基于 `purego` + `CoreGraphics` 纯 Go 实现（零 CGO），同时支持 **Apple Silicon (`arm64`)** 与 **Intel (`amd64`)**，支持 `CGDisplayHideCursor` 隐藏光标及完整 `kVK_*` 键位映射（首次使用需在「系统设置 → 隐私与安全性 → 辅助功能」授权）。
- **2D 屏幕方位可视化编排**：支持鼠标自由拖拽屏幕方块（带边缘吸附）或快捷方向按钮，双方实时双向同步。
- **多环境无感自动配对（公司 / 家里）**：按 `DeviceID` 记住已配对设备（不受局域网 DHCP 换 IP 影响），笔记本带到公司自动连公司台式机、带回家自动连家里台式机，各自保留独立屏幕方位。
- **安全与自动发现**：TLS 1.3 加密 + SHA-256 指纹 + 可选配对码（PIN）+ 多网卡定向广播/组播去重发现（支持 Wi-Fi、以太网及 `10.x.x.x` 虚拟网段）。

### 2. Lazy Transfer 按需传输共享剪切板
- 按下 `Ctrl+C` 时仅广播轻量的 MIME 与文件/文件夹清单元数据（图片与文件**零流量预传输**）。
- 桥接 MyGo 原生延迟渲染剪切板（`transfer.Lazy` + `transfer.FileList` / Windows `CF_HDROP` / Linux `text/uri-list`）：仅在目标设备按下 `Ctrl+V` 时才拉取；文件走最多四条独立的加密连接，带进度、断线续传和取消（大文件在后台接收，传完再粘贴一次），支持**单文件、多文件及整个文件夹递归传输**，自动落盘暂存目录并支持 24 小时自动清理。

### 3. 跨端中转站（SuperHub）
- 支持直接从 Windows 资源管理器 / Linux 文件管理器**拖入文件或文件夹**，或一键收入当前剪切板内容。
- 元数据秒级同步至所有已连接设备，目标端可直接**一键复制**或**将卡片拖出**到任意应用中。

### 4. 原生 GPU 现代 UI、系统托盘、开机自启与版本更新
- 基于 **MyGo + Lobe MyGo** 原生 GPU 渲染，暖白纸感 + 陶土红配色（浅/深色切换，默认浅色）。
- 完整简体中文 / English i18n，自动识别系统语言并支持毫秒级热切换。
- 原生系统托盘常驻、关闭最小化到托盘，支持 **Windows 注册表 / Linux XDG / macOS LaunchAgents** 开机自动启动。
- **自动更新**：在后台从 GitHub Releases 下载新版本，校验签名后安装，重启生效（可关闭；AppImage、.deb、.rpm 安装方式仅提示下载）。

---

## 下载使用

前往 [GitHub Releases](https://github.com/Okysu/suture/releases) 直接下载各平台原生安装包：
- **Windows (`amd64`)**：`suture-setup-*-amd64.exe`（NSIS 安装引导向导）与免安装便携版 `.zip`
- **macOS (`arm64` Apple Silicon & `amd64` Intel)**：`suture-*-arm64.dmg` / `suture-*-amd64.dmg` 磁盘镜像与 `Suture.app` 压缩包
- **Linux (`amd64`)**：`suture-*-linux-amd64.AppImage`、`.deb`、`.rpm` 与 `.tar.gz`

## 构建与打包

需要 **Go 1.27.3+**（全纯 Go 实现，`CGO_ENABLED=0`，Linux 下可直接交叉编译 Windows 与 macOS 可执行文件）。

```bash
# 运行全部单元测试与静态检查
make test
make vet

# 分别编译全平台产物
make build-linux
make build-windows
make build-darwin-arm64
make build-darwin-amd64

# 一键打包四平台发布产物（生成 dist/*.tar.gz 和 dist/*.zip）
make package
```

## 快速使用

1. 在 Windows、Linux 或 macOS 上分别启动 **Suture**。
2. 在任意一台电脑的「局域网设备发现」中点击对方右侧的 **连接设备**（或手动输入 `IP:24800`）。
3. 在「屏幕方位编排」中拖动屏幕方块对齐真实桌面摆放。
4. 直接从任意一台电脑将鼠标滑过共享边缘即可自由控制另一台设备！快捷键 `ScrollLock` 可锁定/解锁当前屏幕光标。

## 开源协议

与 [Deskflow](https://github.com/deskflow/deskflow) 保持一致，本项目采用 **GNU General Public License v2.0 (GPL-2.0)** 协议开源，详见 [LICENSE](LICENSE)。
