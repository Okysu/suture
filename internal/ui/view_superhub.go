package ui

import (
	"fmt"
	"path/filepath"
	"strings"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/transfer"
	"github.com/egoist/mygo/ui"
	"github.com/lobehub/lobe-mygo/pkg/action"
	"github.com/lobehub/lobe-mygo/pkg/feedback"
	"github.com/lobehub/lobe-mygo/pkg/lucide"
	"github.com/lobehub/lobe-mygo/pkg/theme"

	"github.com/okysu/suture/internal/clipboard"
	"github.com/okysu/suture/internal/engine"
)

// buildShelf is the SuperHub: things put aside, on every device at once.
func (a *App) buildShelf(c *ui.Context, tk *theme.Tokens, snap engine.Snapshot) {
	m := a.tr()
	page := ui.Column(c).Key("shelf").FillWidth().Grow(1).MinHeight(0)
	over := page.FileDragOver()
	if files := page.DroppedFiles(); len(files) > 0 {
		a.background(func() error {
			_, err := a.eng.SuperHub().AddLocalFiles(files)
			return err
		}, a.pinned)
	}
	defer a.buildTransfers(c, tk, snap)
	page.Children(func() {
		ui.Row(c).FillWidth().Shrink(0).Padding(2, 16, 12, 16).Gap(8).AlignItems(ui.Center).Children(func() {
			ui.Row(c).Grow(1).MinWidth(0).Children(func() {
				input := searchBox(c, tk, lucide.Plus(), &a.hubNote, nil, m.HubNote, nil)
				if input.Submitted() {
					if text := strings.TrimSpace(a.hubNote); text != "" {
						a.eng.SuperHub().AddLocalSnippet("text", "", "text/plain", []byte(text))
						a.hubNote = ""
					}
				}
			})
			if action.ActionIcon(c, lucide.Clipboard(), action.ActionIconProps{Variant: action.ActionIconOutlined, Title: m.HubFromClipboard}).Shrink(0).Clicked() {
				a.background(a.shelveClipboard, a.pinned)
			}
			if action.ActionIcon(c, lucide.FolderOpen(), action.ActionIconProps{Variant: action.ActionIconOutlined, Title: m.HubOpenFolder}).Shrink(0).Clicked() {
				openFolder(a.eng.Config().StagingDir)
			}
		})

		if over {
			ui.Column(c).FillWidth().Grow(1).Margin(0, 16, 16, 16).Radius(12).Background(tk.PrimaryBg).Border(2, tk.Primary).
				Center().Gap(10).Children(func() {
				ui.Icon(c, lucide.Layers()).FontSize(26).TextColor(tk.Primary)
				ui.Text(c, m.HubDropRelease).FontSize(14).FontWeight(600).TextColor(tk.PrimaryText)
			})
			return
		}
		if len(snap.HubItems) == 0 {
			empty(c, tk, lucide.Layers(), m.HubEmpty, m.HubDrop+"\n"+m.HubEmptyHint)
			return
		}
		ui.Scroll(c).FillWidth().Grow(1).MinHeight(0).Children(func() {
			ui.Column(c).FillWidth().Padding(0, 12, 12, 12).Children(func() {
				for _, it := range snap.HubItems {
					a.shelfRow(c, tk, it, fetchingOf(snap, it.Meta.ItemID))
				}
				ui.Text(c, m.HubDrop).FontSize(12).TextColor(tk.TextTertiary).Padding(12)
			})
		})
	})
}

func (a *App) pinned(err error) {
	if err != nil {
		a.queueToast(fmtMsg(a.tr().ToastFail, a.errorText(err)), feedback.ToastError)
		return
	}
	a.queueToast(a.tr().ToastPinned, feedback.ToastSuccess)
}

// shelveClipboard puts what is on the clipboard on the shelf.
func (a *App) shelveClipboard() error {
	data, err := mygo.Clipboard.Read()
	if err != nil {
		return err
	}
	for _, f := range data.Formats() {
		raw, err := data.Read(f)
		if err != nil || len(raw) == 0 {
			continue
		}
		mime := string(f)
		switch {
		case f == transfer.FileList || f == transfer.URIList:
			if paths := clipboard.URIListToPaths(raw); len(paths) > 0 {
				_, err := a.eng.SuperHub().AddLocalFiles(paths)
				return err
			}
		case strings.HasPrefix(mime, "image/"):
			a.eng.SuperHub().AddLocalSnippet("image", "", mime, raw)
			return nil
		case mime == "text/plain":
			a.eng.SuperHub().AddLocalSnippet("text", "", mime, raw)
			return nil
		}
	}
	return nil
}

