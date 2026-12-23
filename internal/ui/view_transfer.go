package ui

import (
	"errors"
	"fmt"
	"io"
	"net"
	"time"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"
	"github.com/lobehub/lobe-mygo/pkg/action"
	"github.com/lobehub/lobe-mygo/pkg/feedback"
	"github.com/lobehub/lobe-mygo/pkg/lucide"
	"github.com/lobehub/lobe-mygo/pkg/theme"

	"github.com/okysu/suture/internal/clipboard"
	"github.com/okysu/suture/internal/engine"
)

const (
	pasteWidth  = 372
	pasteHeight = 128
)

// pasteTransfer is the latest transfer a paste in another app waits for.
func pasteTransfer(list []clipboard.TransferState) *clipboard.TransferState {
	for i := len(list) - 1; i >= 0; i-- {
		if list[i].Pasting {
			return &list[i]
		}
	}
	return nil
}

// initPasteWindow makes the small window that shows how a big paste gets on,
// in a corner of the screen, as the main window is likely hidden then.
func (a *App) initPasteWindow() {
	w := mygo.NewWindow(mygo.WindowOptions{
		Title: "Suture", Panel: true, Hidden: true, Frameless: true, Transparent: true,
		Width: pasteWidth, Height: pasteHeight, DisableResize: true, CornerRadius: 12,
		Content: ui.View(a.buildPaste),
	})
	w.OnClose(func(e *mygo.CloseEvent) {
		if !a.quitting {
			e.PreventDefault()
			w.Hide()
		}
	})
	a.pasteWin = w
}

// syncPasteWindow shows the window while there is something to say in it. It
// may be called from any goroutine.
func (a *App) syncPasteWindow() {
	w := a.pasteWin
	if w == nil {
		return
	}
	want := pasteTransfer(a.eng.ClipboardManager().Transfers()) != nil
	if a.pasteShown.Swap(want) == want {
		return
	}
	go mygo.RunOnMain(func() { // not waiting: the caller may hold up the main thread
		if a.quitting || a.pasteShown.Load() != want {
			return
		}
		if !want {
			w.Hide()
			return
		}
		area := mygo.Screen.DisplayNearestPoint(mygo.Screen.CursorScreenPoint()).WorkArea
		w.SetPosition(area.X+area.Width-pasteWidth-20, area.Y+area.Height-pasteHeight-20)
		w.ShowInactive()
	})
}

func (a *App) buildPaste(c *ui.Context) {
	sutureTheme.Apply(c)
	tk, m := theme.TokensOf(c), a.tr()
	c.Root().Background(ui.Transparent)
	tr := pasteTransfer(a.snapshot().Transfers)
	if tr == nil {
		return
	}
	title, icon, tint := m.PasteReceiving, lucide.Files(), tk.Primary
	switch {
	case tr.Error != "":
		title, icon, tint = m.PasteFailed, lucide.CircleAlert(), tk.Error
	case tr.PasteReady:
		title, icon, tint = m.PasteReady, lucide.Clipboard(), tk.Success
	case !tr.Active():
		title, tint = m.PasteKept, tk.Success
	}
	ui.Column(c).Fill().Radius(12).Clip().Background(tk.BgElevated).Border(1, tk.Border).Padding(14, 14, 14, 16).Gap(10).Children(func() {
		ui.Row(c).FillWidth().Gap(10).AlignItems(ui.Center).Children(func() {
			ui.Icon(c, icon).FontSize(17).TextColor(tint)
			ui.Text(c, title).FontSize(14).FontWeight(600).TextColor(tk.Text).SingleLine().Grow(1).MinWidth(0)
			label := m.TransferCancel
			if !tr.Active() {
				label = m.TransferClose
			}
			if action.ActionIcon(c, lucide.X(), action.ActionIconProps{Size: theme.Small, Title: label}).Shrink(0).Clicked() {
				a.eng.ClipboardManager().CancelTransfer(tr.ID)
			}
		})
		ui.Text(c, a.transferName(*tr)).FontSize(12.5).TextColor(tk.TextSecondary).SingleLine()
		if tr.Error != "" {
			ui.Row(c).FillWidth().Gap(10).AlignItems(ui.Center).Children(func() {
				ui.Text(c, a.transferError(*tr)).FontSize(12).TextColor(tk.Error).SingleLine().Grow(1).MinWidth(0)
				if quietButton(c, tk, m.TransferRetry, true, false).Clicked() {
					if b := a.eng.ClipboardBridge(); b != nil {
						b.RetryPaste(tr.ID)
					}
				}
			})
			return
		}
		transferBar(c, tk, *tr)
		ui.Text(c, a.transferNumbers(*tr)).FontSize(12).FontFeatures("tnum").TextColor(tk.TextTertiary).SingleLine()
	})
}

func transferBar(c *ui.Context, tk *theme.Tokens, tr clipboard.TransferState) {
	percent := float32(0)
	if tr.TotalBytes > 0 {
		percent = min(float32(float64(tr.BytesDone)/float64(tr.TotalBytes)*100), 100)
	}
	p := feedback.ProgressProps{Size: theme.Small}
	if tr.Completed {
		percent, p.Color = 100, tk.Success
	}
	feedback.Progress(c, percent, p).FillWidth()
}

