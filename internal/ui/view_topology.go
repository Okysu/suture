package ui

import (
	"fmt"
	"math"
	"strings"

	"github.com/egoist/mygo/ui"
	"github.com/lobehub/lobe-mygo/pkg/action"
	"github.com/lobehub/lobe-mygo/pkg/display"
	"github.com/lobehub/lobe-mygo/pkg/feedback"
	"github.com/lobehub/lobe-mygo/pkg/field"
	"github.com/lobehub/lobe-mygo/pkg/layout"
	"github.com/lobehub/lobe-mygo/pkg/lucide"
	"github.com/lobehub/lobe-mygo/pkg/theme"

	"github.com/okysu/suture/internal/engine"
	"github.com/okysu/suture/internal/topology"
)

func (a *App) buildTopologyView(c *ui.Context, tk *theme.Tokens, snap engine.Snapshot) {
	m := a.tr(c)

	// 1. Symmetric Peer Info & Quick Connect Card (no Host/Client barrier!)
	layout.Block(c, layout.BlockProps{Variant: layout.BlockOutlined}).FillWidth().Padding(16).Gap(12).Children(func() {
		ui.Row(c).FillWidth().AlignItems(ui.Center).Gap(10).Children(func() {
			ui.Text(c, m.CardThisDevice).Bold().FontSize(14).TextColor(tk.Text)
			display.Tag(c, snap.DeviceName, display.TagProps{Color: display.TagInfo})
			if len(snap.LocalIPs) > 0 {
				ui.Text(c, fmtMsg(m.LabelIP, strings.Join(snap.LocalIPs, ", "))).FontSize(12).TextColor(tk.TextSecondary)
			}
		})

		ui.Row(c).FillWidth().AlignItems(ui.Center).Gap(10).Children(func() {
			field.Input(c, &a.hostAddrInput, field.InputProps{
				Prefix:      lucide.Wifi(),
				Placeholder: m.PlaceholderHostAddr,
			}).Grow(1)
			if action.Button(c, m.BtnConnect, action.ButtonProps{Variant: action.Primary}).Clicked() {
				addr := strings.TrimSpace(a.hostAddrInput)
				if addr != "" && !strings.Contains(addr, ":") {
					addr = fmt.Sprintf("%s:%d", addr, snap.ListenPort)
					a.hostAddrInput = addr
				}
				if addr != "" {
					a.eng.ConnectToHost(addr)
					a.queueToast(fmtMsg(m.ToastConnecting, addr), feedback.ToastInfo)
				}
			}
		})

		ui.Row(c).FillWidth().AlignItems(ui.Center).Gap(8).Children(func() {
			ui.Text(c, m.LabelTLSFingerprint).FontSize(11).TextColor(tk.TextTertiary)
			ui.Text(c, snap.Fingerprint).FontSize(11).TextColor(tk.TextTertiary)
		})
	})

	// 2. Interactive 2D Virtual Screen Arrangement Canvas
	layout.Block(c, layout.BlockProps{Variant: layout.BlockOutlined}).FillWidth().Padding(16).Gap(12).Children(func() {
		ui.Column(c).FillWidth().Gap(4).Children(func() {
			ui.Text(c, m.CardScreenArrange).Bold().FontSize(14).TextColor(tk.Text)
			ui.Text(c, m.HintScreenArrange).FontSize(12).TextColor(tk.TextSecondary)
		})

		a.buildTopologyCanvas(c, tk, m, snap)

		var selected *topology.Screen
		for i := range snap.Screens {
			if snap.Screens[i].DeviceID == a.selectedDevice && !snap.Screens[i].IsLocal {
				selected = &snap.Screens[i]
				break
			}
		}
		if selected == nil {
			for i := range snap.Screens {
				if !snap.Screens[i].IsLocal {
					selected = &snap.Screens[i]
					a.selectedDevice = selected.DeviceID
					break
				}
			}
		}

		if selected != nil {
			ui.Row(c).FillWidth().AlignItems(ui.Center).Gap(8).Children(func() {
				ui.Text(c, fmtMsg(m.LabelPositionDevice, selected.DeviceName, snap.DeviceName)).FontSize(12).Bold().TextColor(tk.Text)
				ui.Spacer(c)
				if action.Button(c, m.BtnLeft, action.ButtonProps{Variant: action.Filled, Size: theme.Small}).Clicked() {
					a.eng.PlaceScreenRelative(selected.DeviceID, snap.DeviceID, topology.EdgeLeft)
				}
				if action.Button(c, m.BtnRight, action.ButtonProps{Variant: action.Filled, Size: theme.Small}).Clicked() {
					a.eng.PlaceScreenRelative(selected.DeviceID, snap.DeviceID, topology.EdgeRight)
				}
				if action.Button(c, m.BtnTop, action.ButtonProps{Variant: action.Filled, Size: theme.Small}).Clicked() {
					a.eng.PlaceScreenRelative(selected.DeviceID, snap.DeviceID, topology.EdgeTop)
				}
				if action.Button(c, m.BtnBottom, action.ButtonProps{Variant: action.Filled, Size: theme.Small}).Clicked() {
					a.eng.PlaceScreenRelative(selected.DeviceID, snap.DeviceID, topology.EdgeBottom)
				}
			})
		} else {
			ui.Text(c, m.EmptyRemoteDevices).FontSize(12).TextColor(tk.TextSecondary)
		}
	})

	// 3. Connected Peers List
	connectedIDs := make(map[string]bool, len(snap.Peers))
	for _, cp := range snap.Peers {
		connectedIDs[cp.DeviceID] = true
	}
	if len(snap.Peers) > 0 {
		layout.Block(c, layout.BlockProps{Variant: layout.BlockOutlined}).FillWidth().Padding(16).Gap(10).Children(func() {
			ui.Row(c).FillWidth().AlignItems(ui.Center).Gap(8).Children(func() {
				ui.Text(c, m.CardConnectedPeers).Bold().FontSize(14).TextColor(tk.Text)
				ui.Spacer(c)
				display.Tag(c, fmt.Sprintf("%d", len(snap.Peers)), display.TagProps{Color: display.TagSuccess, Size: theme.Small})
			})
			for _, peer := range snap.Peers {
				p := peer
				ui.Row(c).Key("peer-"+p.DeviceID).FillWidth().Padding(10, 12, 10, 12).Radius(8).
					Background(tk.BgLayout).Border(1, tk.BorderSecondary).AlignItems(ui.Center).Gap(10).Children(func() {
					ui.Text(c, p.DeviceName).Bold().FontSize(13).TextColor(tk.Text)
					display.Tag(c, strings.ToUpper(p.OS), display.TagProps{Size: theme.Small})
					ui.Text(c, fmt.Sprintf("%dx%d · %s", p.Width, p.Height, p.RemoteAddr)).FontSize(12).TextColor(tk.TextSecondary)
					ui.Spacer(c)
					if action.Button(c, m.BtnDisconnect, action.ButtonProps{Variant: action.Default, Size: theme.Small}).Clicked() {
						a.eng.DisconnectPeer(p.DeviceID)
					}
				})
			}
		})
	}

	// 4. Paired Devices (Office / Home multi-location auto-connect)
	if len(snap.KnownPeers) > 0 {
		layout.Block(c, layout.BlockProps{Variant: layout.BlockOutlined}).FillWidth().Padding(16).Gap(10).Children(func() {
			ui.Column(c).FillWidth().Gap(3).Children(func() {
				ui.Row(c).FillWidth().AlignItems(ui.Center).Gap(8).Children(func() {
					ui.Text(c, m.CardKnownPeers).Bold().FontSize(14).TextColor(tk.Text)
					ui.Spacer(c)
					display.Tag(c, fmt.Sprintf("%d", len(snap.KnownPeers)), display.TagProps{Size: theme.Small})
				})
				ui.Text(c, m.HintKnownPeers).FontSize(11).TextColor(tk.TextSecondary)
			})
			for _, kp := range snap.KnownPeers {
				k := kp
				ui.Row(c).Key("known-"+k.DeviceID).FillWidth().Padding(10, 12, 10, 12).Radius(8).
					Background(tk.BgLayout).Border(1, tk.BorderSecondary).AlignItems(ui.Center).Gap(10).Children(func() {
					ui.Text(c, k.DeviceName).Bold().FontSize(13).TextColor(tk.Text)
					display.Tag(c, strings.ToUpper(k.OS), display.TagProps{Size: theme.Small})
					if connectedIDs[k.DeviceID] {
						display.Tag(c, m.BadgeOnline, display.TagProps{Color: display.TagSuccess, Size: theme.Small})
					} else {
						display.Tag(c, m.BadgeOffline, display.TagProps{Size: theme.Small})
					}
					if k.AutoConnect {
						display.Tag(c, m.BadgeAutoConnect, display.TagProps{Color: display.TagInfo, Size: theme.Small})
					}
					ui.Spacer(c)
					if action.Button(c, m.BtnForgetPeer, action.ButtonProps{Variant: action.Default, Size: theme.Small}).Clicked() {
						a.eng.ForgetPeer(k.DeviceID)
					}
				})
			}
		})
	}

	// 5. LAN Auto-Discovered Peers (with active multi-NIC Scan button!)
	layout.Block(c, layout.BlockProps{Variant: layout.BlockOutlined}).FillWidth().Padding(16).Gap(10).Children(func() {
		ui.Row(c).FillWidth().AlignItems(ui.Center).Gap(8).Children(func() {
			ui.Text(c, m.CardLANDiscovery).Bold().FontSize(14).TextColor(tk.Text)
			ui.Spacer(c)
			display.Tag(c, fmtMsg(m.BadgeFoundCount, len(snap.Discovered)), display.TagProps{Size: theme.Small})
			if action.Button(c, m.BtnScanLAN, action.ButtonProps{Variant: action.Filled, Size: theme.Small}).Clicked() {
				a.eng.TriggerDiscovery()
			}
		})

		if len(snap.Discovered) == 0 {
			ui.Text(c, m.HintLANListening).FontSize(12).TextColor(tk.TextSecondary)
		} else {
			connectedIDs := make(map[string]bool, len(snap.Peers))
			for _, cp := range snap.Peers {
				connectedIDs[cp.DeviceID] = true
			}
			for _, peer := range snap.Discovered {
				p := peer
				ui.Row(c).Key(p.DeviceID).FillWidth().Padding(10, 12, 10, 12).Radius(8).
					Background(tk.BgLayout).Border(1, tk.BorderSecondary).AlignItems(ui.Center).Gap(10).Children(func() {
					ui.Text(c, p.DeviceName).Bold().FontSize(13).TextColor(tk.Text)
					display.Tag(c, strings.ToUpper(p.OS), display.TagProps{Size: theme.Small})
					ui.Text(c, fmt.Sprintf("%s:%d", p.Address, p.Port)).FontSize(12).TextColor(tk.TextSecondary)
					ui.Spacer(c)
					if connectedIDs[p.DeviceID] {
						display.Tag(c, m.BadgeConnected, display.TagProps{Color: display.TagSuccess, Size: theme.Small})
					} else {
						if action.Button(c, m.BtnConnectAsClient, action.ButtonProps{Variant: action.Primary, Size: theme.Small}).Clicked() {
							addr := fmt.Sprintf("%s:%d", p.Address, p.Port)
							a.hostAddrInput = addr
							a.eng.ConnectToHost(addr)
							a.queueToast(fmtMsg(m.ToastConnecting, p.DeviceName), feedback.ToastInfo)
						}
					}
				})
			}
		}
	})
}