func (a *App) shelfRow(c *ui.Context, tk *theme.Tokens, it clipboard.HubItem, tr *clipboard.TransferState) {
	m, id := a.tr(), it.Meta.ItemID
	row := ui.Row(c).Key(id).FillWidth().Padding(9, 10, 9, 12).Gap(14).Radius(10).AlignItems(ui.Center).Transition(colorFade)
	hover := row.Hovered()
	if hover {
		row.Background(tk.FillTertiary)
	}
	row.DragDataFrom(func() transfer.Data { return a.shelfData(it) })
	icon := lucide.Type()
	switch it.Meta.Kind {
	case "files":
		icon = lucide.File()
		if len(it.Meta.Files) > 1 {
			icon = lucide.Files()
		}
	case "image":
		icon = lucide.Image()
	}
	state := m.HubRemote
	switch {
	case it.Error != "":
		state = it.Error
	case tr != nil && tr.TotalBytes > 0:
		state = fmt.Sprintf("%s %d%%", m.HubFetching, tr.BytesDone*100/tr.TotalBytes)
	case it.Downloading:
		state = m.HubFetching
	case it.Downloaded || it.IsLocal:
		state = m.HubReady
	}
	from := m.FromHere
	if !it.IsLocal {
		from = fmtMsg(m.FromDevice, it.Meta.SourceName)
	}
	row.Children(func() {
		ui.Box(c).Size(36, 36).Radius(8).Shrink(0).Background(tk.FillSecondary).Center().Children(func() {
			ui.Icon(c, icon).FontSize(16).TextColor(tk.TextSecondary)
		})
		ui.Column(c).Grow(1).MinWidth(0).Gap(3).Children(func() {
			title := it.Meta.Title
			if it.Meta.Kind == "text" && it.Meta.Preview != "" {
				title = it.Meta.Preview
			}
			ui.Text(c, oneLine(title, 400)).FontSize(14).TextColor(tk.Text).SingleLine()
			sub := ui.Text(c, state+" · "+formatSize(it.Meta.TotalSize)+" · "+from).FontSize(12).TextColor(tk.TextSecondary).SingleLine()
			if it.Error != "" {
				sub.TextColor(tk.Error)
			}
		})
		ui.Row(c).Gap(6).Shrink(0).AlignItems(ui.Center).Children(func() {
			if len(it.LocalPaths) > 0 {
				if action.ActionIcon(c, lucide.FolderOpen(), action.ActionIconProps{Size: theme.Small, Title: m.OpenFolder}).Clicked() {
					openFolder(filepath.Dir(it.LocalPaths[0]))
				}
			}
			if !it.Downloaded && !it.Downloading && !it.IsLocal {
				if quietButton(c, tk, m.HubFetch, hover, false).Clicked() {
					a.background(func() error {
						_, err := a.eng.SuperHub().EnsureDownloaded(id)
						return err
					}, a.done(m.ToastFetched))
				}
			}
			if quietButton(c, tk, m.Copy, hover, false).Clicked() {
				a.background(func() error {
					ready, err := a.eng.SuperHub().EnsureDownloaded(id)
					if err != nil {
						return err
					}
					if bridge := a.eng.ClipboardBridge(); bridge != nil {
						return bridge.CopyHubItem(ready)
					}
					return nil
				}, a.done(m.Copied))
			}
			if action.ActionIcon(c, lucide.X(), action.ActionIconProps{Size: theme.Small, Title: m.HubRemove}).Clicked() {
				a.eng.SuperHub().Remove(id)
			}
		})
	})
}

// done reports how background work went.
func (a *App) done(success string) func(error) {
	return func(err error) {
		if canceled(err) {
			return
		}
		if err != nil {
			a.queueToast(fmtMsg(a.tr().ToastFail, a.errorText(err)), feedback.ToastError)
			return
		}
		a.queueToast(success, feedback.ToastSuccess)
	}
}

// shelfData is what dragging an item out of the window drops; content still on
// another device is downloaded as it is dropped, or when it is big, in the
// background, to be dragged again.
func (a *App) shelfData(it clipboard.HubItem) transfer.Data {
	if it.Meta.Kind == "files" && len(it.LocalPaths) > 0 {
		if d, err := transfer.FileData(it.LocalPaths...); err == nil {
			return d
		}
	}
	mime := it.Meta.MIME
	if len(it.LocalBytes) > 0 {
		return transfer.New(transfer.NewItem(transfer.Bytes(transfer.Format(mime), it.LocalBytes)))
	}
	f := transfer.Format(mime)
	if mime == string(transfer.URIList) {
		f = transfer.FileList
	}
	return transfer.New(transfer.NewItem(transfer.Lazy(f, func() ([]byte, error) {
		if it.Meta.Kind == "files" {
			fetch := a.eng.ClipboardManager().StartFetch(it.Meta.ItemID)
			go func() { _, _ = a.eng.SuperHub().EnsureDownloaded(it.Meta.ItemID) }()
			if !fetch.WaitBriefly() {
				a.queueToast(a.tr().ToastDragLater, feedback.ToastInfo)
				return nil, clipboard.ErrStillFetching
			}
			return clipboard.PathsToURIList(fetch.Paths), fetch.Err
		}
		return a.eng.ClipboardManager().FetchFormat(it.Meta.ItemID, mime)
	})))
}
