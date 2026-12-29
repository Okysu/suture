package ui

import (
	"fmt"
	"strings"
)

// Messages holds the texts of the interface in one language.
type Messages struct {

	// main
	Search           string
	Clear            string
	DevicesConnected string
	DevicesNone      string
	DevicesStopped   string
	Settings         string
	Devices          string
	Back             string
	FilterAll        string
	FilterText       string
	FilterLink       string
	FilterImage      string
	FilterFiles      string
	FilterHub        string
	Today            string
	Yesterday        string
	FromHere         string
	FromDevice       string
	Copy             string
	Copied           string
	Show             string
	Hide             string
	SecretMeta       string
	ImageTitle       string
	ImageUnsized     string
	FilesTitle       string
	Locate           string
	FoundCount       string
	Located          string
	BackToResults    string
	BackToTop        string
	NoMatch          string
	NoMatchHint      string
	EmptyTitle       string
	EmptyHint        string
	EmptyKind        string
	PinHub           string
	OpenLink         string
	OpenFolder       string
	Delete           string
	ToastPinned      string
	ToastFail        string
	ErrOffline       string
	ErrGone          string
	Fetching         string
	FetchingItem     string

	NotCopied         string
	ErrTooManyFiles   string
	ErrNoSpace        string
	ErrConnection     string
	UpdateProgress    string
	UpdateReady       string
	UpdateInstall     string
	UpdateRestart     string
	UpdateNextLaunch  string
	UpdateReadyHint   string
	UpdateBackground  string
	UpdateDownloading string
	UpdateFailed      string
	AutoUpdate        string
	AutoUpdateHint    string
	AutoUpdateMacHint string
	AutoUpdateCannot  string

	PasteReceiving  string
	PasteReady      string
	PasteKept       string
	PasteFailed     string
	TransferSending string
	TransferCancel  string
	TransferClose   string
	TransferRetry   string
	TransferAverage string
	TransferLeft    string
	Seconds         string
	Minutes         string
	Hours           string
	ToastDragLater  string

	// banners
	InputError string
	// Shown on macOS until the user allows Suture to read the input.
	InputAccessibility string
	InputMonitoring    string
	OpenSettings       string
	UpdateNew          string
	UpdateTitle        string
	UpdateSubtitle     string
	UpdateDownload     string
	UpdateLater        string
	ToastChecking      string
	ToastUpToDate      string
	ToastUpdateErr     string

	// device panel and page
	Collapse         string
	ThisDevice       string
	ConnectedLeft    string
	ConnectedRight   string
	ConnectedTop     string
	ConnectedBottom  string
	ConnectedPlain   string
	OfflineAuto      string
	OfflineManual    string
	Controlling      string
	NoDevices        string
	NoDevicesHint    string
	ManageDevices    string
	LockPointer      string
	UnlockPointer    string
	StartSharing     string
	StopSharing      string
	SharingOff       string
	ToastStartFail   string
	ScreenLayout     string
	ScreenLayoutHint string
	PlaceDevice      string
	Left             string
	Right            string
	Top              string
	Bottom           string
	MyDevices        string
	Disconnect       string
	Forget           string
	Connect          string
	ToastConnecting  string
	Nearby           string
	NearbyNone       string
	Rescan           string
	ByAddress        string
	AddressHint      string
	MyAddress        string

	// shelf
	HubDrop          string
	HubDropRelease   string
	HubNote          string
	HubFromClipboard string
	HubOpenFolder    string
	HubEmpty         string
	HubEmptyHint     string
	HubFetch         string
	HubFetching      string
	HubReady         string
	HubRemote        string
	HubRemove        string
	ToastFetched     string

	// settings
	CatShortcuts          string
	CatClipboard          string
	CatConnection         string
	CatGeneral            string
	CatAbout              string
	DescShortcuts         string
	DescClipboardSaved    string
	DescClipboardMemory   string
	DescClipboardFailed   string
	KeyOpen               string
	KeyOpenHint           string
	KeyLock               string
	KeyLockHint           string
	KeyLocate             string
	KeyLocateHint         string
	KeyPress              string
	KeyNeedsMod           string
	KeyLockOnly           string
	KeyTaken              string
	KeyInUse              string
	Retention             string
	RetentionHint         string
	RetentionSession      string
	RetentionDays         string
	RetentionForever      string
	RetentionConfirmTitle string
	RetentionConfirmText  string
	MaskSecrets           string
	MaskSecretsHint       string
	SyncClipboard         string
	SyncClipboardHint     string
	LazyTransfer          string
	LazyTransferHint      string
	StagingDir            string
	StagingDirHint        string
	AutoClean             string
	AutoCleanHint         string
	ClearCache            string
	ToastCacheCleared     string
	ClearHistory          string
	ClearHistoryHint      string
	ClearAction           string
	ClearConfirmTitle     string
	ClearConfirmText      string
	Cancel                string
	ToastCleared          string
	DeviceName            string
	DeviceNameHint        string
	PairingPIN            string
	PairingPINHint        string
	NotSet                string
	ListenPort            string
	ListenPortHint        string
	ToastBadPort          string
	SwitchDelay           string
	SwitchDelayHint       string
	Deadzone              string
	DeadzoneHint          string
	UnifiedKeyboard       string
	UnifiedKeyboardHint   string
	ToastSaved            string
	Appearance            string
	ThemeSystem           string
	ThemeLight            string
	ThemeDark             string
	Language              string
	LangAuto              string
	LoginStart            string
	ToastLoginFail        string
	CloseToTray           string
	CloseToTrayHint       string
	Version               string
	CheckUpdate           string
	Source                string
	OpenRepo              string
	DeviceID              string
	Fingerprint           string

	// quick window
	QuickChoose   string
	QuickCopy     string
	QuickLocate   string
	QuickClose    string
	QuickFetching string

	// tray
	TrayShow   string
	TrayQuick  string
	TrayToggle string
	TrayLock   string
	TrayQuit   string
}

