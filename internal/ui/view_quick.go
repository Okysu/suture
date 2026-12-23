package ui

import (
	"time"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"
	"github.com/lobehub/lobe-mygo/pkg/display"
	"github.com/lobehub/lobe-mygo/pkg/lucide"
	"github.com/lobehub/lobe-mygo/pkg/theme"

	"github.com/okysu/suture/internal/history"
)

// quickState is the small window the global shortcut opens: search, choose,
// Enter copies.
type quickState struct {
	win    *mygo.Window
	query  string
	input  ui.Handle
	chosen string
	list   ui.ListState
	set    rowSet
	status string // a copy in progress, or why it failed
	failed bool

	fetching string // the entry being copied
}

func (a *App) initQuickWindow() {
	w := mygo.NewWindow(mygo.WindowOptions{
		Title: "Suture", Panel: true, Hidden: true, Frameless: true, Transparent: true,
		Width: 720, Height: 520, DisableResize: true, CornerRadius: 14,
		Content: ui.View(a.buildQuick),
	})
	w.OnClose(func(e *mygo.CloseEvent) {
		if !a.quitting {
			e.PreventDefault()
			w.Hide()
		}
	})
	w.OnBlur(w.Hide)
	a.quick.win = w
}

// toggleQuick opens the small window on the screen the pointer is on, or
// closes it.
func (a *App) toggleQuick() {
	w := a.quick.win
	if w == nil {
		return
	}
	if w.IsVisible() {
		w.Hide()
		return
	}
	a.resetQuick()
	d := mygo.Screen.DisplayNearestPoint(mygo.Screen.CursorScreenPoint())
	width, height := w.Size()
	w.SetPosition(d.WorkArea.X+(d.WorkArea.Width-width)/2, d.WorkArea.Y+(d.WorkArea.Height-height)/3)
	a.quick.input.Focus()
	w.Show()
	w.Focus()
}

func (a *App) resetQuick() {
	q := &a.quick
	q.query, q.chosen, q.status, q.failed = "", "", "", false
	q.list, q.set = ui.ListState{}, rowSet{}
}

func (a *App) hideQuick() {
	if a.quick.win != nil {
		a.quick.win.Hide()
	}
}

// chooseQuick copies an entry and closes the window, which stays open to say
// so when that fails.
func (a *App) chooseQuick(id string) {
	q, e := &a.quick, a.eng.History().Get(id)
	if e == nil {
		return
	}
	q.status, q.failed, q.fetching = a.tr().QuickFetching, false, id
	a.background(func() error { return a.eng.CopyFromHistory(id) }, func(err error) {
		if canceled(err) {
			q.status = ""
			return
		}
		if err != nil {
			q.status, q.failed = a.entryError(e, err), true
			return
		}
		q.status = ""
		a.hideQuick()
	})
}