func (a *App) transferName(tr clipboard.TransferState) string {
	if tr.Name == "" {
		return a.tr().FetchingItem
	}
	return oneLine(tr.Name, 200)
}

// transferNumbers says how much is done, how fast, and how long it takes yet.
func (a *App) transferNumbers(tr clipboard.TransferState) string {
	if tr.Completed {
		s := formatSize(tr.TotalBytes)
		if took := tr.EndedAt.Sub(tr.StartedAt).Seconds(); took > 0.5 {
			s += " · " + fmtMsg(a.tr().TransferAverage, formatSize(int64(float64(tr.TotalBytes)/took))+"/s")
		}
		return s
	}
	s := formatSize(tr.BytesDone) + " / " + formatSize(tr.TotalBytes)
	if tr.Speed >= 1 {
		s += " · " + formatSize(int64(tr.Speed)) + "/s"
	}
	if left := tr.Remaining(); left > 0 && time.Since(tr.StartedAt) > time.Second {
		s += " · " + fmtMsg(a.tr().TransferLeft, a.duration(left))
	}
	return s
}

func (a *App) duration(d time.Duration) string {
	m, s := a.tr(), int(d.Seconds()+0.999)
	switch {
	case s < 60:
		return fmtMsg(m.Seconds, s)
	case s < 3600:
		return fmtMsg(m.Minutes, (s+30)/60)
	}
	return fmtMsg(m.Hours, fmt.Sprintf("%.1f", float64(s)/3600))
}

// peerName finds the name of a transfer's other device.
func peerName(snap engine.Snapshot, tr clipboard.TransferState) string {
	for _, p := range snap.Peers {
		if p.DeviceID == tr.Peer {
			return p.DeviceName
		}
	}
	return tr.PeerName
}

// buildTransfers shows what is on its way from and to other devices, under
// the timeline.
func (a *App) buildTransfers(c *ui.Context, tk *theme.Tokens, snap engine.Snapshot) {
	m := a.tr()
	shown := 0
	for _, tr := range snap.Transfers {
		// What is over in a moment would only flash.
		if shown == 4 || tr.Active() && time.Since(tr.StartedAt) < 300*time.Millisecond ||
			tr.Completed && tr.EndedAt.Sub(tr.StartedAt) < time.Second {
			continue
		}
		shown++
		title := fmtMsg(m.Fetching, a.transferName(tr))
		icon := lucide.ArrowDown()
		if tr.Sending {
			title, icon = fmtMsg(m.TransferSending, a.transferName(tr), peerName(snap, tr)), lucide.ArrowUp()
		}
		ui.Row(c).Key(tr.ID).FillWidth().Height(56).Shrink(0).Padding(0, 14, 0, 20).Gap(14).AlignItems(ui.Center).
			Background(tk.BgLayout).BorderWidth(1, 0, 0, 0).BorderColor(tk.BorderSecondary).Children(func() {
			ui.Icon(c, icon).FontSize(15).TextColor(tk.TextTertiary).Shrink(0)
			ui.Column(c).Grow(1).MinWidth(0).Gap(6).Children(func() {
				ui.Row(c).FillWidth().Gap(12).AlignItems(ui.Center).Children(func() {
					ui.Text(c, title).FontSize(12.5).TextColor(tk.Text).SingleLine().Grow(1).MinWidth(0)
					if tr.Error != "" {
						ui.Text(c, a.transferError(tr)).FontSize(12).TextColor(tk.Error).SingleLine().MaxWidth(360)
					} else {
						ui.Text(c, a.transferNumbers(tr)).FontSize(12).FontFeatures("tnum").TextColor(tk.TextSecondary).SingleLine().Shrink(0)
					}
				})
				if tr.Error == "" {
					transferBar(c, tk, tr)
				}
			})
			label := m.TransferCancel
			if !tr.Active() {
				label = m.TransferClose
			}
			if action.ActionIcon(c, lucide.X(), action.ActionIconProps{Size: theme.Small, Title: label}).Shrink(0).Clicked() {
				a.eng.ClipboardManager().CancelTransfer(tr.ID)
			}
		})
	}
}

// fetchingOf finds the running download of an offer.
func fetchingOf(snap engine.Snapshot, offerID string) *clipboard.TransferState {
	for i, tr := range snap.Transfers {
		if tr.OfferID == offerID && !tr.Sending && tr.Active() {
			return &snap.Transfers[i]
		}
	}
	return nil
}

func canceled(err error) bool { return errors.Is(err, clipboard.ErrCanceled) }

func (a *App) transferError(tr clipboard.TransferState) string {
	if tr.Err == nil {
		return tr.Error
	}
	return a.errorText(tr.Err)
}

// errorText puts the errors that people can do something about in their words.
func (a *App) errorText(err error) string {
	m := a.tr()
	var netErr net.Error
	switch {
	case errors.Is(err, clipboard.ErrTooManyFiles):
		return fmtMsg(m.ErrTooManyFiles, clipboard.MaxFiles)
	case errors.Is(err, clipboard.ErrNoSpace):
		return m.ErrNoSpace
	case errors.As(err, &netErr), errors.Is(err, io.EOF), errors.Is(err, io.ErrUnexpectedEOF):
		return m.ErrConnection
	}
	return err.Error()
}