var msgZH = Messages{

	// main
	Search:           `搜索剪贴板历史`,
	Clear:            `清除`,
	DevicesConnected: `%d 台设备已连接`,
	DevicesNone:      `没有连接的设备`,
	DevicesStopped:   `共享已停止`,
	Settings:         `设置`,
	Devices:          `设备`,
	Back:             `返回剪贴板`,
	FilterAll:        `全部`,
	FilterText:       `文本`,
	FilterLink:       `链接`,
	FilterImage:      `图片`,
	FilterFiles:      `文件`,
	FilterHub:        `中转站`,
	Today:            `今天`,
	Yesterday:        `昨天`,
	FromHere:         `来自本机`,
	FromDevice:       `来自 %s`,
	Copy:             `复制`,
	Copied:           `已复制`,
	Show:             `显示`,
	Hide:             `隐藏`,
	SecretMeta:       `疑似密码，已隐藏`,
	ImageTitle:       `图片 %d × %d`,
	ImageUnsized:     `图片`,
	FilesTitle:       `%s 等 %d 个`,
	Locate:           `定位`,
	FoundCount:       `找到 %d 条。点“定位”可查看它前后复制过的内容`,
	Located:          `已定位，上下是当时前后复制的内容`,
	BackToResults:    `返回搜索结果`,
	BackToTop:        `回到最新`,
	NoMatch:          `没有匹配的记录`,
	NoMatchHint:      `换个关键词试试，也可以搜设备名。`,
	EmptyTitle:       `复制点什么吧`,
	EmptyHint:        `在这台或已连接的设备上复制，内容会按时间排在这里。`,
	EmptyKind:        `还没有这类内容`,
	PinHub:           `放入中转站`,
	OpenLink:         `打开链接`,
	OpenFolder:       `打开所在文件夹`,
	Delete:           `删除`,
	ToastPinned:      `已放入中转站`,
	ToastFail:        `没有成功：%s`,
	ErrOffline:       `“%s”不在线，内容还没有传到本机`,
	ErrGone:          `内容已不在本机`,
	Fetching:         `正在取回 %s`,
	FetchingItem:     `内容`,

	NotCopied:         `没有同步到其他设备`,
	ErrTooManyFiles:   `文件太多了，一次最多 %d 个。可以先压缩成一个文件`,
	ErrNoSpace:        `磁盘空间不够，清理后再试`,
	ErrConnection:     `连接断开了`,
	UpdateProgress:    `正在更新到 %s · %d%%`,
	UpdateReady:       `重启以使用 %s`,
	UpdateInstall:     `下载并安装`,
	UpdateRestart:     `立即重启`,
	UpdateNextLaunch:  `下次启动时`,
	UpdateReadyHint:   `已安装好，重启后生效。重启时会短暂断开与其他设备的连接。`,
	UpdateBackground:  `在后台继续`,
	UpdateDownloading: `正在下载并安装，期间可以照常使用`,
	UpdateFailed:      `更新失败：%s`,
	AutoUpdate:        `自动更新`,
	AutoUpdateHint:    `在后台下载并安装新版本，重启后生效`,
	AutoUpdateMacHint: `在后台下载并安装新版本。更新后可能要重新授予辅助功能和输入监控权限`,
	AutoUpdateCannot:  `当前的安装方式不支持，有新版本时会提示下载`,

	PasteReceiving:  `文件较大，正在后台接收`,
	PasteReady:      `已传完，再粘贴一次即可`,
	PasteKept:       `已传完，可在历史里复制`,
	PasteFailed:     `没有传完`,
	TransferSending: `正在把 %s 发给 %s`,
	TransferCancel:  `取消传输`,
	TransferClose:   `关闭`,
	TransferRetry:   `继续`,
	TransferAverage: `平均 %s`,
	TransferLeft:    `还要 %s`,
	Seconds:         `%d 秒`,
	Minutes:         `%d 分钟`,
	Hours:           `%s 小时`,
	ToastDragLater:  `文件较大，传完后再拖一次`,

	// banners
	InputError: `键鼠共享不可用：%s`,

	InputAccessibility: `Suture 还没有“辅助功能”权限，这台 Mac 暂时不能用键鼠控制其他设备，也不能被控制。请在系统设置里打开 Suture 的开关。如果已经打开却仍显示这条提示，说明授权属于旧版本：用减号把 Suture 从列表里移除，再重新添加。`,
	InputMonitoring:    `Suture 还没有“输入监控”权限，这台 Mac 的键鼠暂时不能控制其他设备。请在系统设置里打开 Suture 的开关，然后重启 Suture。如果已经打开却仍显示这条提示，说明授权属于旧版本：用减号把 Suture 从列表里移除，再重新添加。`,
	OpenSettings:       `打开系统设置`,
	UpdateNew:          `新版本 %s`,
	UpdateTitle:        `新版本 %s`,
	UpdateSubtitle:     `当前版本 %s`,
	UpdateDownload:     `前往下载`,
	UpdateLater:        `稍后`,
	ToastChecking:      `正在检查更新`,
	ToastUpToDate:      `已是最新版本（%s）`,
	ToastUpdateErr:     `检查更新失败：%s`,

	// device panel and page
	Collapse:         `收起`,
	ThisDevice:       `本机`,
	ConnectedLeft:    `已连接，在本机左侧`,
	ConnectedRight:   `已连接，在本机右侧`,
	ConnectedTop:     `已连接，在本机上方`,
	ConnectedBottom:  `已连接，在本机下方`,
	ConnectedPlain:   `已连接`,
	OfflineAuto:      `离线，上线后自动连接`,
	OfflineManual:    `离线`,
	Controlling:      `正在控制`,
	NoDevices:        `还没有设备`,
	NoDevicesHint:    `在另一台电脑上打开 Suture，同一局域网内会自动出现。`,
	ManageDevices:    `管理设备和屏幕位置`,
	LockPointer:      `把指针锁定在本机`,
	UnlockPointer:    `解除指针锁定`,
	StartSharing:     `开始共享`,
	StopSharing:      `停止共享`,
	SharingOff:       `共享已停止，指针和剪贴板不会跨设备。`,
	ToastStartFail:   `启动失败：%s`,
	ScreenLayout:     `屏幕位置`,
	ScreenLayoutHint: `按实际摆放拖动屏幕，指针会从相邻的边缘穿过去。`,
	PlaceDevice:      `把“%s”放在本机的`,
	Left:             `左侧`,
	Right:            `右侧`,
	Top:              `上方`,
	Bottom:           `下方`,
	MyDevices:        `我的设备`,
	Disconnect:       `断开`,
	Forget:           `忘记`,
	Connect:          `连接`,
	ToastConnecting:  `正在连接 %s`,
	Nearby:           `附近发现`,
	NearbyNone:       `正在查找同一局域网里的 Suture`,
	Rescan:           `重新查找`,
	ByAddress:        `按地址连接`,
	AddressHint:      `例如 192.0.2.20`,
	MyAddress:        `本机地址 %s`,

	// shelf
	HubDrop:          `把文件拖到这里，其他设备马上能看到`,
	HubDropRelease:   `松开即可放入`,
	HubNote:          `写一段文字或粘贴链接，回车放入`,
	HubFromClipboard: `放入当前剪贴板`,
	HubOpenFolder:    `打开存放目录`,
	HubEmpty:         `中转站是空的`,
	HubEmptyHint:     `放在这里的内容会一直保留，可以直接拖到其他程序里。`,
	HubFetch:         `取回本机`,
	HubFetching:      `正在取回`,
	HubReady:         `已在本机`,
	HubRemote:        `用到时再取回`,
	HubRemove:        `移出中转站`,
	ToastFetched:     `已取回本机`,

	// settings
	CatShortcuts:          `快捷键`,
	CatClipboard:          `剪贴板`,
	CatConnection:         `连接`,
	CatGeneral:            `通用`,
	CatAbout:              `关于`,
	DescShortcuts:         `点一下右侧，再按下新的组合键，Esc 取消。前两项在任何程序里都有效。`,
	DescClipboardSaved:    `历史加密保存在这台电脑上，密钥在系统凭据库里。`,
	DescClipboardMemory:   `历史只在 Suture 运行时保留，不写入磁盘。`,
	DescClipboardFailed:   `历史没有保存到磁盘，退出后会清空。原因：%s`,
	KeyOpen:               `打开剪贴板历史`,
	KeyOpenHint:           `弹出小窗，光标直接在搜索框里`,
	KeyLock:               `锁定或解除指针`,
	KeyLockHint:           `锁定后指针不会跑到别的设备。可用 ScrollLock、Pause 或 F1–F12`,
	KeyLocate:             `定位选中的记录`,
	KeyLocateHint:         `在搜索结果和小窗里使用`,
	KeyPress:              `请按下新按键`,
	KeyNeedsMod:           `需要搭配 Ctrl、Alt 等修饰键`,
	KeyLockOnly:           `只能用 ScrollLock、Pause 或 F1–F12`,
	KeyTaken:              `这个组合键已被占用，换一个试试`,
	KeyInUse:              `快捷键 %s 已被其他程序占用，可在设置里更换`,
	Retention:             `保留时间`,
	RetentionHint:         `到期自动删除`,
	RetentionSession:      `仅本次运行`,
	RetentionDays:         `%d 天`,
	RetentionForever:      `一直保留`,
	RetentionConfirmTitle: `不再把历史保存到磁盘？`,
	RetentionConfirmText:  `已保存的历史文件会被删除，无法恢复。当前列表保留到退出为止，其中的图片会一并删除。`,
	MaskSecrets:           `遮住疑似密码`,
	MaskSecretsHint:       `点“显示”才看得到，搜索仍能找到`,
	SyncClipboard:         `跨设备同步`,
	SyncClipboardHint:     `在其他设备上直接粘贴`,
	LazyTransfer:          `粘贴时才传输大内容`,
	LazyTransferHint:      `图片和文件在用到时才占用网络`,
	StagingDir:            `文件存放目录`,
	StagingDirHint:        `从其他设备取回的文件放在这里`,
	AutoClean:             `自动清理取回的文件`,
	AutoCleanHint:         `启动时删除超过 24 小时的`,
	ClearCache:            `清理`,
	ToastCacheCleared:     `已清理取回的文件`,
	ClearHistory:          `清空历史`,
	ClearHistoryHint:      `中转站里的内容会保留`,
	ClearAction:           `清空`,
	ClearConfirmTitle:     `清空全部历史？`,
	ClearConfirmText:      `%d 条记录会从这台电脑上删除，无法恢复。`,
	Cancel:                `取消`,
	ToastCleared:          `历史已清空`,
	DeviceName:            `设备名称`,
	DeviceNameHint:        `其他设备看到的名字`,
	PairingPIN:            `配对 PIN`,
	PairingPINHint:        `所有设备填一样的，留空则不需要`,
	NotSet:                `未设置`,
	ListenPort:            `监听端口`,
	ListenPortHint:        `防火墙需要放行这个端口`,
	ToastBadPort:          `端口要在 1 到 65535 之间`,
	SwitchDelay:           `边缘切换延迟`,
	SwitchDelayHint:       `指针在边缘停留多少毫秒才切换`,
	Deadzone:              `角落防误触`,
	DeadzoneHint:          `离屏幕角多少像素内不切换`,
	UnifiedKeyboard:       `键盘跟随指针`,
	UnifiedKeyboardHint:   `任何一台的键盘都输入到当前使用的屏幕`,
	ToastSaved:            `已保存`,
	Appearance:            `外观`,
	ThemeSystem:           `跟随系统`,
	ThemeLight:            `浅色`,
	ThemeDark:             `深色`,
	Language:              `语言`,
	LangAuto:              `跟随系统`,
	LoginStart:            `登录时启动`,
	ToastLoginFail:        `没有设置成功：%s`,
	CloseToTray:           `关闭窗口后留在托盘`,
	CloseToTrayHint:       `关掉的话，关闭窗口就会退出 Suture`,
	Version:               `版本`,
	CheckUpdate:           `检查更新`,
	Source:                `源代码`,
	OpenRepo:              `打开 GitHub`,
	DeviceID:              `设备标识`,
	Fingerprint:           `TLS 指纹`,

	// quick window
	QuickChoose:   `选择`,
	QuickCopy:     `复制并关闭`,
	QuickLocate:   `定位`,
	QuickClose:    `关闭`,
	QuickFetching: `正在取回内容`,

	// tray
	TrayShow:   `显示 Suture`,
	TrayQuick:  `剪贴板历史小窗`,
	TrayToggle: `开始或停止共享`,
	TrayLock:   `锁定或解除指针`,
	TrayQuit:   `退出 Suture`,
}

