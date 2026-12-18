package ui

import (
	"context"
	"fmt"
	"runtime"
	"strings"
	"sync"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"
	"github.com/lobehub/lobe-mygo/pkg/action"
	"github.com/lobehub/lobe-mygo/pkg/display"
	"github.com/lobehub/lobe-mygo/pkg/feedback"
	"github.com/lobehub/lobe-mygo/pkg/layout"
	"github.com/lobehub/lobe-mygo/pkg/lucide"
	"github.com/lobehub/lobe-mygo/pkg/theme"

	"github.com/okysu/suture/internal/config"
	"github.com/okysu/suture/internal/engine"
	"github.com/okysu/suture/internal/updater"
	"github.com/okysu/suture/internal/version"
)

type pageID string

// headerHeight is the height of the main header row; on Linux it doubles as
// the custom title bar (the window controls are centered in it).
const headerHeight = 54

const (
	pageTopology  pageID = "topology"
	pageSuperHub  pageID = "superhub"
	pageClipboard pageID = "clipboard"
	pageSettings  pageID = "settings"
)

type screenDragState struct {
	deviceID string
	startX   float64
	startY   float64
	previewX float64
	previewY float64
	// Frozen canvas viewport during drag so moving a card never shifts scale/offset.
	minX    float64
	minY    float64
	scale   float32
	offsetX float32
	offsetY float32
	active  bool
}

// App owns the Lobe MyGo UI state and renders Suture's live engine snapshots.
type App struct {
	eng      *engine.Engine
	win      *mygo.Window
	tray     *mygo.Tray
	quitting bool

	shutdownOnce sync.Once

	activePage     pageID
	selectedDevice string
	langChoice     string // "", "zh-Hans", "en"
	systemLocale   string
	drag           screenDragState
	iconSource     ui.ImageSource

	// Form inputs owned by the UI thread
	deviceNameInput  string
	hostAddrInput    string
	portInput        string
	pinInput         string
	stagingDirInput  string
	deadzoneInput    string
	switchDelayInput string
	hubSnippetInput  string

	mu           sync.Mutex
	pendingToast string
	toastType    feedback.ToastType
	updateInfo   *updater.ReleaseInfo
	showUpdate   bool
}

// Run starts the Suture native desktop application using Lobe MyGo.
func Run(eng *engine.Engine) error {
	cfg := eng.Config()
	iconSrc, _ := ui.DecodeImage(AppIconPNG())
	app := &App{
		eng:              eng,
		activePage:       pageTopology,
		langChoice:       cfg.Language,
		systemLocale:     detectSystemLocale(),
		iconSource:       iconSrc,
		deviceNameInput:  cfg.DeviceName,
		hostAddrInput:    cfg.HostAddress,
		portInput:        fmt.Sprintf("%d", cfg.ListenPort),
		pinInput:         cfg.PairingPIN,
		stagingDirInput:  cfg.StagingDir,
		deadzoneInput:    fmt.Sprintf("%d", cfg.CornerDeadzone),
		switchDelayInput: fmt.Sprintf("%d", cfg.SwitchDelayMs),
	}
	eng.SetOnChange(app.Invalidate)

	mygo.App.WhenReady(func() {
		if cfg.DarkTheme {
			mygo.Theme.SetSource(mygo.ThemeDark)
		} else {
			mygo.Theme.SetSource(mygo.ThemeLight)
		}

		eng.AttachClipboardBridge()
		if cfg.AutoStartEngine {
			if err := eng.Start(); err != nil {
				app.queueToast(fmtMsg(app.trCurrent().ToastStartFail, err.Error()), feedback.ToastError)
			}
		}

		winOpts := mygo.WindowOptions{
			Title:     "Suture",
			Width:     1120,
			Height:    760,
			MinWidth:  860,
			MinHeight: 600,
			StateKey:  "suture.main",
			Content:   ui.View(app.buildRoot),
		}
		// Draw our own header instead of the system title bar on every
		// platform: the window controls (macOS traffic lights, Windows caption
		// buttons, GTK buttons on Linux) sit over the 54px header row.
		winOpts.TitleBarStyle = mygo.TitleBarHidden
		winOpts.TitleBarHeight = headerHeight
		if runtime.GOOS == "darwin" {
			// Center the traffic lights vertically in the header.
			winOpts.TrafficLightPosition = &mygo.Point{X: 18, Y: (headerHeight - 14) / 2}
		}
		app.win = mygo.NewWindow(winOpts)
		_ = app.win.SetIcon(AppIconPNG())

		app.initTray()
		go app.checkForUpdates(false)

		app.win.OnClose(func(e *mygo.CloseEvent) {
			if !app.quitting && app.tray != nil && app.eng.Config().MinimizeToTray {
				e.PreventDefault()
				app.win.Hide()
			}
		})
		app.win.OnClosed(func() {
			if !app.quitting {
				// Window closed without minimize-to-tray: quit the whole app.
				mygo.App.Quit()
			}
		})
	})

	// Every quit path (Dock menu "Quit", Cmd+Q, tray "Quit", logout) goes
	// through OnBeforeQuit. Mark the quit first so the window's OnClose lets
	// the close through instead of hiding it to the tray.
	mygo.App.OnBeforeQuit(func(*mygo.QuitEvent) { app.quitting = true })
	mygo.App.OnQuitCanceled(func() { app.quitting = false })
	mygo.App.OnWillQuit(func(*mygo.QuitEvent) { app.shutdown() })
	// macOS: clicking the Dock icon while the window is hidden in the tray
	// brings it back.
	mygo.App.OnActivate(func(hasVisibleWindows bool) {
		if !hasVisibleWindows && app.win != nil && !app.quitting {
			app.win.Show()
			app.win.Focus()
		}
	})

	err := mygo.App.Run()
	app.shutdown()
	return err
}

