package ui

import (
	"strings"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/transfer"
	"github.com/egoist/mygo/ui"
	"github.com/lobehub/lobe-mygo/pkg/action"
	"github.com/lobehub/lobe-mygo/pkg/display"
	"github.com/lobehub/lobe-mygo/pkg/feedback"
	"github.com/lobehub/lobe-mygo/pkg/field"
	"github.com/lobehub/lobe-mygo/pkg/layout"
	"github.com/lobehub/lobe-mygo/pkg/lucide"
	"github.com/lobehub/lobe-mygo/pkg/theme"

	"github.com/okysu/suture/internal/clipboard"
	"github.com/okysu/suture/internal/engine"
)

func (a *App) buildSuperHubView(c *ui.Context, tk *theme.Tokens, snap engine.Snapshot) {
	m := a.tr(c)

	// 1. Native OS Drag-and-Drop Zone
	dropZone := ui.Column(c).FillWidth().Padding(24).Radius(12).
		Background(tk.BgLayout).Border(1.5, tk.Border).
		AlignItems(ui.Center).Justify(ui.Center).Gap(8)

	isHover := dropZone.FileDragOver()
	if isHover {
		dropZone.Border(2, tk.Primary)
	}

	dropZone.Children(func() {
		ui.Text(c, m.HubDropTitle).Bold().FontSize(15).TextColor(tk.Text)
		ui.Text(c, m.HubDropSubtitle).FontSize(12).TextColor(tk.TextSecondary)
		if isHover {
			display.Tag(c, m.HubDropRelease, display.TagProps{Color: display.TagInfo})
		}
	})

	if dropped := dropZone.DroppedFiles(); len(dropped) > 0 {
		if _, err := a.eng.SuperHub().AddLocalFiles(dropped); err != nil {
			a.queueToast(fmtMsg(m.HubToastAddFail, err.Error()), feedback.ToastError)
		} else {
			a.queueToast(fmtMsg(m.HubToastPinnedFiles, len(dropped)), feedback.ToastSuccess)
		}
	}

	// 2. Quick Actions & Text Snippet Pinner
	layout.Block(c, layout.BlockProps{Variant: layout.BlockOutlined}).FillWidth().Padding(12).Children(func() {
		ui.Row(c).FillWidth().AlignItems(ui.Center).Gap(10).Children(func() {
			field.Input(c, &a.hubSnippetInput, field.InputProps{
				Prefix:      lucide.Plus(),
				Placeholder: m.HubPlaceholderNote,
			}).Grow(1)
			if action.Button(c, m.HubBtnPinText, action.ButtonProps{Variant: action.Primary}).Clicked() {
				txt := strings.TrimSpace(a.hubSnippetInput)
				if txt != "" {
					a.eng.SuperHub().AddLocalSnippet("text", "", "text/plain", []byte(txt))
					a.hubSnippetInput = ""
					a.queueToast(m.HubToastPinnedText, feedback.ToastSuccess)
				}
			}
			if action.Button(c, m.HubBtnPinClipboard, action.ButtonProps{Variant: action.Filled}).Clicked() {
				go a.captureClipboardIntoSuperHub()
			}
			if action.Button(c, m.HubBtnOpenFolder, action.ButtonProps{Variant: action.Default}).Clicked() {
				openFolder(a.eng.Config().StagingDir)
			}
		})
	})

	// 3. SuperHub Items List
	ui.Column(c).FillWidth().Gap(10).Children(func() {
		ui.Row(c).FillWidth().AlignItems(ui.Center).Gap(8).Children(func() {
			ui.Text(c, m.HubSectionItems).Bold().FontSize(14).TextColor(tk.Text)
			ui.Spacer(c)
			ui.Text(c, m.HubHintDragOut).FontSize(12).TextColor(tk.TextSecondary)
		})

		if len(snap.HubItems) == 0 {
			layout.Block(c, layout.BlockProps{Variant: layout.BlockOutlined}).FillWidth().Padding(28).AlignItems(ui.Center).Gap(6).Children(func() {
				ui.Text(c, m.HubEmptyTitle).Bold().FontSize(14).TextColor(tk.Text)
				ui.Text(c, m.HubEmptySubtitle).FontSize(12).TextColor(tk.TextSecondary)
			})
			return
		}

		for _, item := range snap.HubItems {
			it := item
			a.buildSuperHubCard(c, tk, m, it)
		}
	})
}

func (a *App) captureClipboardIntoSuperHub() {
	m := a.trCurrent()
	data, err := mygo.Clipboard.Read()
	if err != nil {
		return
	}
	for _, f := range data.Formats() {
		raw, err := data.Read(f)
		if err != nil || len(raw) == 0 {
			continue
		}
		if f == transfer.FileList || f == transfer.URIList {
			paths := clipboard.URIListToPaths(raw)
			if len(paths) > 0 {
				_, _ = a.eng.SuperHub().AddLocalFiles(paths)
				a.queueToast(fmtMsg(m.HubToastPinnedFiles, len(paths)), feedback.ToastSuccess)
				return
			}
		}
		mime := string(f)
		if strings.HasPrefix(mime, "image/") {
			a.eng.SuperHub().AddLocalSnippet("image", "", mime, raw)
			a.queueToast(m.ClipToastPinnedHub, feedback.ToastSuccess)
			return
		}
		if mime == "text/plain" {
			a.eng.SuperHub().AddLocalSnippet("text", "", mime, raw)
			a.queueToast(m.HubToastPinnedText, feedback.ToastSuccess)
			return
		}
	}
}

