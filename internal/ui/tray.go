package ui

import "github.com/egoist/mygo"

// initTray creates the system tray icon, which keeps Suture running and in
// reach while its window is closed.
func (a *App) initTray() {
	m := a.tr()
	item := func(id, label string, click func()) *mygo.MenuItem {
		return &mygo.MenuItem{ID: id, Label: label, Click: func(*mygo.MenuItem, *mygo.Window) { click() }}
	}
	menu := mygo.NewMenu([]*mygo.MenuItem{
		item("show", m.TrayShow, a.showMain),
		item("quick", m.TrayQuick, a.toggleQuick),
		mygo.Separator(),
		item("toggle", m.TrayToggle, func() {
			if a.eng.Snapshot().Running {
				a.eng.Stop()
			} else {
				a.startSharing()
			}
		}),
		item("lock", m.TrayLock, a.eng.ToggleCursorLock),
		mygo.Separator(),
		item("quit", m.TrayQuit, func() {
			// OnBeforeQuit marks the quit; OnWillQuit releases resources.
			a.quitting = true
			mygo.App.Quit()
		}),
	})
	tray, err := mygo.NewTray(mygo.TrayOptions{ID: "suture.tray", Icon: TrayIconPNG(), ToolTip: "Suture", Menu: menu})
	if err != nil {
		return
	}
	tray.OnClick(a.showMain)
	a.tray = tray
}
