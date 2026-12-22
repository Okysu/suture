package ui

import (
	"fmt"
	"strings"
	"time"

	"github.com/egoist/mygo/ui"
	"github.com/lobehub/lobe-mygo/pkg/lucide"
	"github.com/lobehub/lobe-mygo/pkg/motion"
	"github.com/lobehub/lobe-mygo/pkg/theme"
)

var colorFade = ui.ElementTransition{Duration: 140 * time.Millisecond, Ease: motion.EaseOut, Colors: true}

// iconButton is a bordered icon with a label, for going back.
func iconButton(c *ui.Context, tk *theme.Tokens, icon *ui.SVG, label string) ui.Element {
	b := ui.ButtonBase(c)
	bg := tk.BgElevated
	if b.Hovered() {
		bg = tk.FillTertiary
	}
	return b.Height(32).Padding(0, 12, 0, 10).Radius(8).Background(bg).Border(1, tk.Border).Shrink(0).
		Cursor(ui.CursorPointer).Transition(colorFade).Children(func() {
		ui.Row(c).Gap(6).AlignItems(ui.Center).Children(func() {
			ui.Icon(c, icon).FontSize(14).TextColor(tk.TextSecondary)
			ui.Text(c, label).FontSize(13).TextColor(tk.Text).SingleLine()
		})
	})
}

// quietButton is a small text button that gains a surface under the pointer,
// or when its row asks for attention.
func quietButton(c *ui.Context, tk *theme.Tokens, label string, raised, primary bool) ui.Element {
	b := ui.ButtonBase(c)
	bg, border, fg := ui.Transparent, ui.Transparent, tk.TextSecondary
	if raised {
		bg, border, fg = tk.BgElevated, tk.Border, tk.Text
	}
	if b.Hovered() {
		bg, border, fg = tk.FillTertiary, tk.Border, tk.Text
	}
	if primary {
		bg, border, fg = tk.Primary, tk.Primary, tk.TextLightSolid
		if b.Hovered() {
			bg, border = tk.PrimaryHover, tk.PrimaryHover
		}
	}
	return b.Height(28).MinWidth(52).Padding(0, 11).Radius(7).Background(bg).Border(1, border).Shrink(0).
		Cursor(ui.CursorPointer).Transition(colorFade).Center().Children(func() {
		ui.Text(c, label).FontSize(12.5).TextColor(fg).SingleLine()
	})
}

// tab is one of the filters over the timeline, or a settings category.
func tab(c *ui.Context, tk *theme.Tokens, label string, icon *ui.SVG, active bool) ui.Element {
	b := ui.ButtonBase(c)
	bg, fg, weight := ui.Transparent, tk.TextSecondary, 450
	switch {
	case active:
		bg, fg, weight = tk.Fill, tk.Text, 550
	case b.Hovered():
		bg, fg = tk.FillTertiary, tk.Text
	}
	return b.Height(30).Padding(0, 12).Radius(8).Background(bg).Justify(ui.Start).Cursor(ui.CursorPointer).Transition(colorFade).
		Children(func() {
			ui.Row(c).Gap(9).AlignItems(ui.Center).Children(func() {
				if icon != nil {
					ui.Icon(c, icon).FontSize(15).TextColor(fg)
				}
				ui.Text(c, label).FontSize(13).FontWeight(weight).TextColor(fg).SingleLine()
			})
		})
}

// empty fills a list that has nothing to show.
func empty(c *ui.Context, tk *theme.Tokens, icon *ui.SVG, title, hint string) {
	ui.Column(c).Key("empty").FillWidth().Grow(1).Center().Gap(6).Padding(48, 24).Children(func() {
		ui.Box(c).Size(52, 52).Radius(16).Background(tk.FillTertiary).Center().Margin(0, 0, 8, 0).Children(func() {
			ui.Icon(c, icon).FontSize(22).TextColor(tk.TextTertiary)
		})
		ui.Text(c, title).FontSize(15).FontWeight(600).TextColor(tk.Text)
		if hint != "" {
			ui.Text(c, hint).FontSize(13).TextColor(tk.TextSecondary).TextAlign(ui.Center).MaxWidth(420)
		}
	})
}

// card groups rows on a raised surface.
func card(c *ui.Context, tk *theme.Tokens, rows func()) ui.Element {
	return ui.Column(c).FillWidth().Radius(12).Background(tk.BgElevated).Border(1, tk.BorderSecondary).Clip().Children(rows)
}

func deviceIcon(os string) *ui.SVG {
	if strings.EqualFold(os, "darwin") {
		return lucide.Laptop()
	}
	return lucide.Monitor()
}

func osName(os string) string {
	switch strings.ToLower(os) {
	case "darwin":
		return "macOS"
	case "windows":
		return "Windows"
	case "linux":
		return "Linux"
	}
	return os
}

func formatSize(n int64) string {
	switch {
	case n >= 1<<30:
		return fmt.Sprintf("%.1f GB", float64(n)/(1<<30))
	case n >= 1<<20:
		return fmt.Sprintf("%.1f MB", float64(n)/(1<<20))
	case n >= 1<<10:
		return fmt.Sprintf("%.0f KB", float64(n)/(1<<10))
	}
	return fmt.Sprintf("%d B", n)
}

func (a *App) dayLabel(t, now time.Time) string {
	day := func(t time.Time) time.Time {
		y, mo, d := t.Date()
		return time.Date(y, mo, d, 12, 0, 0, 0, time.UTC)
	}
	switch int(day(now).Sub(day(t)).Hours() / 24) {
	case 0:
		return a.tr().Today
	case 1:
		return a.tr().Yesterday
	}
	if a.isChinese() {
		s := fmt.Sprintf("%d月%d日 周%s", t.Month(), t.Day(), []string{"日", "一", "二", "三", "四", "五", "六"}[t.Weekday()])
		if t.Year() != now.Year() {
			s = fmt.Sprintf("%d年", t.Year()) + s
		}
		return s
	}
	if t.Year() != now.Year() {
		return t.Format("Mon, Jan 2, 2006")
	}
	return t.Format("Mon, Jan 2")
}