// shutdown releases input grabs, peers and the tray exactly once.
func (a *App) shutdown() {
	a.shutdownOnce.Do(func() {
		a.eng.Close()
		if a.tray != nil {
			a.tray.Destroy()
		}
	})
}

// Invalidate schedules a UI redraw from any goroutine.
func (a *App) Invalidate() {
	if a.win != nil {
		a.win.Invalidate()
	}
}

func (a *App) queueToast(msg string, kind feedback.ToastType) {
	a.mu.Lock()
	a.pendingToast = msg
	a.toastType = kind
	a.mu.Unlock()
	a.Invalidate()
}

func (a *App) flushToast(c *ui.Context) {
	a.mu.Lock()
	msg := a.pendingToast
	kind := a.toastType
	a.pendingToast = ""
	a.toastType = feedback.ToastDefault
	a.mu.Unlock()
	if msg != "" {
		feedback.ShowToast(c, feedback.ToastProps{Title: msg, Type: kind})
	}
}

func (a *App) setLanguage(tag string) {
	a.langChoice = tag
	a.eng.SetLanguage(tag)
	a.Invalidate()
}

func (a *App) checkForUpdates(manual bool) {
	if manual {
		a.queueToast(a.trCurrent().ToastCheckingUpdate, feedback.ToastInfo)
	}
	info, err := updater.CheckLatest(context.Background())
	if err != nil {
		if manual {
			a.queueToast(fmtMsg(a.trCurrent().ToastUpdateErr, err.Error()), feedback.ToastError)
		}
		return
	}
	a.mu.Lock()
	a.updateInfo = info
	if info.HasUpdate {
		a.showUpdate = true
	}
	a.mu.Unlock()
	if info.HasUpdate {
		a.queueToast(fmtMsg(a.trCurrent().ToastUpdateFound, info.TagName), feedback.ToastSuccess)
	} else if manual {
		a.queueToast(fmtMsg(a.trCurrent().ToastUpToDate, version.Version), feedback.ToastInfo)
	}
	a.Invalidate()
}

func (a *App) buildRoot(c *ui.Context) {
	sutureTheme.Apply(c)
	tk := theme.TokensOf(c)
	a.flushToast(c)
	snap := a.eng.Snapshot()

	ui.Row(c).Fill().Background(tk.BgContainer).Children(func() {
		a.buildSidebar(c, tk, snap)
		a.buildMainArea(c, tk, snap)
	})

	a.buildUpdateModal(c, tk)
	feedback.ToastHost(c, feedback.ToastHostProps{Placement: feedback.ToastTopRight})
}

