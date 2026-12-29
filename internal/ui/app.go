package ui

import (
	"runtime"
	"sync"
	"sync/atomic"
	"time"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"
	"github.com/lobehub/lobe-mygo/pkg/action"
	"github.com/lobehub/lobe-mygo/pkg/feedback"
	"github.com/lobehub/lobe-mygo/pkg/lucide"
	"github.com/lobehub/lobe-mygo/pkg/theme"

	"github.com/okysu/suture/internal/config"
	"github.com/okysu/suture/internal/engine"
	"github.com/okysu/suture/internal/input"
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

	pasteWin   *mygo.Window
	pasteShown atomic.Bool

	hubNote string

	// snapshot reads the engine's state; tests set their own.
	snapshot func() engine.Snapshot
	// inline runs background work at once, for tests.
	inline bool

	mu           sync.Mutex
	pendingToast string
	toastType    feedback.ToastType
	update       updateState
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
		quick:        quickState{list: newList()},
		settings:     settingsState{drafts: map[string]*draft{}},
	}
}

// Run starts the desktop application and returns when it quits.
func Run(eng *engine.Engine) error {
	app := newApp(eng)
	eng.SetOnChange(func() {
		app.Invalidate()
		app.syncPasteWindow()
	})

	eng.SetOnRefused(func(err error) {
		// What was copied elsewhere is not in the window, which is likely
		// hidden.
		mygo.RunOnMain(func() {
			_ = mygo.NewNotification(mygo.NotificationOptions{ID: "refused", Title: app.tr().NotCopied, Body: app.errorText(err)}).Show()
		})
	})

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
		app.initPasteWindow()
		if err := app.registerOpenShortcut(cfg.OpenShortcut); err != nil {
			app.queueToast(fmtMsg(app.tr().KeyInUse, shortcutLabel(cfg.OpenShortcut)), feedback.ToastWarning)
		}
		go app.watchUpdates()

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
	if w := a.pasteWin; w != nil {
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

		a.buildUpdateButton(c)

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
	banner := func(key, msg string, bg, border, fg ui.Color, actions func()) {
		ui.Row(c).Key(key).Margin(12, 16, 0, 16).Padding(9, 12).Gap(10).Radius(8).AlignItems(ui.Center).
			Background(bg).Border(1, border).Children(func() {
			ui.Icon(c, lucide.CircleAlert()).FontSize(15).TextColor(fg)
			ui.Text(c, msg).FontSize(13).TextColor(tk.Text).Grow(1).MinWidth(0)
			if actions != nil {
				actions()
			}
		})
	}
	if snap.LastError != "" {
		banner("error", snap.LastError, tk.ErrorBg, tk.ErrorBorder, tk.Error, nil)
	}
	m := a.tr()
	switch {
	case snap.InputAccess != "":
		msg, pane := m.InputAccessibility, "Privacy_Accessibility"
		if snap.InputAccess == input.PermInputMonitoring {
			msg, pane = m.InputMonitoring, "Privacy_ListenEvent"
		}
		banner("input", msg, tk.WarningBg, tk.WarningBorder, tk.Warning, func() {
			if quietButton(c, tk, m.OpenSettings, true, false).Clicked() {
				openURL("x-apple.systempreferences:com.apple.preference.security?" + pane)
			}
			if quietButton(c, tk, m.UpdateRestart, true, true).Clicked() {
				mygo.App.Relaunch()
			}
		})
	case snap.InputError != "":
		banner("input", fmtMsg(m.InputError, snap.InputError), tk.WarningBg, tk.WarningBorder, tk.Warning, nil)
	}
}
