package ui

import (
	"fmt"
	"strings"

	"github.com/egoist/mygo/ui"
)

// Messages holds all user-facing strings for Suture in one language.
type Messages struct {
	WindowTitle string

	// Navigation & Sidebar
	StatusActive     string
	StatusStopped    string
	PeersConnected   string
	SectionWorkspace string
	SectionSystem    string
	NavTopology      string
	NavSuperHub      string
	NavClipboard     string
	NavSettings      string
	BtnStartSharing  string
	BtnStopSharing   string
	TipLockCursor    string
	TipUnlockCursor  string
	TipDarkTheme     string
	TipLightTheme    string
	TipSwitchLang    string

	// Header & Banners
	TitleTopology   string
	TitleSuperHub   string
	TitleClipboard  string
	TitleSettings   string
	BadgeLocked     string
	BadgePeerPort   string
	BadgeConnected  string
	BadgeError      string
	BadgeNotice     string
	NoticeInput     string
	ToastStarted    string
	ToastStopped    string
	ToastStartFail  string
	ToastHostMode   string
	ToastClientMode string
	ToastConnecting string

	// Topology View
	CardThisDevice       string
	LabelIP              string
	BtnRoleHost          string
	BtnRoleClient        string
	PlaceholderHostAddr  string
	BtnConnect           string
	LabelTLSFingerprint  string
	CardScreenArrange    string
	HintScreenArrange    string
	LabelPositionDevice  string
	BtnLeft              string
	BtnRight             string
	BtnTop               string
	BtnBottom            string
	EmptyRemoteDevices   string
	BadgeThisPC          string
	BadgeOnline          string
	BadgeOffline         string
	CardConnectedPeers   string
	BtnDisconnect        string
	CardKnownPeers       string
	HintKnownPeers       string
	BadgeAutoConnect     string
	BtnForgetPeer        string
	CardLANDiscovery     string
	BtnScanLAN           string
	BadgeFoundCount      string
	HintLANListening     string
	BtnConnectAsClient   string
	RoleHostLabel        string
	RoleClientLabel      string

	// SuperHub View
	HubDropTitle        string
	HubDropSubtitle     string
	HubDropRelease      string
	HubToastAddFail     string
	HubToastPinnedFiles string
	HubPlaceholderNote  string
	HubBtnPinText       string
	HubToastPinnedText  string
	HubBtnPinClipboard  string
	HubBtnOpenFolder    string
	HubSectionItems     string
	HubHintDragOut      string
	HubEmptyTitle       string
	HubEmptySubtitle    string
	HubBadgeReady       string
	HubBadgeFetching    string
	HubBadgeLazy        string
	HubLabelLocalPath   string
	HubLabelError       string
	HubBtnFetch         string
	HubBtnCopy          string
	HubTipRemove        string
	HubToastFetchFail   string
	HubToastFetched     string
	HubToastCopyFail    string
	HubToastCopied      string

	// Clipboard View
	ClipEngineTitle       string
	ClipBadgeZeroCopy     string
	ClipEngineDesc        string
	ClipSectionTransfers  string
	ClipBadgeCompleted    string
	ClipSectionHistory    string
	ClipBadgeItemCount    string
	ClipEmptyTitle        string
	ClipEmptySubtitle     string
	ClipBadgeCached       string
	ClipBadgeLazyOffer    string
	ClipBtnApply          string
	ClipBtnPinHub         string
	ClipToastApplyFail    string
	ClipToastApplied      string
	ClipToastPinnedHub    string

	// Settings View
	SetSectionIdentity      string
	SetLabelDeviceName      string
	SetPlaceholderName      string
	SetBtnSaveName          string
	SetToastRenamed         string
	SetLabelDeviceID        string
	SetSectionNetwork       string
	SetLabelListenPort      string
	SetBtnApplyPort         string
	SetToastPortUpdated     string
	SetToastInvalidPort     string
	SetLabelPairingPIN      string
	SetPlaceholderPIN       string
	SetBtnApplyPIN          string
	SetToastPINUpdated      string
	SetLabelDeadzone        string
	SetLabelSwitchDelay     string
	SetSwitchUnifiedKbd     string
	SetBtnApply             string
	SetToastDeadzone        string
	SetToastSwitchDelay     string
	SetHintDeadzone         string
	SetHintSwitchDelay      string
	SetSectionClipboard     string
	SetSwitchEnableClip     string
	SetSwitchLazyTransfer   string
	SetSwitchAutoClean      string
	SetLabelStagingDir      string
	SetBtnSavePath          string
	SetBtnClearCache        string
	SetToastStagingSaved    string
	SetToastCacheCleared    string
	SetSectionAppearance    string
	SetSwitchDarkMode       string
	SetSwitchMinimizeToTray string
	SetSwitchAutoStartLogin string
	SetToastAutoStartFail   string
	SetLabelLanguage        string
	SetLangAuto             string
	SetLangZh               string
	SetLangEn               string

	// System Tray
	TrayShowWindow    string
	TrayToggleSharing string
	TrayToggleLock    string
	TrayQuit          string

	// Updates & About
	UpdateBadgeNew      string
	UpdateModalTitle    string
	UpdateModalSubtitle string
	UpdateBtnDownload   string
	UpdateBtnLater      string
	SetSectionAbout     string
	SetLabelVersion     string
	SetBtnCheckUpdate   string
	SetBtnOpenRepo      string
	ToastCheckingUpdate string
	ToastUpToDate       string
	ToastUpdateFound    string
	ToastUpdateErr      string
}