func (a *App) buildUpdateModal(c *ui.Context, tk *theme.Tokens) {
	a.mu.Lock()
	info := a.updateInfo
	visible := a.showUpdate && info != nil && info.HasUpdate
	a.mu.Unlock()
	if !visible {
		return
	}
	m := a.tr(c)

	ui.Box(c).Absolute().Left(0).Top(0).Fill().Background(tk.BgMask).Center().Children(func() {
		ui.Column(c).Width(520).MaxHeight(520).Radius(12).
			Background(tk.BgElevated).Border(1, tk.Border).Padding(20).Gap(12).Children(func() {
			ui.Row(c).FillWidth().AlignItems(ui.Center).Gap(8).Children(func() {
				ui.Text(c, fmtMsg(m.UpdateModalTitle, info.TagName)).Bold().FontSize(16).TextColor(tk.Text)
				ui.Spacer(c)
				display.Tag(c, info.TagName, display.TagProps{Color: display.TagSuccess, Size: theme.Small})
			})
			ui.Text(c, fmtMsg(m.UpdateModalSubtitle, version.Version, info.TagName)).FontSize(12).TextColor(tk.TextSecondary)

			body := strings.TrimSpace(info.Body)
			if body == "" {
				body = info.Name
			}
			ui.Scroll(c).FillWidth().Height(240).Radius(8).Background(tk.BgLayout).Border(1, tk.BorderSecondary).Padding(12).Children(func() {
				ui.Text(c, body).FontSize(12).TextColor(tk.Text)
			})

			ui.Row(c).FillWidth().AlignItems(ui.Center).Gap(8).Children(func() {
				ui.Spacer(c)
				if action.Button(c, m.UpdateBtnLater, action.ButtonProps{Variant: action.Default}).Clicked() {
					a.mu.Lock()
					a.showUpdate = false
					a.mu.Unlock()
				}
				if action.Button(c, m.UpdateBtnDownload, action.ButtonProps{Variant: action.Primary}).Clicked() {
					targetURL := info.HTMLURL
					if targetURL == "" {
						targetURL = version.RepoURL + "/releases"
					}
					openURL(targetURL)
					a.mu.Lock()
					a.showUpdate = false
					a.mu.Unlock()
				}
			})
		})
	})
}