func (a *App) buildTopologyCanvas(c *ui.Context, tk *theme.Tokens, m *Messages, snap engine.Snapshot) {
	winW, _ := c.Size()
	canvasW := max(float32(420), winW-240-48-36)
	const canvasH float32 = 240

	// Show local + currently online screens on the canvas so Office & Home desktops
	// don't clutter each other when carrying a laptop between locations.
	var visibleScreens []topology.Screen
	for _, s := range snap.Screens {
		if s.IsLocal || s.Online {
			visibleScreens = append(visibleScreens, s)
		}
	}

	var minX, minY float64
	var scale, offsetX, offsetY float32

	if a.drag.active && a.drag.scale > 0 {
		// Keep canvas camera completely frozen while dragging for zero jitter!
		minX = a.drag.minX
		minY = a.drag.minY
		scale = a.drag.scale
		offsetX = a.drag.offsetX
		offsetY = a.drag.offsetY
	} else {
		minX, minY = math.MaxFloat64, math.MaxFloat64
		maxX, maxY := -math.MaxFloat64, -math.MaxFloat64
		for _, s := range visibleScreens {
			if s.X < minX {
				minX = s.X
			}
			if s.Y < minY {
				minY = s.Y
			}
			if s.X+float64(s.Width) > maxX {
				maxX = s.X + float64(s.Width)
			}
			if s.Y+float64(s.Height) > maxY {
				maxY = s.Y + float64(s.Height)
			}
		}
		if len(visibleScreens) == 0 {
			minX, minY, maxX, maxY = 0, 0, 1920, 1080
		}

		// Add generous virtual margin so user has room to drag screens to any side freely.
		worldW := math.Max(1920*2.4, (maxX-minX)*1.25)
		worldH := math.Max(1080*1.8, (maxY-minY)*1.25)
		pad := float32(24)
		scaleX := (canvasW - pad*2) / float32(worldW)
		scaleY := (canvasH - pad*2) / float32(worldH)
		scale = scaleX
		if scaleY < scale {
			scale = scaleY
		}
		if scale > 0.11 {
			scale = 0.11
		}
		if scale < 0.03 {
			scale = 0.03
		}

		contentW := float32(maxX-minX) * scale
		contentH := float32(maxY-minY) * scale
		offsetX = (canvasW - contentW) / 2
		offsetY = (canvasH - contentH) / 2
	}

	ui.Box(c).FillWidth().Height(canvasH).Radius(10).Background(tk.BgLayout).Border(1, tk.BorderSecondary).Children(func() {
		for _, s := range visibleScreens {
			sc := s
			drawX, drawY := sc.X, sc.Y
			if a.drag.active && a.drag.deviceID == sc.DeviceID {
				drawX = a.drag.previewX
				drawY = a.drag.previewY
			}
			sx := offsetX + float32(drawX-minX)*scale
			sy := offsetY + float32(drawY-minY)*scale
			sw := max(float32(112), float32(sc.Width)*scale)
			sh := max(float32(72), float32(sc.Height)*scale)

			borderColor := tk.Border
			borderWidth := float32(1.5)
			if a.drag.active && a.drag.deviceID == sc.DeviceID {
				borderColor = tk.Primary
				borderWidth = 2.5
			} else if sc.DeviceID == snap.ActiveScreenID {
				borderColor = tk.Primary
				borderWidth = 2.5
			} else if sc.DeviceID == a.selectedDevice {
				borderColor = tk.Text
				borderWidth = 2
			}

			card := ui.Column(c).Key(sc.DeviceID).
				Absolute().Left(sx).Top(sy).Width(sw).Height(sh).
				Radius(8).Background(tk.BgContainer).Border(borderWidth, borderColor).
				Padding(8).Justify(ui.Center).AlignItems(ui.Center).Gap(4).
				Children(func() {
					ui.Text(c, sc.DeviceName).Bold().FontSize(12).TextColor(tk.Text)
					ui.Text(c, fmt.Sprintf("%dx%d · %s", sc.Width, sc.Height, strings.ToUpper(sc.OS))).
						FontSize(10).TextColor(tk.TextSecondary)
					if sc.IsLocal {
						display.Tag(c, m.BadgeThisPC, display.TagProps{Color: display.TagInfo, Size: theme.Small})
					} else if sc.Online {
						display.Tag(c, m.BadgeOnline, display.TagProps{Color: display.TagSuccess, Size: theme.Small})
					} else {
						display.Tag(c, m.BadgeOffline, display.TagProps{Size: theme.Small})
					}
				})

			if card.Clicked() && !sc.IsLocal {
				a.selectedDevice = sc.DeviceID
			}

			if !sc.IsLocal {
				dx, dy, dragging := card.Dragged()
				if dragging {
					if !a.drag.active || a.drag.deviceID != sc.DeviceID {
						a.drag = screenDragState{
							deviceID: sc.DeviceID,
							startX:   sc.X,
							startY:   sc.Y,
							previewX: sc.X,
							previewY: sc.Y,
							minX:     minX,
							minY:     minY,
							scale:    scale,
							offsetX:  offsetX,
							offsetY:  offsetY,
							active:   true,
						}
						a.selectedDevice = sc.DeviceID
					}
					// MyGo's Dragged() reports per-frame pointer delta since last frame:
					// accumulate into previewX/previewY for 1:1 smooth tracking!
					if dx != 0 || dy != 0 {
						a.drag.previewX += float64(dx / a.drag.scale)
						a.drag.previewY += float64(dy / a.drag.scale)
					}
				} else if a.drag.active && a.drag.deviceID == sc.DeviceID {
					finalX := a.drag.previewX
					finalY := a.drag.previewY
					a.drag.active = false
					a.eng.MoveScreen(sc.DeviceID, finalX, finalY, true)
				}
			}
		}
	})
}
