package ui

import (
	"github.com/egoist/mygo"
)

// initTray creates the native OS system tray icon and context menu so Suture
// can run persistently in the background on Windows and Linux.
func (a *App) initTray() {
	m := a.trCurrent()
	menu := mygo.NewMenu([]*mygo.MenuItem{
		{
			ID:    "show",
			Label: m.TrayShowWindow,
			Click: func(_ *mygo.MenuItem, _ *mygo.Window) {
				if a.win != nil {
					a.win.Show()
					a.win.Focus()
				}
			},
		},
		{
			ID:    "toggle",
			Label: m.TrayToggleSharing,
			Click: func(_ *mygo.MenuItem, _ *mygo.Window) {
				if a.eng.Snapshot().Running {
					a.eng.Stop()
				} else {
					_ = a.eng.Start()
				}
			},
		},
		{
			ID:    "lock",
			Label: m.TrayToggleLock,
			Click: func(_ *mygo.MenuItem, _ *mygo.Window) {
				a.eng.ToggleCursorLock()
			},
		},
		mygo.Separator(),
		{
			ID:    "quit",
			Label: m.TrayQuit,
			Click: func(_ *mygo.MenuItem, _ *mygo.Window) {
				a.quitting = true
				a.eng.Close()
				if a.tray != nil {
					a.tray.Destroy()
				}
				mygo.App.Quit()
			},
		},
	})

	tray, err := mygo.NewTray(mygo.TrayOptions{
		ID:      "suture.tray",
		Icon:    TrayIconPNG(),
		ToolTip: "Suture",
		Menu:    menu,
	})
	if err != nil {
		return
	}
	tray.OnClick(func() {
		if a.win != nil {
			a.win.Show()
			a.win.Focus()
		}
	})
	a.tray = tray
}