func (a *App) buildSidebar(c *ui.Context, tk *theme.Tokens, snap engine.Snapshot) {
	m := a.tr(c)

	// With a hidden title bar (Linux), window controls placed on the left
	// sit over the sidebar: keep clear of them and let that strip drag the window.
	bar := c.TitleBar()
	topPad := float32(16)
	if bar.Left > 0 {
		topPad = 0
	}

	ui.Column(c).Width(240).FillHeight().Background(tk.BgLayout).
		BorderWidth(0, 1, 0, 0).BorderColor(tk.BorderSecondary).
		Padding(topPad, 12, 12, 12).Gap(14).Children(func() {
		if bar.Left > 0 {
			ui.Row(c).FillWidth().Height(max(bar.Bottom, 8)).DragWindow()
		}

		// Brand header with Suture App Icon + live status
		layout.Block(c, layout.BlockProps{Variant: layout.BlockOutlined}).FillWidth().Padding(12).Gap(8).Children(func() {
			ui.Row(c).FillWidth().AlignItems(ui.Center).Gap(10).Children(func() {
				ui.Image(c, a.iconSource).Size(32, 32).Radius(7)
				ui.Column(c).Grow(1).Gap(2).Children(func() {
					ui.Row(c).FillWidth().AlignItems(ui.Center).Gap(6).Children(func() {
						ui.Text(c, "Suture").Bold().FontSize(15).TextColor(tk.Text)
						ui.Spacer(c)
						if snap.Running {
							display.Tag(c, m.StatusActive, display.TagProps{Color: display.TagSuccess, Size: theme.Small})
						} else {
							display.Tag(c, m.StatusStopped, display.TagProps{Size: theme.Small})
						}
					})
					ui.Text(c, fmt.Sprintf("%s · :%d", snap.DeviceName, snap.ListenPort)).FontSize(11).TextColor(tk.TextSecondary)
				})
			})
			ui.Text(c, fmtMsg(m.PeersConnected, len(snap.Peers))).FontSize(11).TextColor(tk.TextTertiary)
		})

		// Workspace navigation
		ui.Column(c).FillWidth().Gap(4).Children(func() {
			ui.Text(c, m.SectionWorkspace).FontSize(11).Bold().TextColor(tk.TextTertiary).Padding(2, 8, 4, 8)

			a.buildNavItem(c, tk, m.NavTopology, lucide.Monitor(), a.activePage == pageTopology, func() {
				a.activePage = pageTopology
			})

			hubLabel := m.NavSuperHub
			if len(snap.HubItems) > 0 {
				hubLabel = fmt.Sprintf("%s (%d)", m.NavSuperHub, len(snap.HubItems))
			}
			a.buildNavItem(c, tk, hubLabel, lucide.Layers(), a.activePage == pageSuperHub, func() {
				a.activePage = pageSuperHub
			})

			clipLabel := m.NavClipboard
			if len(snap.ClipHistory) > 0 {
				clipLabel = fmt.Sprintf("%s (%d)", m.NavClipboard, len(snap.ClipHistory))
			}
			a.buildNavItem(c, tk, clipLabel, lucide.Clipboard(), a.activePage == pageClipboard, func() {
				a.activePage = pageClipboard
			})
		})

		ui.Column(c).FillWidth().Gap(4).Children(func() {
			ui.Text(c, m.SectionSystem).FontSize(11).Bold().TextColor(tk.TextTertiary).Padding(2, 8, 4, 8)
			a.buildNavItem(c, tk, m.NavSettings, lucide.Settings(), a.activePage == pageSettings, func() {
				a.activePage = pageSettings
			})
		})

		ui.Spacer(c)

		// Start / Stop Sharing primary action
		if snap.Running {
			if action.Button(c, m.BtnStopSharing, action.ButtonProps{Variant: action.Default}).FillWidth().Clicked() {
				a.eng.Stop()
				a.queueToast(m.ToastStopped, feedback.ToastInfo)
			}
		} else {
			if action.Button(c, m.BtnStartSharing, action.ButtonProps{Variant: action.Primary}).FillWidth().Clicked() {
				if err := a.eng.Start(); err != nil {
					a.queueToast(fmtMsg(m.ToastStartFail, err.Error()), feedback.ToastError)
				} else {
					a.queueToast(m.ToastStarted, feedback.ToastSuccess)
				}
			}
		}

		// Bottom toolbar: Lock Cursor, Language Toggle (中 / EN), Dark/Light Theme
		ui.Row(c).FillWidth().AlignItems(ui.Center).Gap(6).Padding(4, 0, 0, 0).Children(func() {
			lockIcon := lucide.LockOpen()
			lockTip := m.TipLockCursor
			if snap.CursorLocked {
				lockIcon = lucide.Lock()
				lockTip = m.TipUnlockCursor
			}
			if action.ActionIcon(c, lockIcon, action.ActionIconProps{
				Variant: action.ActionIconBorderless,
				Size:    theme.Small,
				Active:  snap.CursorLocked,
				Title:   lockTip,
			}).Clicked() {
				a.eng.ToggleCursorLock()
			}

			ui.Spacer(c)

			langBtnLabel := "简体中文"
			if a.isChinese() {
				langBtnLabel = "EN"
			}
			if action.Button(c, langBtnLabel, action.ButtonProps{Variant: action.Text, Size: theme.Small}).Clicked() {
				if a.isChinese() {
					a.setLanguage("en")
				} else {
					a.setLanguage("zh-Hans")
				}
			}

			isDark := mygo.Theme.IsDark()
			themeIcon := lucide.Moon()
			themeTip := m.TipDarkTheme
			if isDark {
				themeIcon = lucide.Sun()
				themeTip = m.TipLightTheme
			}
			if action.ActionIcon(c, themeIcon, action.ActionIconProps{
				Variant: action.ActionIconBorderless,
				Size:    theme.Small,
				Title:   themeTip,
			}).Clicked() {
				next := !isDark
				if next {
					mygo.Theme.SetSource(mygo.ThemeDark)
				} else {
					mygo.Theme.SetSource(mygo.ThemeLight)
				}
				a.eng.SetDarkTheme(next)
			}
		})
	})
}

