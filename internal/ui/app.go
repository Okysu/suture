package ui

import (
	"context"
	"runtime"
	"strings"
	"sync"
	"time"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"
	"github.com/lobehub/lobe-mygo/pkg/action"
	"github.com/lobehub/lobe-mygo/pkg/feedback"
	"github.com/lobehub/lobe-mygo/pkg/lucide"
	"github.com/lobehub/lobe-mygo/pkg/theme"

	"github.com/okysu/suture/internal/config"
	"github.com/okysu/suture/internal/engine"
	"github.com/okysu/suture/internal/updater"
	"github.com/okysu/suture/internal/version"
)

// headerHeight is the height of the header row, which is also the window's
// title bar: the system's window controls are centered in it.
const headerHeight = 56

type pageID int

const (
	pageHistory pageID = iota // the clipboard timeline: the app's main body
	pageDevices
	pageSettings
)

// App owns the state of the interface. Except for what mu guards, it is used
// on the UI thread only.
type App struct {
	eng      *engine.Engine
	win      *mygo.Window
	tray     *mygo.Tray
	quitting bool

	shutdownOnce sync.Once

	page         pageID
	langChoice   string // "", "zh-Hans", "en"
	systemLocale string
	iconSource   ui.ImageSource

	timeline timelineState
	quick    quickState
	devices  devicesState
	settings settingsState
	keys     shortcutState
	hubNote  string

	// snapshot reads the engine's state; tests set their own.
	snapshot func() engine.Snapshot
	// inline runs background work at once, for tests.
	inline bool

	mu           sync.Mutex
	pendingToast string
	toastType    feedback.ToastType
	updateInfo   *updater.ReleaseInfo
	showUpdate   bool
}

func newApp(eng *engine.Engine) *App {
	cfg := eng.Config()
	icon, _ := ui.DecodeImage(AppIconPNG())
	return &App{
		eng:          eng,
		snapshot:     eng.Snapshot,
		langChoice:   cfg.Language,
		systemLocale: detectSystemLocale(),
		iconSource:   icon,
		timeline:     newTimelineState(),
		settings:     settingsState{drafts: map[string]*draft{}},
	}
}

