package ui

import (
	"fmt"
	"strings"

	"github.com/egoist/mygo/ui"
	"github.com/lobehub/lobe-mygo/pkg/action"
	"github.com/lobehub/lobe-mygo/pkg/display"
	"github.com/lobehub/lobe-mygo/pkg/feedback"
	"github.com/lobehub/lobe-mygo/pkg/layout"
	"github.com/lobehub/lobe-mygo/pkg/theme"

	"github.com/okysu/suture/internal/engine"
)

func (a *App) buildClipboardView(c *ui.Context, tk *theme.Tokens, snap engine.Snapshot) {
	m := a.tr(c)

	// 1. Lazy Transfer Overview Card
	layout.Block(c, layout.BlockProps{Variant: layout.BlockOutlined}).FillWidth().Padding(16).Gap(8).Children(func() {
		ui.Row(c).FillWidth().AlignItems(ui.Center).Gap(8).Children(func() {
			ui.Text(c, m.ClipEngineTitle).Bold().FontSize(14).TextColor(tk.Text)
			ui.Spacer(c)
			display.Tag(c, m.ClipBadgeZeroCopy, display.TagProps{Color: display.TagSuccess, Size: theme.Small})
		})
		ui.Text(c, m.ClipEngineDesc).FontSize(12).TextColor(tk.TextSecondary)
	})

	// 2. Active / Recent Streaming Transfers
	if len(snap.Transfers) > 0 {
		layout.Block(c, layout.BlockProps{Variant: layout.BlockOutlined}).FillWidth().Padding(16).Gap(10).Children(func() {
			ui.Text(c, m.ClipSectionTransfers).Bold().FontSize(14).TextColor(tk.Text)
			for _, tr := range snap.Transfers {
				cur := tr
				pct := float32(0)
				if cur.TotalBytes > 0 {
					pct = float32(cur.BytesDone) / float32(cur.TotalBytes) * 100
				} else if cur.Completed {
					pct = 100
				}
				label := cur.Format
				if cur.FileName != "" {
					label = cur.FileName
				}
				ui.Column(c).Key(cur.RequestID).FillWidth().Gap(4).Children(func() {
					ui.Row(c).FillWidth().AlignItems(ui.Center).Gap(8).Children(func() {
						ui.Text(c, label).Bold().FontSize(12).TextColor(tk.Text)
						ui.Spacer(c)
						if cur.Error != "" {
							display.Tag(c, cur.Error, display.TagProps{Color: display.TagError, Size: theme.Small})
						} else if cur.Completed {
							display.Tag(c, m.ClipBadgeCompleted, display.TagProps{Color: display.TagSuccess, Size: theme.Small})
						} else {
							ui.Text(c, fmt.Sprintf("%d / %d B", cur.BytesDone, cur.TotalBytes)).FontSize(11).TextColor(tk.TextSecondary)
						}
					})
					feedback.Progress(c, pct, feedback.ProgressProps{}).FillWidth()
				})
			}
		})
	}

	// 3. Shared Clipboard History
	ui.Column(c).FillWidth().Gap(10).Children(func() {
		ui.Row(c).FillWidth().AlignItems(ui.Center).Gap(8).Children(func() {
			ui.Text(c, m.ClipSectionHistory).Bold().FontSize(14).TextColor(tk.Text)
			ui.Spacer(c)
			display.Tag(c, fmtMsg(m.ClipBadgeItemCount, len(snap.ClipHistory)), display.TagProps{Size: theme.Small})
		})

		if len(snap.ClipHistory) == 0 {
			layout.Block(c, layout.BlockProps{Variant: layout.BlockOutlined}).FillWidth().Padding(28).AlignItems(ui.Center).Gap(6).Children(func() {
				ui.Text(c, m.ClipEmptyTitle).Bold().FontSize(14).TextColor(tk.Text)
				ui.Text(c, m.ClipEmptySubtitle).FontSize(12).TextColor(tk.TextSecondary)
			})
			return
		}

		for _, entry := range snap.ClipHistory {
			e := entry
			ui.Row(c).Key(e.Offer.OfferID).FillWidth().Padding(14).Radius(10).
				Background(tk.BgContainer).Border(1, tk.BorderSecondary).AlignItems(ui.Center).Gap(12).Children(func() {
				ui.Column(c).Grow(1).Gap(4).Children(func() {
					ui.Row(c).AlignItems(ui.Center).Gap(8).Children(func() {
						preview := e.Offer.PreviewText
						if preview == "" {
							preview = strings.Join(e.Offer.Formats, ", ")
						}
						ui.Text(c, preview).Bold().FontSize(13).TextColor(tk.Text)
						display.Tag(c, e.Offer.SourceName, display.TagProps{Color: display.TagInfo, Size: theme.Small})
						if e.Fetched {
							display.Tag(c, m.ClipBadgeCached, display.TagProps{Color: display.TagSuccess, Size: theme.Small})
						} else {
							display.Tag(c, m.ClipBadgeLazyOffer, display.TagProps{Color: display.TagWarning, Size: theme.Small})
						}
					})
					ui.Text(c, fmt.Sprintf("MIME: %s · %d B", strings.Join(e.Offer.Formats, ", "), e.Offer.TotalSize)).
						FontSize(11).TextColor(tk.TextTertiary)
				})

				ui.Row(c).AlignItems(ui.Center).Gap(6).Children(func() {
					if action.Button(c, m.ClipBtnApply, action.ButtonProps{Variant: action.Filled, Size: theme.Small}).Clicked() {
						offer := e.Offer
						go func() {
							if bridge := a.eng.ClipboardBridge(); bridge != nil {
								if err := bridge.ApplyRemoteOffer(offer); err != nil {
									a.queueToast(fmtMsg(a.trCurrent().ClipToastApplyFail, err.Error()), feedback.ToastError)
								} else {
									a.queueToast(a.trCurrent().ClipToastApplied, feedback.ToastSuccess)
								}
							}
						}()
					}
					if len(e.Offer.Formats) > 0 {
						if action.Button(c, m.ClipBtnPinHub, action.ButtonProps{Variant: action.Default, Size: theme.Small}).Clicked() {
							ent := e
							go func() {
								fmtName := ent.Offer.Formats[0]
								if fmtName == "text/uri-list" {
									paths, err := a.eng.ClipboardManager().FetchFiles(ent.Offer.OfferID)
									if err == nil && len(paths) > 0 {
										_, _ = a.eng.SuperHub().AddLocalFiles(paths)
										a.queueToast(a.trCurrent().ClipToastPinnedHub, feedback.ToastSuccess)
									}
									return
								}
								data, err := a.eng.ClipboardManager().FetchFormat(ent.Offer.OfferID, fmtName)
								if err == nil {
									kind := "text"
									if strings.HasPrefix(fmtName, "image/") {
										kind = "image"
									}
									a.eng.SuperHub().AddLocalSnippet(kind, ent.Offer.PreviewText, fmtName, data)
									a.queueToast(a.trCurrent().ClipToastPinnedHub, feedback.ToastSuccess)
								}
							}()
						}
					}
				})
			})
		}
	})
}