var msgEN = Messages{

	// main
	Search:           `Search clipboard history`,
	Clear:            `Clear`,
	DevicesConnected: `%d connected`,
	DevicesNone:      `No devices connected`,
	DevicesStopped:   `Sharing is off`,
	Settings:         `Settings`,
	Devices:          `Devices`,
	Back:             `Back to clipboard`,
	FilterAll:        `All`,
	FilterText:       `Text`,
	FilterLink:       `Links`,
	FilterImage:      `Images`,
	FilterFiles:      `Files`,
	FilterHub:        `Shelf`,
	Today:            `Today`,
	Yesterday:        `Yesterday`,
	FromHere:         `This device`,
	FromDevice:       `%s`,
	Copy:             `Copy`,
	Copied:           `Copied`,
	Show:             `Show`,
	Hide:             `Hide`,
	SecretMeta:       `Likely a password, hidden`,
	ImageTitle:       `Image %d × %d`,
	ImageUnsized:     `Image`,
	FilesTitle:       `%s, %d files`,
	Locate:           `Locate`,
	FoundCount:       `%d found. Locate shows what was copied around a result`,
	Located:          `Shown in the timeline, with what was copied around it`,
	BackToResults:    `Back to results`,
	BackToTop:        `Back to newest`,
	NoMatch:          `Nothing matches`,
	NoMatchHint:      `Try other words, or a device's name.`,
	EmptyTitle:       `Copy something`,
	EmptyHint:        `What you copy here or on a connected device appears here, newest first.`,
	EmptyKind:        `None of these yet`,
	PinHub:           `Put on the shelf`,
	OpenLink:         `Open link`,
	OpenFolder:       `Show in folder`,
	Delete:           `Delete`,
	ToastPinned:      `Put on the shelf`,
	ToastFail:        `That didn't work: %s`,
	ErrOffline:       `%s is offline, and this was never downloaded`,
	ErrGone:          `The content is no longer on this device`,
	Fetching:         `Downloading %s`,
	FetchingItem:     `content`,

	NotCopied:         `Not shared with other devices`,
	ErrTooManyFiles:   `Too many files: at most %d at once. Compress them into one file first`,
	ErrNoSpace:        `Not enough disk space. Free some and try again`,
	ErrConnection:     `The connection was lost`,
	UpdateProgress:    `Updating to %s · %d%%`,
	UpdateReady:       `Restart to use %s`,
	UpdateInstall:     `Download and install`,
	UpdateRestart:     `Restart now`,
	UpdateNextLaunch:  `At next launch`,
	UpdateReadyHint:   `Installed. It takes effect after a restart, which briefly disconnects other devices.`,
	UpdateBackground:  `Continue in background`,
	UpdateDownloading: `Downloading and installing. You can keep working`,
	UpdateFailed:      `Update failed: %s`,
	AutoUpdate:        `Automatic updates`,
	AutoUpdateHint:    `Downloads and installs new versions in the background, for the next launch`,
	AutoUpdateMacHint: `Downloads and installs new versions in the background. macOS may ask for the Accessibility and Input Monitoring permissions again`,
	AutoUpdateCannot:  `Not possible for this kind of installation. You are told about new versions`,

	PasteReceiving:  `Big files: receiving in the background`,
	PasteReady:      `Received. Paste once more`,
	PasteKept:       `Received. Copy it from the history`,
	PasteFailed:     `Not finished`,
	TransferSending: `Sending %s to %s`,
	TransferCancel:  `Cancel transfer`,
	TransferClose:   `Close`,
	TransferRetry:   `Resume`,
	TransferAverage: `%s on average`,
	TransferLeft:    `%s left`,
	Seconds:         `%d s`,
	Minutes:         `%d min`,
	Hours:           `%s h`,
	ToastDragLater:  `Big files: drag them again once received`,

	// banners
	InputError: `Mouse and keyboard sharing is unavailable: %s`,

	InputAccessibility: `Suture does not have the Accessibility permission, so this Mac cannot control other devices or be controlled. Turn Suture on in System Settings. If it is on already, the permission belongs to an older version: remove Suture from the list with the minus button and add it again.`,
	InputMonitoring:    `Suture does not have the Input Monitoring permission, so the mouse and keyboard of this Mac cannot control other devices. Turn Suture on in System Settings, then restart Suture. If it is on already, the permission belongs to an older version: remove Suture from the list with the minus button and add it again.`,
	OpenSettings:       `Open System Settings`,
	UpdateNew:          `%s available`,
	UpdateTitle:        `Version %s is available`,
	UpdateSubtitle:     `You have %s`,
	UpdateDownload:     `Download`,
	UpdateLater:        `Later`,
	ToastChecking:      `Checking for updates`,
	ToastUpToDate:      `You have the latest version (%s)`,
	ToastUpdateErr:     `Could not check for updates: %s`,

	// device panel and page
	Collapse:         `Collapse`,
	ThisDevice:       `This device`,
	ConnectedLeft:    `Connected, to the left`,
	ConnectedRight:   `Connected, to the right`,
	ConnectedTop:     `Connected, above`,
	ConnectedBottom:  `Connected, below`,
	ConnectedPlain:   `Connected`,
	OfflineAuto:      `Offline, connects when it is back`,
	OfflineManual:    `Offline`,
	Controlling:      `In control`,
	NoDevices:        `No devices yet`,
	NoDevicesHint:    `Open Suture on another computer on this network and it shows up here.`,
	ManageDevices:    `Manage devices and screens`,
	LockPointer:      `Lock the pointer here`,
	UnlockPointer:    `Unlock the pointer`,
	StartSharing:     `Start sharing`,
	StopSharing:      `Stop sharing`,
	SharingOff:       `Sharing is off: the pointer and clipboard stay on this device.`,
	ToastStartFail:   `Could not start: %s`,
	ScreenLayout:     `Screens`,
	ScreenLayoutHint: `Drag the screens to match your desk. The pointer crosses where they touch.`,
	PlaceDevice:      `Put %s`,
	Left:             `Left`,
	Right:            `Right`,
	Top:              `Above`,
	Bottom:           `Below`,
	MyDevices:        `My devices`,
	Disconnect:       `Disconnect`,
	Forget:           `Forget`,
	Connect:          `Connect`,
	ToastConnecting:  `Connecting to %s`,
	Nearby:           `Nearby`,
	NearbyNone:       `Looking for Suture on this network`,
	Rescan:           `Look again`,
	ByAddress:        `Connect by address`,
	AddressHint:      `Such as 192.0.2.20`,
	MyAddress:        `This device: %s`,

	// shelf
	HubDrop:          `Drop files here and your other devices see them at once`,
	HubDropRelease:   `Release to add`,
	HubNote:          `Type some text or paste a link, then press Enter`,
	HubFromClipboard: `Add the clipboard`,
	HubOpenFolder:    `Open the folder`,
	HubEmpty:         `The shelf is empty`,
	HubEmptyHint:     `What you put here stays, and can be dragged into other apps.`,
	HubFetch:         `Download`,
	HubFetching:      `Downloading`,
	HubReady:         `On this device`,
	HubRemote:        `Downloaded when used`,
	HubRemove:        `Remove`,
	ToastFetched:     `Downloaded`,

	// settings
	CatShortcuts:          `Shortcuts`,
	CatClipboard:          `Clipboard`,
	CatConnection:         `Connection`,
	CatGeneral:            `General`,
	CatAbout:              `About`,
	DescShortcuts:         `Click a shortcut, then press the new keys; Esc cancels. The first two work in every app.`,
	DescClipboardSaved:    `History is encrypted on this computer, with its key in the system's credential store.`,
	DescClipboardMemory:   `History lasts while Suture runs and is not written to disk.`,
	DescClipboardFailed:   `History is not being saved and is lost when you quit. Reason: %s`,
	KeyOpen:               `Open clipboard history`,
	KeyOpenHint:           `A small window, ready to search`,
	KeyLock:               `Lock or unlock the pointer`,
	KeyLockHint:           `Locked, it stays on this device. ScrollLock, Pause or F1–F12`,
	KeyLocate:             `Locate the chosen result`,
	KeyLocateHint:         `In search results and the small window`,
	KeyPress:              `Press the new keys`,
	KeyNeedsMod:           `Add Ctrl, Alt or another modifier`,
	KeyLockOnly:           `Use ScrollLock, Pause or F1–F12`,
	KeyTaken:              `Those keys are taken; try others`,
	KeyInUse:              `%s is taken by another app; change it in Settings`,
	Retention:             `Keep history`,
	RetentionHint:         `Older items are deleted`,
	RetentionSession:      `Until I quit`,
	RetentionDays:         `%d days`,
	RetentionForever:      `Always`,
	RetentionConfirmTitle: `Stop saving history to disk?`,
	RetentionConfirmText:  `The saved history is deleted and cannot be recovered. This list stays until you quit, without its images.`,
	MaskSecrets:           `Hide likely passwords`,
	MaskSecretsHint:       `Shown on request; search still finds them`,
	SyncClipboard:         `Sync across devices`,
	SyncClipboardHint:     `Paste on your other devices`,
	LazyTransfer:          `Send large content when pasted`,
	LazyTransferHint:      `Images and files use the network only when needed`,
	StagingDir:            `Folder for received files`,
	StagingDirHint:        `Files from other devices land here`,
	AutoClean:             `Clean up received files`,
	AutoCleanHint:         `On start, those older than 24 hours`,
	ClearCache:            `Clean up`,
	ToastCacheCleared:     `Received files removed`,
	ClearHistory:          `Clear history`,
	ClearHistoryHint:      `The shelf is kept`,
	ClearAction:           `Clear`,
	ClearConfirmTitle:     `Clear all history?`,
	ClearConfirmText:      `%d items are deleted from this computer and cannot be recovered.`,
	Cancel:                `Cancel`,
	ToastCleared:          `History cleared`,
	DeviceName:            `Device name`,
	DeviceNameHint:        `What other devices see`,
	PairingPIN:            `Pairing PIN`,
	PairingPINHint:        `The same on every device; empty for none`,
	NotSet:                `Not set`,
	ListenPort:            `Port`,
	ListenPortHint:        `Allow it through your firewall`,
	ToastBadPort:          `The port must be 1 to 65535`,
	SwitchDelay:           `Edge delay`,
	SwitchDelayHint:       `Milliseconds at the edge before crossing`,
	Deadzone:              `Corner guard`,
	DeadzoneHint:          `Pixels from a corner that never cross`,
	UnifiedKeyboard:       `Keyboard follows the pointer`,
	UnifiedKeyboardHint:   `Any device's keyboard types on the screen in use`,
	ToastSaved:            `Saved`,
	Appearance:            `Appearance`,
	ThemeSystem:           `System`,
	ThemeLight:            `Light`,
	ThemeDark:             `Dark`,
	Language:              `Language`,
	LangAuto:              `System`,
	LoginStart:            `Start at login`,
	ToastLoginFail:        `Could not change it: %s`,
	CloseToTray:           `Keep running in the tray`,
	CloseToTrayHint:       `Otherwise closing the window quits Suture`,
	Version:               `Version`,
	CheckUpdate:           `Check for updates`,
	Source:                `Source code`,
	OpenRepo:              `Open GitHub`,
	DeviceID:              `Device ID`,
	Fingerprint:           `TLS fingerprint`,

	// quick window
	QuickChoose:   `Choose`,
	QuickCopy:     `Copy and close`,
	QuickLocate:   `Locate`,
	QuickClose:    `Close`,
	QuickFetching: `Downloading`,

	// tray
	TrayShow:   `Show Suture`,
	TrayQuick:  `Quick clipboard history`,
	TrayToggle: `Start or stop sharing`,
	TrayLock:   `Lock or unlock the pointer`,
	TrayQuit:   `Quit Suture`,
}

func isChineseLocale(locale string) bool {
	return strings.HasPrefix(strings.ToLower(strings.TrimSpace(locale)), "zh")
}

func (a *App) isChinese() bool {
	if a.langChoice != "" {
		return isChineseLocale(a.langChoice)
	}
	return isChineseLocale(a.systemLocale)
}

func (a *App) tr() *Messages {
	if a.isChinese() {
		return &msgZH
	}
	return &msgEN
}

func fmtMsg(format string, args ...any) string { return fmt.Sprintf(format, args...) }