// Run starts the desktop application and returns when it quits.
func Run(eng *engine.Engine) error {
	app := newApp(eng)
	eng.SetOnChange(app.Invalidate)

	mygo.App.WhenReady(func() {
		cfg := eng.Config()
		applyTheme(themeChoice(cfg))

		eng.AttachClipboardBridge()
		if cfg.AutoStartEngine {
			if err := eng.Start(); err != nil {
				app.queueToast(fmtMsg(app.tr().ToastStartFail, err.Error()), feedback.ToastError)
			}
		}
		// The credential store may ask the user to unlock it: don't hold up
		// the window. Copies made meanwhile are merged.
		go func() { _ = eng.OpenHistory() }()
		go func() {
			for range time.Tick(time.Hour) {
				eng.History().Prune()
			}
		}()

		winOpts := mygo.WindowOptions{
			Title:          "Suture",
			Width:          1120,
			Height:         760,
			MinWidth:       860,
			MinHeight:      600,
			StateKey:       "suture.main",
			Content:        ui.View(app.buildRoot),
			TitleBarStyle:  mygo.TitleBarHidden,
			TitleBarHeight: headerHeight,
		}
		if runtime.GOOS == "darwin" {
			// Center the traffic lights vertically in the header.
			winOpts.TrafficLightPosition = &mygo.Point{X: 18, Y: (headerHeight - 14) / 2}
		}
		app.win = mygo.NewWindow(winOpts)
		_ = app.win.SetIcon(AppIconPNG())

		app.initTray()
		app.initQuickWindow()
		if err := app.registerOpenShortcut(cfg.OpenShortcut); err != nil {
			app.queueToast(fmtMsg(app.tr().KeyInUse, shortcutLabel(cfg.OpenShortcut)), feedback.ToastWarning)
		}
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
		if !hasVisibleWindows && !app.quitting {
			app.showMain()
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

func (a *App) showMain() {
	if a.win != nil {
		a.win.Show()
		a.win.Focus()
	}
}

// Invalidate schedules a redraw from any goroutine.
func (a *App) Invalidate() {
	if a.win != nil {
		a.win.Invalidate()
	}
	if w := a.quick.win; w != nil {
		w.Invalidate()
	}
}

// background runs work off the UI thread, then done on it.
func (a *App) background(work func() error, done func(err error)) {
	if a.inline {
		done(work())
		return
	}
	go func() {
		err := work()
		mygo.RunOnMain(func() {
			done(err)
			a.Invalidate()
		})
	}()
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
	msg, kind := a.pendingToast, a.toastType
	a.pendingToast, a.toastType = "", feedback.ToastDefault
	a.mu.Unlock()
	if msg != "" {
		feedback.ShowToast(c, feedback.ToastProps{Title: msg, Type: kind})
	}
}

func (a *App) checkForUpdates(manual bool) {
	info, err := updater.CheckLatest(context.Background())
	if err != nil {
		if manual {
			a.queueToast(fmtMsg(a.tr().ToastUpdateErr, err.Error()), feedback.ToastError)
		}
		return
	}
	a.mu.Lock()
	a.updateInfo = info
	a.showUpdate = info.HasUpdate && manual
	a.mu.Unlock()
	if !info.HasUpdate && manual {
		a.queueToast(fmtMsg(a.tr().ToastUpToDate, version.Version), feedback.ToastSuccess)
	}
	a.Invalidate()
}

// themeChoice returns "system", "light" or "dark".
func themeChoice(cfg *config.Config) string {
	switch {
	case cfg.Theme != "":
		return cfg.Theme
	case cfg.DarkTheme: // set before following the system was an option
		return "dark"
	}
	return "light"
}

func applyTheme(choice string) {
	switch choice {
	case "dark":
		mygo.Theme.SetSource(mygo.ThemeDark)
	case "light":
		mygo.Theme.SetSource(mygo.ThemeLight)
	default:
		mygo.Theme.SetSource(mygo.ThemeSystem)
	}
}

func (a *App) buildRoot(c *ui.Context) {
	sutureTheme.Apply(c)
	tk := theme.TokensOf(c)
	a.flushToast(c)
	snap := a.snapshot()
	cfg := a.eng.Config()

	ui.Column(c).Fill().Background(tk.BgContainer).Children(func() {
		switch a.page {
		case pageDevices:
			a.subHeader(c, tk, a.tr().Devices)
			a.buildDevicesPage(c, tk, snap)
		case pageSettings:
			a.subHeader(c, tk, a.tr().Settings)
			a.buildSettingsPage(c, tk, snap, cfg)
		default:
			a.mainHeader(c, tk, snap, cfg)
			ui.Row(c).FillWidth().Grow(1).MinHeight(0).Children(func() {
				ui.Column(c).Grow(1).MinWidth(0).FillHeight().Children(func() {
					a.buildBanners(c, tk, snap)
					a.buildTimeline(c, tk, snap, cfg)
				})
				if cfg.DevicePanelOpen {
					a.buildDevicePanel(c, tk, snap)
				}
			})
		}
	})

	a.buildUpdateModal(c, tk)
	feedback.ToastHost(c, feedback.ToastHostProps{Placement: feedback.ToastTopRight})
}

// header is the bar on top of every page; it drags the window and keeps clear
// of the system's window controls.
func header(c *ui.Context, tk *theme.Tokens, content func()) {
	bar := c.TitleBar()
	ui.Row(c).FillWidth().Height(max(headerHeight, bar.Height)).Shrink(0).
		Padding(0, bar.Right+16, 0, max(bar.Left+8, 20)).Gap(12).AlignItems(ui.Center).
		Background(tk.BgLayout).BorderWidth(0, 0, 1, 0).BorderColor(tk.BorderSecondary).
		DragWindow().Children(content)
}

func (a *App) mainHeader(c *ui.Context, tk *theme.Tokens, snap engine.Snapshot, cfg *config.Config) {
	m := a.tr()
	header(c, tk, func() {
		ui.Row(c).Gap(8).AlignItems(ui.Center).Shrink(0).Children(func() {
			ui.Image(c, a.iconSource).Size(22, 22).Radius(5)
			ui.Text(c, "Suture").FontSize(15).FontWeight(650).TextColor(tk.Text)
		})
		ui.Row(c).Grow(1).MinWidth(0).Padding(0, 8).Children(func() {
			a.buildSearchBox(c, tk)
		})

		a.mu.Lock()
		upd := a.updateInfo
		a.mu.Unlock()
		if upd != nil && upd.HasUpdate {
			if action.Button(c, fmtMsg(m.UpdateNew, upd.TagName), action.ButtonProps{Variant: action.Link, Size: theme.Small}).Shrink(0).Clicked() {
				a.mu.Lock()
				a.showUpdate = true
				a.mu.Unlock()
			}
		}

		label, dot := m.DevicesStopped, tk.TextTertiary
		if snap.Running {
			label = m.DevicesNone
			if n := len(snap.Peers); n > 0 {
				label, dot = fmtMsg(m.DevicesConnected, n), tk.Success
			}
		}
		if devicePill(c, tk, label, dot, cfg.DevicePanelOpen, snap.CursorLocked).Clicked() {
			a.eng.SetUIPrefs(func(cfg *config.Config) { cfg.DevicePanelOpen = !cfg.DevicePanelOpen })
		}
		if action.ActionIcon(c, lucide.Settings(), action.ActionIconProps{Title: m.Settings}).Shrink(0).Clicked() {
			a.page = pageSettings
		}
	})
}

// devicePill says how many devices are connected, and opens their panel.
func devicePill(c *ui.Context, tk *theme.Tokens, label string, dot ui.Color, open, locked bool) ui.Element {
	b := ui.ButtonBase(c)
	bg, border := tk.BgElevated, tk.Border
	switch {
	case open:
		bg, border = tk.Fill, tk.Fill
	case b.Hovered():
		bg = tk.FillTertiary
	}
	b.Height(32).Padding(0, 12).Radius(16).Background(bg).Border(1, border).Shrink(0).
		Cursor(ui.CursorPointer).Transition(colorFade).Children(func() {
		ui.Row(c).Gap(8).AlignItems(ui.Center).Children(func() {
			if locked {
				ui.Icon(c, lucide.Lock()).FontSize(12).TextColor(tk.Primary)
			} else {
				ui.Box(c).Size(7, 7).Radius(4).Background(dot)
			}
			ui.Text(c, label).FontSize(13).TextColor(tk.Text).SingleLine()
		})
	})
	return b
}

func (a *App) subHeader(c *ui.Context, tk *theme.Tokens, title string) {
	back := func() {
		a.cancelRecording()
		a.page = pageHistory
	}
	if a.keys.recording == "" {
		c.OnWindowShortcut(0, ui.KeyEscape, back)
	}
	header(c, tk, func() {
		if iconButton(c, tk, lucide.ArrowLeft(), a.tr().Back).Clicked() {
			back()
		}
		ui.Text(c, title).FontSize(15).FontWeight(650).TextColor(tk.Text)
	})
}

func (a *App) buildBanners(c *ui.Context, tk *theme.Tokens, snap engine.Snapshot) {
	banner := func(key, msg string, bg, border, fg ui.Color) {
		ui.Row(c).Key(key).Margin(12, 16, 0, 16).Padding(9, 12).Gap(10).Radius(8).AlignItems(ui.Center).
			Background(bg).Border(1, border).Children(func() {
			ui.Icon(c, lucide.CircleAlert()).FontSize(15).TextColor(fg)
			ui.Text(c, msg).FontSize(13).TextColor(tk.Text).Grow(1).MinWidth(0)
		})
	}
	if snap.LastError != "" {
		banner("error", snap.LastError, tk.ErrorBg, tk.ErrorBorder, tk.Error)
	}
	if snap.InputError != "" {
		banner("input", fmtMsg(a.tr().InputError, snap.InputError), tk.WarningBg, tk.WarningBorder, tk.Warning)
	}
}

func (a *App) buildUpdateModal(c *ui.Context, tk *theme.Tokens) {
	a.mu.Lock()
	info, open := a.updateInfo, a.showUpdate
	a.mu.Unlock()
	if info == nil {
		return
	}
	m := a.tr()
	ok := feedback.Modal(c, &open, feedback.ModalProps{
		Title: fmtMsg(m.UpdateTitle, info.TagName), OkText: m.UpdateDownload, CancelText: m.UpdateLater,
	}, func() {
		ui.Column(c).FillWidth().Gap(12).Children(func() {
			ui.Text(c, fmtMsg(m.UpdateSubtitle, version.Version)).FontSize(13).TextColor(tk.TextSecondary)
			body := strings.TrimSpace(info.Body)
			if body == "" {
				body = info.Name
			}
			ui.Scroll(c).FillWidth().Height(260).Radius(8).Background(tk.BgLayout).Padding(14).Children(func() {
				ui.Text(c, body).FontSize(13).LineHeight(1.6).TextColor(tk.Text)
			})
		})
	})
	if ok {
		open = false
		target := info.HTMLURL
		if target == "" {
			target = version.RepoURL + "/releases"
		}
		openURL(target)
	}
	a.mu.Lock()
	a.showUpdate = open
	a.mu.Unlock()
}