var msgZH = Messages{
	WindowTitle: "Suture",

	StatusActive:     "运行中",
	StatusStopped:    "已停止",
	PeersConnected:   "已连接 %d 台设备",
	SectionWorkspace: "工作区",
	SectionSystem:    "系统",
	NavTopology:      "屏幕与键鼠",
	NavSuperHub:      "中转站",
	NavClipboard:     "共享剪切板",
	NavSettings:      "设置",
	BtnStartSharing:  "启动共享",
	BtnStopSharing:   "停止共享",
	TipLockCursor:    "锁定光标在当前屏幕 (ScrollLock)",
	TipUnlockCursor:  "解除光标锁定 (ScrollLock)",
	TipDarkTheme:     "切换到深色模式",
	TipLightTheme:    "切换到浅色模式",
	TipSwitchLang:    "切换界面语言",

	TitleTopology:   "屏幕方位与键鼠共享",
	TitleSuperHub:   "跨端中转站",
	TitleClipboard:  "按需传输共享剪切板",
	TitleSettings:   "偏好设置",
	BadgeLocked:     "光标已锁定",
	BadgePeerPort:   "对等互联 :%d",
	BadgeConnected:  "已连接",
	BadgeError:      "错误",
	BadgeNotice:     "提示",
	NoticeInput:     "输入后端提示：%s",
	ToastStarted:    "Suture 共享服务已启动",
	ToastStopped:    "Suture 共享服务已停止",
	ToastStartFail:  "启动失败：%s",
	ToastHostMode:   "已切换为主控端模式",
	ToastClientMode: "已切换为受控端模式",
	ToastConnecting: "正在连接到 %s",

	CardThisDevice:      "本机设备",
	LabelIP:             "局域网 IP：%s",
	BtnRoleHost:         "主控端",
	BtnRoleClient:       "受控端",
	PlaceholderHostAddr: "对端设备地址，例如 10.126.126.1:24800",
	BtnConnect:          "连接",
	LabelTLSFingerprint: "TLS 1.3 指纹：",
	CardScreenArrange:   "屏幕方位编排",
	HintScreenArrange:   "拖动屏幕方块自由排布，或点击下方方位按钮快速吸附",
	LabelPositionDevice: "调整「%s」相对于「%s」的方位：",
	BtnLeft:             "← 左侧",
	BtnRight:            "→ 右侧",
	BtnTop:              "↑ 上方",
	BtnBottom:           "↓ 下方",
	EmptyRemoteDevices:  "暂未连接远程设备。请在另一台 Windows 或 Linux 设备上启动 Suture。",
	BadgeThisPC:         "本机",
	BadgeOnline:         "在线",
	BadgeOffline:        "离线",
	CardConnectedPeers:  "已连接设备",
	BtnDisconnect:       "断开",
	CardKnownPeers:      "已配对设备（多环境自动重连）",
	HintKnownPeers:      "笔记本在公司与家里切换时，自动按设备 ID 无感识别并重连，各自保留独立屏幕方位",
	BadgeAutoConnect:    "自动重连",
	BtnForgetPeer:       "取消配对",
	CardLANDiscovery:    "局域网设备发现",
	BtnScanLAN:          "立即扫描",
	BadgeFoundCount:     "发现 %d 台",
	HintLANListening:    "正在多网卡广播与组播探测局域网设备 (UDP 24801)...",
	BtnConnectAsClient:  "连接设备",
	RoleHostLabel:       "对等节点",
	RoleClientLabel:     "对等节点",

	HubDropTitle:        "拖拽文件到此处加入中转站",
	HubDropSubtitle:     "文件仅在另一端复制或拖出时才按需传输，零冗余带宽占用",
	HubDropRelease:      "松开鼠标以置顶到中转站",
	HubToastAddFail:     "添加文件失败：%s",
	HubToastPinnedFiles: "已将 %d 个文件加入中转站",
	HubPlaceholderNote:  "输入文本、命令或链接快速置顶到中转站...",
	HubBtnPinText:       "置顶文本",
	HubToastPinnedText:  "已将文本置顶到中转站",
	HubBtnPinClipboard:  "从当前剪切板收入",
	HubBtnOpenFolder:    "打开暂存目录",
	HubSectionItems:     "中转站内容",
	HubHintDragOut:      "可直接将卡片拖出到其他应用，或点击复制后粘贴",
	HubEmptyTitle:       "中转站暂无内容",
	HubEmptySubtitle:    "拖拽文件到上方区域、置顶文本，或在共享剪切板中点击「收入中转站」。",
	HubBadgeReady:       "本地就绪",
	HubBadgeFetching:    "传输中...",
	HubBadgeLazy:        "按需待拉取",
	HubLabelLocalPath:   "本地路径：%s",
	HubLabelError:       "错误：%s",
	HubBtnFetch:         "拉取",
	HubBtnCopy:          "复制",
	HubTipRemove:        "从中转站移除",
	HubToastFetchFail:   "拉取失败：%s",
	HubToastFetched:     "已拉取到本地暂存目录",
	HubToastCopyFail:    "复制失败：%s",
	HubToastCopied:      "已写入剪切板，可直接 Ctrl+V 粘贴",

	ClipEngineTitle:      "按需传输引擎",
	ClipBadgeZeroCopy:    "元数据零拷贝同步",
	ClipEngineDesc:       "在一台设备上按下 Ctrl+C 时，Suture 仅同步轻量的 MIME 与文件清单元数据；仅当在目标设备按下 Ctrl+V 时才以局域网满速流式传输图片或文件。",
	ClipSectionTransfers: "流式传输队列",
	ClipBadgeCompleted:   "已完成",
	ClipSectionHistory:   "剪切板同步记录",
	ClipBadgeItemCount:   "%d 条记录",
	ClipEmptyTitle:       "暂无剪切板同步记录",
	ClipEmptySubtitle:    "在任意已连接设备上复制文字、截图或文件即可在此实时查看。",
	ClipBadgeCached:      "已缓存",
	ClipBadgeLazyOffer:   "待按需拉取",
	ClipBtnApply:         "写入本机剪切板",
	ClipBtnPinHub:        "收入中转站",
	ClipToastApplyFail:   "写入失败：%s",
	ClipToastApplied:     "已写入本机剪切板（按需传输就绪）",
	ClipToastPinnedHub:   "已收入中转站",

	SetSectionIdentity:      "设备信息",
	SetLabelDeviceName:      "设备名称",
	SetPlaceholderName:      "例如 Linux-主力机 或 Windows-台式机",
	SetBtnSaveName:          "保存名称",
	SetToastRenamed:         "设备已重命名为 %s",
	SetLabelDeviceID:        "设备标识",
	SetSectionNetwork:       "网络、安全与边缘切换",
	SetLabelListenPort:      "监听端口",
	SetBtnApplyPort:         "应用端口",
	SetToastPortUpdated:     "监听端口已更新",
	SetToastInvalidPort:     "端口号无效（1-65535）",
	SetLabelPairingPIN:      "连接配对码",
	SetPlaceholderPIN:       "留空则不校验，主控端与受控端需一致",
	SetBtnApplyPIN:          "应用配对码",
	SetToastPINUpdated:      "连接配对码已更新",
	SetLabelDeadzone:        "角落防误触死区 (px)",
	SetLabelSwitchDelay:     "边缘切换延迟 (ms)",
	SetSwitchUnifiedKbd:     "全局键盘跟随（任意设备键盘均输入到当前点击/活跃的屏幕）",
	SetBtnApply:             "应用",
	SetToastDeadzone:        "角落死区已更新",
	SetToastSwitchDelay:     "边缘切换延迟已更新",
	SetHintDeadzone:         "防止光标移动到屏幕四角按钮时误切换设备",
	SetHintSwitchDelay:      "设为 0 表示到达边缘立即切换",
	SetSectionClipboard:     "剪切板与文件暂存",
	SetSwitchEnableClip:     "启用跨设备共享剪切板",
	SetSwitchLazyTransfer:   "启用按需延迟传输（仅在 Ctrl+V 时传输图片与文件）",
	SetSwitchAutoClean:      "启动时自动清理超过 24 小时的暂存文件",
	SetLabelStagingDir:      "文件暂存目录",
	SetBtnSavePath:          "保存目录",
	SetBtnClearCache:        "清空暂存缓存",
	SetToastStagingSaved:    "文件暂存目录已更新",
	SetToastCacheCleared:    "已清空暂存目录缓存",
	SetSectionAppearance:    "外观、托盘与语言",
	SetSwitchDarkMode:       "深色模式",
	SetSwitchMinimizeToTray: "关闭窗口时最小化到系统托盘",
	SetSwitchAutoStartLogin: "开机自动启动 Suture",
	SetToastAutoStartFail:   "设置开机自启失败：%s",
	SetLabelLanguage:        "界面语言",
	SetLangAuto:             "跟随系统",
	SetLangZh:               "简体中文",
	SetLangEn:               "English",

	TrayShowWindow:    "显示 Suture 主窗口",
	TrayToggleSharing: "启动 / 停止共享",
	TrayToggleLock:    "锁定 / 解锁光标",
	TrayQuit:          "退出 Suture",

	UpdateBadgeNew:      "发现新版本 %s",
	UpdateModalTitle:    "发现新版本 %s",
	UpdateModalSubtitle: "当前版本 %s → 最新版本 %s",
	UpdateBtnDownload:   "前往下载更新",
	UpdateBtnLater:      "稍后提醒",
	SetSectionAbout:     "关于与版本更新",
	SetLabelVersion:     "当前版本",
	SetBtnCheckUpdate:   "检查更新",
	SetBtnOpenRepo:      "打开 GitHub 仓库",
	ToastCheckingUpdate: "正在检查 GitHub 最新版本...",
	ToastUpToDate:       "当前已是最新版本 (%s)",
	ToastUpdateFound:    "发现新版本 %s，可查看更新日志",
	ToastUpdateErr:      "检查更新失败：%s",
}