func (a *App) buildNavItem(c *ui.Context, tk *theme.Tokens, label string, icon *ui.SVG, selected bool, onClick func()) {
	bg := tk.BgLayout
	fg := tk.TextSecondary
	if selected {
		bg = tk.FillSecondary
		fg = tk.Text
	}
	row := ui.Row(c).FillWidth().Height(36).Padding(0, 10, 0, 10).Radius(8).
		Background(bg).AlignItems(ui.Center).Gap(10).Children(func() {
		display.Icon(c, icon, display.IconProps{Size: 16}).TextColor(fg)
		txt := ui.Text(c, label).FontSize(13).TextColor(fg)
		if selected {
			txt.Bold()
		}
	})
	if row.Clicked() {
		onClick()
	}
}

func (a *App) buildMainArea(c *ui.Context, tk *theme.Tokens, snap engine.Snapshot) {
	m := a.tr(c)

	title := m.TitleTopology
	switch a.activePage {
	case pageSuperHub:
		title = m.TitleSuperHub
	case pageClipboard:
		title = m.TitleClipboard
	case pageSettings:
		title = m.TitleSettings
	}

	ui.Column(c).Grow(1).FillHeight().Children(func() {
		// Clean top header bar; on Linux it is also the window's title bar
		// (drag to move, double-click to maximize, controls on the right).
		bar := c.TitleBar()
		ui.Row(c).FillWidth().Height(max(float32(headerHeight), bar.Height)).Padding(0, 24+bar.Right, 0, 24).
			BorderWidth(0, 0, 1, 0).BorderColor(tk.BorderSecondary).
			AlignItems(ui.Center).Gap(10).DragWindow().Children(func() {
			ui.Text(c, title).Bold().FontSize(16).TextColor(tk.Text)
			if snap.CursorLocked {
				display.Tag(c, m.BadgeLocked, display.TagProps{Color: display.TagWarning, Icon: lucide.Lock()})
			}
			if snap.Running {
				display.Tag(c, fmtMsg(m.BadgePeerPort, snap.ListenPort), display.TagProps{Color: display.TagInfo})
			}
			a.mu.Lock()
			upd := a.updateInfo
			a.mu.Unlock()
			if upd != nil && upd.HasUpdate {
				ui.Spacer(c)
				if action.Button(c, fmtMsg(m.UpdateBadgeNew, upd.TagName), action.ButtonProps{Variant: action.Primary, Size: theme.Small}).Clicked() {
					a.mu.Lock()
					a.showUpdate = true
					a.mu.Unlock()
				}
			}
		})

		// Scrollable content area
		ui.Scroll(c).Fill().Children(func() {
			ui.Column(c).FillWidth().Padding(20, 24, 24, 24).Gap(16).Children(func() {
				if snap.LastError != "" {
					a.buildBanner(c, tk, m, snap.LastError, true)
				}
				if snap.InputError != "" {
					a.buildBanner(c, tk, m, fmtMsg(m.NoticeInput, snap.InputError), false)
				}

				switch a.activePage {
				case pageTopology:
					a.buildTopologyView(c, tk, snap)
				case pageSuperHub:
					a.buildSuperHubView(c, tk, snap)
				case pageClipboard:
					a.buildClipboardView(c, tk, snap)
				case pageSettings:
					a.buildSettingsView(c, tk, snap)
				}
			})
		})
	})
}

func (a *App) buildBanner(c *ui.Context, tk *theme.Tokens, m *Messages, msg string, isErr bool) {
	bg := tk.WarningBg
	border := tk.WarningBorder
	tagColor := display.TagWarning
	tagLabel := m.BadgeNotice
	if isErr {
		bg = tk.ErrorBg
		border = tk.ErrorBorder
		tagColor = display.TagError
		tagLabel = m.BadgeError
	}
	ui.Row(c).FillWidth().Padding(10, 14, 10, 14).Radius(8).Background(bg).Border(1, border).AlignItems(ui.Center).Gap(8).Children(func() {
		display.Tag(c, tagLabel, display.TagProps{Color: tagColor, Size: theme.Small})
		ui.Text(c, msg).FontSize(12).TextColor(tk.Text)
	})
}

func roleDisplayName(m *Messages, role string) string {
	if strings.EqualFold(role, string(config.RoleHost)) {
		return m.RoleHostLabel
	}
	return m.RoleClientLabel
}