func (a *App) buildSuperHubCard(c *ui.Context, tk *theme.Tokens, m *Messages, it clipboard.HubItem) {
	card := ui.Row(c).Key(it.Meta.ItemID).FillWidth().Padding(14).Radius(10).
		Background(tk.BgContainer).Border(1, tk.BorderSecondary).AlignItems(ui.Center).Gap(12)

	card.DragDataFrom(func() transfer.Data {
		if it.Meta.Kind == "files" && len(it.LocalPaths) > 0 {
			if d, err := transfer.FileData(it.LocalPaths...); err == nil {
				return d
			}
		}
		if len(it.LocalBytes) > 0 {
			return transfer.New(transfer.NewItem(
				transfer.Bytes(transfer.Format(it.Meta.MIME), it.LocalBytes),
			))
		}
		itemID := it.Meta.ItemID
		mime := it.Meta.MIME
		f := transfer.Format(mime)
		if mime == string(transfer.URIList) {
			f = transfer.FileList
		}
		return transfer.New(transfer.NewItem(
			transfer.Lazy(f, func() ([]byte, error) {
				return a.eng.ClipboardManager().FetchFormat(itemID, mime)
			}),
		))
	})

	card.Children(func() {
		ui.Column(c).Grow(1).Gap(4).Children(func() {
			ui.Row(c).AlignItems(ui.Center).Gap(8).Children(func() {
				ui.Text(c, it.Meta.Title).Bold().FontSize(13).TextColor(tk.Text)
				display.Tag(c, strings.ToUpper(it.Meta.Kind), display.TagProps{Size: theme.Small})
				display.Tag(c, it.Meta.SourceName, display.TagProps{Color: display.TagInfo, Size: theme.Small})
				if it.Downloaded {
					display.Tag(c, m.HubBadgeReady, display.TagProps{Color: display.TagSuccess, Size: theme.Small})
				} else if it.Downloading {
					display.Tag(c, m.HubBadgeFetching, display.TagProps{Color: display.TagWarning, Size: theme.Small})
				} else {
					display.Tag(c, m.HubBadgeLazy, display.TagProps{Size: theme.Small})
				}
			})
			ui.Text(c, it.Meta.Preview).FontSize(12).TextColor(tk.TextSecondary)
			if len(it.LocalPaths) > 0 {
				ui.Text(c, fmtMsg(m.HubLabelLocalPath, it.LocalPaths[0])).FontSize(11).TextColor(tk.TextTertiary)
			}
			if it.Error != "" {
				ui.Text(c, fmtMsg(m.HubLabelError, it.Error)).FontSize(11).TextColor(tk.ErrorText)
			}
		})

		ui.Row(c).AlignItems(ui.Center).Gap(6).Children(func() {
			if !it.Downloaded && !it.Downloading {
				if action.Button(c, m.HubBtnFetch, action.ButtonProps{Variant: action.Filled, Size: theme.Small}).Clicked() {
					itemID := it.Meta.ItemID
					go func() {
						if _, err := a.eng.SuperHub().EnsureDownloaded(itemID); err != nil {
							a.queueToast(fmtMsg(a.trCurrent().HubToastFetchFail, err.Error()), feedback.ToastError)
						} else {
							a.queueToast(a.trCurrent().HubToastFetched, feedback.ToastSuccess)
						}
					}()
				}
			}

			if action.Button(c, m.HubBtnCopy, action.ButtonProps{Variant: action.Primary, Size: theme.Small}).Clicked() {
				cur := it
				go func() {
					if !cur.Downloaded {
						fetched, err := a.eng.SuperHub().EnsureDownloaded(cur.Meta.ItemID)
						if err != nil {
							a.queueToast(fmtMsg(a.trCurrent().HubToastFetchFail, err.Error()), feedback.ToastError)
							return
						}
						cur = *fetched
					}
					if bridge := a.eng.ClipboardBridge(); bridge != nil {
						if err := bridge.CopyHubItem(&cur); err != nil {
							a.queueToast(fmtMsg(a.trCurrent().HubToastCopyFail, err.Error()), feedback.ToastError)
						} else {
							a.queueToast(a.trCurrent().HubToastCopied, feedback.ToastSuccess)
						}
					}
				}()
			}

			if action.ActionIcon(c, lucide.Trash(), action.ActionIconProps{
				Variant: action.ActionIconBorderless,
				Size:    theme.Small,
				Danger:  true,
				Title:   m.HubTipRemove,
			}).Clicked() {
				a.eng.SuperHub().Remove(it.Meta.ItemID)
			}
		})
	})
}