var msgEN = Messages{
	WindowTitle: "Suture",

	StatusActive:     "Active",
	StatusStopped:    "Stopped",
	PeersConnected:   "%d peer(s) connected",
	SectionWorkspace: "Workspace",
	SectionSystem:    "System",
	NavTopology:      "Screens & KVM",
	NavSuperHub:      "SuperHub",
	NavClipboard:     "Clipboard Sync",
	NavSettings:      "Settings",
	BtnStartSharing:  "Start Sharing",
	BtnStopSharing:   "Stop Sharing",
	TipLockCursor:    "Lock cursor to current screen (ScrollLock)",
	TipUnlockCursor:  "Unlock cursor (ScrollLock)",
	TipDarkTheme:     "Switch to Dark Theme",
	TipLightTheme:    "Switch to Light Theme",
	TipSwitchLang:    "Switch Language",

	TitleTopology:   "Screens & KVM Topology",
	TitleSuperHub:   "Cross-Device SuperHub",
	TitleClipboard:  "Lazy Transfer Clipboard",
	TitleSettings:   "Settings",
	BadgeLocked:     "Cursor Locked",
	BadgePeerPort:   "P2P :%d",
	BadgeConnected:  "Connected",
	BadgeError:      "Error",
	BadgeNotice:     "Notice",
	NoticeInput:     "Input backend notice: %s",
	ToastStarted:    "Suture sharing started",
	ToastStopped:    "Suture sharing stopped",
	ToastStartFail:  "Start failed: %s",
	ToastHostMode:   "Switched to Host mode",
	ToastClientMode: "Switched to Client mode",
	ToastConnecting: "Connecting to %s",

	CardThisDevice:      "This Device",
	LabelIP:             "LAN IP: %s",
	BtnRoleHost:         "Host",
	BtnRoleClient:       "Client",
	PlaceholderHostAddr: "Peer IP:Port (e.g. 10.126.126.1:24800)",
	BtnConnect:          "Connect",
	LabelTLSFingerprint: "TLS 1.3 Fingerprint:",
	CardScreenArrange:   "Screen Arrangement",
	HintScreenArrange:   "Drag screens directly to arrange, or snap using the direction buttons below",
	LabelPositionDevice: "Position \"%s\" relative to \"%s\":",
	BtnLeft:             "← Left",
	BtnRight:            "→ Right",
	BtnTop:              "↑ Top",
	BtnBottom:           "↓ Bottom",
	EmptyRemoteDevices:  "No remote devices connected yet. Start Suture on your Windows or Linux peer.",
	BadgeThisPC:         "This PC",
	BadgeOnline:         "Online",
	BadgeOffline:        "Offline",
	CardConnectedPeers:  "Connected Peers",
	BtnDisconnect:       "Disconnect",
	CardKnownPeers:      "Paired Devices (Multi-Location Auto-Connect)",
	HintKnownPeers:      "Carry your laptop between Office and Home — Suture auto-connects by Device ID and keeps each desk's layout separate",
	BadgeAutoConnect:    "Auto-Connect",
	BtnForgetPeer:       "Forget",
	CardLANDiscovery:    "LAN Auto-Discovery",
	BtnScanLAN:          "Scan Now",
	BadgeFoundCount:     "%d found",
	HintLANListening:    "Probing all LAN subnets & multicast for Suture peers (UDP 24801)...",
	BtnConnectAsClient:  "Connect",
	RoleHostLabel:       "Peer",
	RoleClientLabel:     "Peer",

	HubDropTitle:        "Drag & Drop Files Into SuperHub",
	HubDropSubtitle:     "Files stay on this device until another device drags or copies them — zero wasted bandwidth",
	HubDropRelease:      "Release to pin to SuperHub",
	HubToastAddFail:     "Failed to add files: %s",
	HubToastPinnedFiles: "Pinned %d file(s) to SuperHub",
	HubPlaceholderNote:  "Pin a quick note, command, or URL to SuperHub...",
	HubBtnPinText:       "Pin Text",
	HubToastPinnedText:  "Pinned text to SuperHub",
	HubBtnPinClipboard:  "Capture Clipboard",
	HubBtnOpenFolder:    "Open Staging Folder",
	HubSectionItems:     "Shared Staging Items",
	HubHintDragOut:      "Drag any card directly into another app, or click Copy to paste",
	HubEmptyTitle:       "SuperHub is empty",
	HubEmptySubtitle:    "Drop files above, pin text, or pin any item from Clipboard Sync.",
	HubBadgeReady:       "Ready Locally",
	HubBadgeFetching:    "Fetching...",
	HubBadgeLazy:        "On-Demand",
	HubLabelLocalPath:   "Local path: %s",
	HubLabelError:       "Error: %s",
	HubBtnFetch:         "Fetch",
	HubBtnCopy:          "Copy",
	HubTipRemove:        "Remove from SuperHub",
	HubToastFetchFail:   "Fetch failed: %s",
	HubToastFetched:     "Fetched to local staging directory",
	HubToastCopyFail:    "Copy failed: %s",
	HubToastCopied:      "Copied to clipboard — ready to Ctrl+V",

	ClipEngineTitle:      "Lazy Transfer Engine",
	ClipBadgeZeroCopy:    "Zero-Copy Metadata Sync",
	ClipEngineDesc:       "When you press Ctrl+C on one OS, Suture broadcasts only MIME headers & file metadata. Images and files stream at full LAN speed only when you press Ctrl+V on the target OS.",
	ClipSectionTransfers: "Streaming Transfers",
	ClipBadgeCompleted:   "Completed",
	ClipSectionHistory:   "Clipboard Offer History",
	ClipBadgeItemCount:   "%d item(s)",
	ClipEmptyTitle:       "No clipboard offers yet",
	ClipEmptySubtitle:    "Copy text, an image, or a file on any connected device to see it appear here.",
	ClipBadgeCached:      "Cached",
	ClipBadgeLazyOffer:   "Lazy Offer",
	ClipBtnApply:         "Apply to Clipboard",
	ClipBtnPinHub:        "Pin to SuperHub",
	ClipToastApplyFail:   "Apply failed: %s",
	ClipToastApplied:     "Applied to clipboard (Lazy Transfer ready)",
	ClipToastPinnedHub:   "Pinned to SuperHub",

	SetSectionIdentity:      "Device Identity",
	SetLabelDeviceName:      "Device Name",
	SetPlaceholderName:      "e.g. Linux-Workstation or Windows-Desktop",
	SetBtnSaveName:          "Save Name",
	SetToastRenamed:         "Device renamed to %s",
	SetLabelDeviceID:        "Device ID",
	SetSectionNetwork:       "Network, Security & Screen Switching",
	SetLabelListenPort:      "Listen Port",
	SetBtnApplyPort:         "Apply Port",
	SetToastPortUpdated:     "Updated listen port",
	SetToastInvalidPort:     "Invalid port number (1-65535)",
	SetLabelPairingPIN:      "Pairing PIN",
	SetPlaceholderPIN:       "Optional; leave blank to disable PIN check",
	SetBtnApplyPIN:          "Apply PIN",
	SetToastPINUpdated:      "Pairing PIN updated",
	SetLabelDeadzone:        "Corner Deadzone (px)",
	SetLabelSwitchDelay:     "Switch Delay (ms)",
	SetSwitchUnifiedKbd:     "Unified Keyboard (Route any device's keyboard to the active screen)",
	SetBtnApply:             "Apply",
	SetToastDeadzone:        "Updated corner deadzone",
	SetToastSwitchDelay:     "Updated edge switch delay",
	SetHintDeadzone:         "Prevents accidental screen switches at screen corners",
	SetHintSwitchDelay:      "Set 0 for instant edge switching",
	SetSectionClipboard:     "Clipboard & File Staging",
	SetSwitchEnableClip:     "Enable Shared Clipboard Sync",
	SetSwitchLazyTransfer:   "Lazy Transfer (Only stream images & files on Ctrl+V)",
	SetSwitchAutoClean:      "Auto-clean staging files older than 24 hours on startup",
	SetLabelStagingDir:      "File Staging Directory",
	SetBtnSavePath:          "Save Path",
	SetBtnClearCache:        "Clear Cache",
	SetToastStagingSaved:    "Updated staging directory",
	SetToastCacheCleared:    "Cleared staging directory cache",
	SetSectionAppearance:    "Appearance, Tray & Language",
	SetSwitchDarkMode:       "Dark Mode",
	SetSwitchMinimizeToTray: "Minimize to system tray when closing window",
	SetSwitchAutoStartLogin: "Launch Suture automatically at system login",
	SetToastAutoStartFail:   "Failed to update autostart: %s",
	SetLabelLanguage:        "Language",
	SetLangAuto:             "Follow System",
	SetLangZh:               "简体中文",
	SetLangEn:               "English",

	TrayShowWindow:    "Show Suture Window",
	TrayToggleSharing: "Start / Stop Sharing",
	TrayToggleLock:    "Lock / Unlock Cursor",
	TrayQuit:          "Quit Suture",

	UpdateBadgeNew:      "Update %s",
	UpdateModalTitle:    "New Version Available: %s",
	UpdateModalSubtitle: "Current %s → Latest %s",
	UpdateBtnDownload:   "Open Release Page",
	UpdateBtnLater:      "Later",
	SetSectionAbout:     "About & Updates",
	SetLabelVersion:     "Current Version",
	SetBtnCheckUpdate:   "Check for Updates",
	SetBtnOpenRepo:      "Open GitHub Repo",
	ToastCheckingUpdate: "Checking GitHub for updates...",
	ToastUpToDate:       "You are up to date (%s)",
	ToastUpdateFound:    "Update %s is available!",
	ToastUpdateErr:      "Update check failed: %s",
}

func isChineseLocale(locale string) bool {
	l := strings.ToLower(strings.TrimSpace(locale))
	return strings.HasPrefix(l, "zh")
}

func (a *App) effectiveLocale() string {
	if a.langChoice != "" {
		return a.langChoice
	}
	if a.systemLocale != "" {
		return a.systemLocale
	}
	return "en"
}

func (a *App) isChinese() bool {
	return isChineseLocale(a.effectiveLocale())
}

func (a *App) tr(_ *ui.Context) *Messages {
	if a.isChinese() {
		return &msgZH
	}
	return &msgEN
}

func (a *App) trCurrent() *Messages {
	if a.isChinese() {
		return &msgZH
	}
	return &msgEN
}

func fmtMsg(format string, args ...any) string {
	return fmt.Sprintf(format, args...)
}