func (a *App) buildQuick(c *ui.Context) {
	sutureTheme.Apply(c)
	tk, m, q, cfg := theme.TokensOf(c), a.tr(), &a.quick, a.eng.Config()
	c.Root().Background(ui.Transparent)

	q.set.fill(a, q.query, filterAll, false)
	if q.set.index(q.chosen) < 0 {
		q.chosen, _ = q.set.step("", 1)
	}
	move := func(delta int) {
		id, row := q.set.step(q.chosen, delta)
		q.chosen = id
		q.list.ScrollIntoView(row)
	}
	c.OnWindowShortcut(0, ui.KeyDown, func() { move(1) })
	c.OnWindowShortcut(0, ui.KeyUp, func() { move(-1) })
	c.OnWindowShortcut(0, ui.KeyEscape, a.hideQuick)
	if mods, key, ok := display.HotkeyBinding(cfg.LocateShortcut, display.HotkeyAuto); ok {
		c.OnWindowShortcut(mods, key, func() {
			if q.chosen != "" {
				a.timeline.query = q.query
				a.locate(q.chosen)
				a.hideQuick()
				a.showMain()
			}
		})
	}

	ui.Column(c).Fill().Radius(14).Clip().Background(tk.BgElevated).Border(1, tk.Border).Children(func() {
		ui.Row(c).FillWidth().Height(64).Shrink(0).Padding(0, 20).Gap(14).AlignItems(ui.Center).
			BorderWidth(0, 0, 1, 0).BorderColor(tk.BorderSecondary).DragWindow().Children(func() {
			ui.Icon(c, lucide.Search()).FontSize(20).TextColor(tk.TextTertiary)
			input := ui.TextInputBase(c, &q.query).Bind(&q.input).Grow(1).FocusRing(false).FontSize(19).TextColor(tk.Text).
				Placeholder(m.Search).PlaceholderColor(tk.TextTertiary).Label(m.Search)
			if input.Changed() {
				q.list, q.chosen, q.status = ui.ListState{}, "", ""
			}
			if input.Submitted() && q.chosen != "" {
				a.chooseQuick(q.chosen)
			}
		})

		if len(q.set.rows) == 0 {
			if q.query != "" {
				empty(c, tk, lucide.Search(), m.NoMatch, m.NoMatchHint)
			} else {
				empty(c, tk, lucide.Clipboard(), m.EmptyTitle, m.EmptyHint)
			}
		} else {
			q.set.bind(&q.list)
			terms := history.Terms(q.query)
			ui.List(c, &q.list, len(q.set.rows), func(i int) {
				if i < len(q.set.rows) {
					a.quickRow(c, tk, q.set.rows[i].entry, terms, cfg.MaskSecrets)
				}
			}).FillWidth().Grow(1).MinHeight(0).Padding(8)
		}

		ui.Row(c).FillWidth().Height(42).Shrink(0).Padding(0, 20).Gap(18).AlignItems(ui.Center).
			Background(tk.BgLayout).BorderWidth(1, 0, 0, 0).BorderColor(tk.BorderSecondary).Children(func() {
			if q.status != "" {
				fg := tk.TextSecondary
				if q.failed {
					fg = tk.Error
				}
				ui.Text(c, q.status).FontSize(12).TextColor(fg).SingleLine().Shrink(0)
				if tr := fetchingOf(a.snapshot(), q.fetching); tr != nil && !q.failed {
					ui.Box(c).Grow(1).MinWidth(0).Children(func() { transferBar(c, tk, *tr) })
					ui.Text(c, a.transferNumbers(*tr)).FontSize(12).FontFeatures("tnum").TextColor(tk.TextTertiary).SingleLine().Shrink(0)
				}
				return
			}
			hint := func(keys, label string) {
				ui.Row(c).Gap(6).AlignItems(ui.Center).Children(func() {
					display.Hotkey(c, keys, display.HotkeyProps{Size: theme.Small})
					ui.Text(c, label).FontSize(12).TextColor(tk.TextSecondary)
				})
			}
			hint("up+down", m.QuickChoose)
			hint("enter", m.QuickCopy)
			hint(cfg.LocateShortcut, m.QuickLocate)
			hint("esc", m.QuickClose)
		})
	})
}

func (a *App) quickRow(c *ui.Context, tk *theme.Tokens, e *history.Entry, terms []string, mask bool) {
	q := &a.quick
	row := ui.Row(c).FillWidth().Height(48).Padding(0, 14, 0, 10).Gap(12).Radius(9).AlignItems(ui.Center).
		Cursor(ui.CursorPointer)
	switch {
	case q.chosen == e.ID:
		row.Background(tk.PrimaryBg)
	case row.Hovered():
		row.Background(tk.FillTertiary)
	}
	row.Children(func() {
		a.entryMark(c, tk, e, 30)
		title := a.entryTitle(e)
		switch {
		case e.Secret && mask:
			ui.Text(c, "••••••••••").FontSize(14).TextColor(tk.TextSecondary).SingleLine().Grow(1).MinWidth(0)
		case len(terms) > 0:
			ui.RichText(c, highlight(excerpt(e, title, terms), terms, tk)...).FontSize(14).TextColor(tk.Text).SingleLine().Grow(1).MinWidth(0)
		default:
			ui.Text(c, title).FontSize(14).TextColor(tk.Text).SingleLine().Grow(1).MinWidth(0)
		}
		when, now := time.UnixMilli(e.Time), time.Now()
		at := when.Format("15:04")
		if d := a.dayLabel(when, now); d != a.tr().Today {
			at = d + " " + at
		}
		from := a.tr().ThisDevice
		if !e.Local {
			from = e.SourceName
		}
		ui.Text(c, from+" · "+at).FontSize(12).FontFeatures("tnum").TextColor(tk.TextSecondary).SingleLine().Shrink(0)
	})
	if row.Clicked() {
		q.chosen = e.ID
		a.chooseQuick(e.ID)
	}
}
