package ui

import (
	"fmt"
	"math"
	"strings"

	"github.com/egoist/mygo/ui"
	"github.com/lobehub/lobe-mygo/pkg/action"
	"github.com/lobehub/lobe-mygo/pkg/feedback"
	"github.com/lobehub/lobe-mygo/pkg/field"
	"github.com/lobehub/lobe-mygo/pkg/lucide"
	"github.com/lobehub/lobe-mygo/pkg/theme"

	"github.com/okysu/suture/internal/config"
	"github.com/okysu/suture/internal/engine"
	"github.com/okysu/suture/internal/topology"
)

type devicesState struct {
	selected string
	address  string
	drag     screenDrag
}

// screenDrag is a screen being dragged. The view it is drawn in stays as it
// was when the drag began, so that moving a screen never moves the others.
type screenDrag struct {
	deviceID string
	x, y     float64
	view     screenView
}

// screenView maps the desk's pixels to a canvas.
type screenView struct {
	minX, minY float64
	scale      float32
	offX, offY float32
}

// fitScreens centers the screens in a canvas, with margin times their extent
// around them.
func fitScreens(screens []topology.Screen, width, height, maxScale float32, margin float64) screenView {
	v := screenView{minX: math.MaxFloat64, minY: math.MaxFloat64}
	maxX, maxY := -math.MaxFloat64, -math.MaxFloat64
	for _, s := range screens {
		v.minX, v.minY = min(v.minX, s.X), min(v.minY, s.Y)
		maxX, maxY = max(maxX, s.X+float64(s.Width)), max(maxY, s.Y+float64(s.Height))
	}
	if len(screens) == 0 {
		return screenView{scale: maxScale}
	}
	w, h := maxX-v.minX, maxY-v.minY
	v.scale = min(width/float32(w*margin), height/float32(h*margin), maxScale)
	v.offX, v.offY = (width-float32(w)*v.scale)/2, (height-float32(h)*v.scale)/2
	return v
}

func (v screenView) place(s topology.Screen, x, y float64) (left, top, width, height float32) {
	const gap = 2 // keeps touching screens apart
	return v.offX + float32(x-v.minX)*v.scale + gap/2, v.offY + float32(y-v.minY)*v.scale + gap/2,
		max(float32(s.Width)*v.scale-gap, 4), max(float32(s.Height)*v.scale-gap, 4)
}

// shownScreens leaves out devices that are away, so that the desks at home
// and at work don't mix.
func shownScreens(snap engine.Snapshot) []topology.Screen {
	var out []topology.Screen
	for _, s := range snap.Screens {
		if s.IsLocal || s.Online {
			out = append(out, s)
		}
	}
	return out
}

func (a *App) startSharing() {
	if err := a.eng.Start(); err != nil {
		a.queueToast(fmtMsg(a.tr().ToastStartFail, err.Error()), feedback.ToastError)
	}
}

// device is one of the user's devices, connected or paired before.
type device struct {
	id, name, os string
	online       bool
	status       string
}

func (a *App) myDevices(snap engine.Snapshot) []device {
	m := a.tr()
	var out []device
	seen := map[string]bool{}
	for _, p := range snap.Peers {
		seen[p.DeviceID] = true
		status := a.whereIs(snap, p.DeviceID)
		if p.DeviceID == snap.ActiveScreenID {
			status = m.Controlling
		}
		out = append(out, device{p.DeviceID, p.DeviceName, p.OS, true, status})
	}
	for _, k := range snap.KnownPeers {
		if seen[k.DeviceID] {
			continue
		}
		status := m.OfflineManual
		if k.AutoConnect {
			status = m.OfflineAuto
		}
		out = append(out, device{k.DeviceID, k.DeviceName, k.OS, false, status})
	}
	return out
}

// whereIs says on which side of this device's screen another one is.
func (a *App) whereIs(snap engine.Snapshot, id string) string {
	m := a.tr()
	var here, there *topology.Screen
	for i := range snap.Screens {
		switch s := &snap.Screens[i]; {
		case s.IsLocal:
			here = s
		case s.DeviceID == id:
			there = s
		}
	}
	if here == nil || there == nil {
		return m.ConnectedPlain
	}
	dx := (there.X + float64(there.Width)/2 - here.X - float64(here.Width)/2) / float64(here.Width+there.Width)
	dy := (there.Y + float64(there.Height)/2 - here.Y - float64(here.Height)/2) / float64(here.Height+there.Height)
	switch {
	case math.Abs(dx) >= math.Abs(dy) && dx < 0:
		return m.ConnectedLeft
	case math.Abs(dx) >= math.Abs(dy):
		return m.ConnectedRight
	case dy < 0:
		return m.ConnectedTop
	}
	return m.ConnectedBottom
}

// deviceMark is a device's icon with a dot when it is connected.
func deviceMark(c *ui.Context, tk *theme.Tokens, os string, online bool) {
	fg := tk.TextTertiary
	if online {
		fg = tk.Text
	}
	ui.Box(c).Size(34, 34).Shrink(0).Children(func() {
		ui.Box(c).Size(34, 34).Radius(9).Background(tk.FillSecondary).Center().Children(func() {
			ui.Icon(c, deviceIcon(os)).FontSize(16).TextColor(fg)
		})
		if online {
			ui.Box(c).Absolute().Right(-2).Bottom(-2).Size(11, 11).Radius(6).Background(tk.Success).Border(2, tk.BgLayout)
		}
	})
}

// buildDevicePanel is the panel beside the timeline: who is connected, where,
// and the pointer lock.
func (a *App) buildDevicePanel(c *ui.Context, tk *theme.Tokens, snap engine.Snapshot) {
	m := a.tr()
	const width, pad = 272, 16
	ui.Column(c).Key("devices").Width(width).Shrink(0).FillHeight().Background(tk.BgLayout).
		BorderWidth(0, 0, 0, 1).BorderColor(tk.BorderSecondary).Children(func() {
		ui.Row(c).FillWidth().Height(54).Shrink(0).Padding(0, 10, 0, pad).AlignItems(ui.Center).Children(func() {
			ui.Text(c, m.Devices).FontSize(14).FontWeight(600).TextColor(tk.Text).Grow(1)
			if quietButton(c, tk, m.Collapse, false, false).Clicked() {
				a.eng.SetUIPrefs(func(cfg *config.Config) { cfg.DevicePanelOpen = false })
			}
		})
		ui.Scroll(c).FillWidth().Grow(1).MinHeight(0).Children(func() {
			ui.Column(c).FillWidth().Padding(0, pad, 12, pad).Gap(12).Children(func() {
				a.screenMap(c, tk, snap, width-2*pad-1, 116)
				if !snap.Running {
					ui.Text(c, m.SharingOff).FontSize(12).LineHeight(1.5).TextColor(tk.TextSecondary)
					if action.Button(c, m.StartSharing, action.ButtonProps{Variant: action.Primary}).FillWidth().Clicked() {
						a.startSharing()
					}
				}
				list := a.myDevices(snap)
				if len(list) == 0 {
					ui.Column(c).FillWidth().Gap(4).Padding(4, 0).Children(func() {
						ui.Text(c, m.NoDevices).FontSize(13).FontWeight(550).TextColor(tk.Text)
						ui.Text(c, m.NoDevicesHint).FontSize(12).LineHeight(1.5).TextColor(tk.TextSecondary)
					})
				}
				ui.Column(c).FillWidth().Gap(2).Children(func() {
					for _, d := range list {
						ui.Row(c).Key(d.id).FillWidth().Padding(7, 0).Gap(11).AlignItems(ui.Center).Children(func() {
							deviceMark(c, tk, d.os, d.online)
							ui.Column(c).Grow(1).MinWidth(0).Gap(2).Children(func() {
								ui.Text(c, d.name).FontSize(13).FontWeight(550).TextColor(tk.Text).SingleLine()
								ui.Text(c, d.status).FontSize(12).TextColor(tk.TextSecondary).SingleLine()
							})
						})
					}
				})
				manage := ui.ButtonBase(c)
				fg := tk.Primary
				if manage.Hovered() {
					fg = tk.PrimaryHover
				}
				manage.AlignSelf(ui.Start).Cursor(ui.CursorPointer).Radius(4).Children(func() {
					ui.Row(c).Gap(4).AlignItems(ui.Center).Children(func() {
						ui.Text(c, m.ManageDevices).FontSize(13).TextColor(fg)
						ui.Icon(c, lucide.ChevronRight()).FontSize(13).TextColor(fg)
					})
				})
				if manage.Clicked() {
					a.page = pageDevices
				}
			})
		})
		ui.Row(c).FillWidth().Shrink(0).Padding(12, pad).BorderWidth(1, 0, 0, 0).BorderColor(tk.BorderSecondary).Children(func() {
			label, icon, bg, border, fg := m.LockPointer, lucide.Lock(), tk.BgElevated, tk.Border, tk.Text
			if snap.CursorLocked {
				label, icon, bg, border, fg = m.UnlockPointer, lucide.LockOpen(), tk.PrimaryBg, tk.PrimaryBorder, tk.PrimaryText
			}
			b := ui.ButtonBase(c)
			if b.Hovered() && !snap.CursorLocked {
				bg = tk.FillTertiary
			}
			b.FillWidth().Height(36).Radius(9).Background(bg).Border(1, border).Center().Cursor(ui.CursorPointer).
				Transition(colorFade).Children(func() {
				ui.Row(c).Gap(8).AlignItems(ui.Center).Children(func() {
					ui.Icon(c, icon).FontSize(14).TextColor(fg)
					ui.Text(c, label).FontSize(13).TextColor(fg)
				})
			})
			if b.Clicked() {
				a.eng.ToggleCursorLock()
			}
		})
	})
}

// screenMap is a small picture of how the screens are arranged.
func (a *App) screenMap(c *ui.Context, tk *theme.Tokens, snap engine.Snapshot, width, height float32) {
	screens := shownScreens(snap)
	v := fitScreens(screens, width-24, height-24, 0.045, 1)
	b := ui.ButtonBase(c)
	border := tk.BorderSecondary
	if b.Hovered() {
		border = tk.Border
	}
	b.Label(a.tr().ManageDevices).Width(width).Height(height).Radius(10).Background(tk.BgContainer).Border(1, border).
		Cursor(ui.CursorPointer).Transition(colorFade).Children(func() {
		for _, s := range screens {
			l, t, w, h := v.place(s, s.X, s.Y)
			bg, fg, name := tk.BgElevated, tk.TextSecondary, s.DeviceName
			if s.IsLocal {
				bg, fg, name = tk.Primary, tk.TextLightSolid, a.tr().ThisDevice
			}
			box := ui.Box(c).Key(s.DeviceID).Absolute().Left(l+12).Top(t+12).Width(w).Height(h).Radius(4).
				Background(bg).Center().Clip().Padding(0, 4)
			if !s.IsLocal {
				box.Border(1, tk.Border)
			}
			box.Children(func() {
				if w > 34 {
					ui.Text(c, name).FontSize(10.5).TextColor(fg).SingleLine()
				}
			})
		}
	})
	if b.Clicked() {
		a.page = pageDevices
	}
}

func sectionTitle(c *ui.Context, tk *theme.Tokens, title, hint string) {
	ui.Column(c).FillWidth().Gap(4).Children(func() {
		ui.Text(c, title).FontSize(14).FontWeight(600).TextColor(tk.Text)
		if hint != "" {
			ui.Text(c, hint).FontSize(13).TextColor(tk.TextSecondary)
		}
	})
}

func (a *App) buildDevicesPage(c *ui.Context, tk *theme.Tokens, snap engine.Snapshot) {
	m := a.tr()
	winW, winH := c.Size()
	const side, gap, pad = 336, 28, 24
	canvasW := max(winW-side-gap-2*pad, 360)
	canvasH := min(max(winH-headerHeight-190, 300), 460)

	ui.Scroll(c).FillWidth().Grow(1).MinHeight(0).Children(func() {
		a.buildBanners(c, tk, snap)
		ui.Row(c).FillWidth().Padding(22, pad, 28, pad).Gap(gap).AlignItems(ui.Start).Children(func() {
			ui.Column(c).Width(canvasW).Gap(14).Children(func() {
				sectionTitle(c, tk, m.ScreenLayout, m.ScreenLayoutHint)
				a.buildCanvas(c, tk, snap, canvasW, canvasH)
				a.buildPlacement(c, tk, snap)
			})
			ui.Column(c).Width(side).Gap(26).Children(func() {
				a.buildMyDevices(c, tk, snap)
				a.buildNearby(c, tk, snap)
				a.buildAddress(c, tk, snap)
				if snap.Running {
					if action.Button(c, m.StopSharing, action.ButtonProps{}).FillWidth().Clicked() {
						a.eng.Stop()
					}
				} else if action.Button(c, m.StartSharing, action.ButtonProps{Variant: action.Primary}).FillWidth().Clicked() {
					a.startSharing()
				}
			})
		})
	})
}

func (a *App) buildCanvas(c *ui.Context, tk *theme.Tokens, snap engine.Snapshot, width, height float32) {
	screens := shownScreens(snap)
	drag := &a.devices.drag
	v := fitScreens(screens, width, height, 0.1, 1.5)
	if drag.deviceID != "" {
		v = drag.view
	}
	ui.Box(c).Width(width).Height(height).Radius(12).Background(tk.BgLayout).Border(1, tk.BorderSecondary).Clip().Children(func() {
		for _, s := range screens {
			dragged := drag.deviceID == s.DeviceID
			x, y := s.X, s.Y
			if dragged {
				x, y = drag.x, drag.y
			}
			l, t, w, h := v.place(s, x, y)
			bg, border, fg, sub, line := tk.BgElevated, tk.Border, tk.Text, tk.TextSecondary, float32(1)
			name := s.DeviceName
			if s.IsLocal {
				bg, border, fg, sub, name = tk.Primary, tk.Primary, tk.TextLightSolid, tk.TextLightSolid.Alpha(0.8), a.tr().ThisDevice
			} else if dragged || s.DeviceID == a.devices.selected {
				border, line = tk.Primary, 2
			}
			box := ui.Column(c).Key(s.DeviceID).Absolute().Left(l).Top(t).Width(w).Height(h).Radius(8).
				Background(bg).Border(line, border).Center().Gap(3).Padding(4).Clip()
			if dragged {
				tk.Elevate(box, theme.BoxShadowSecondary)
			}
			box.Children(func() {
				if h > 26 {
					ui.Text(c, name).FontSize(13).FontWeight(600).TextColor(fg).SingleLine().MaxWidth(w - 12)
				}
				if h > 50 {
					ui.Text(c, fmt.Sprintf("%d × %d", s.Width, s.Height)).FontSize(11.5).TextColor(sub).SingleLine().MaxWidth(w - 12)
				}
			})
			if s.IsLocal {
				continue
			}
			box.Cursor(ui.CursorGrab)
			if box.Clicked() {
				a.devices.selected = s.DeviceID
			}
			dx, dy, dragging := box.Dragged()
			switch {
			case dragging:
				if !dragged {
					*drag = screenDrag{deviceID: s.DeviceID, x: s.X, y: s.Y, view: v}
					a.devices.selected = s.DeviceID
				}
				drag.x += float64(dx / drag.view.scale)
				drag.y += float64(dy / drag.view.scale)
			case dragged:
				a.eng.MoveScreen(s.DeviceID, drag.x, drag.y, true)
				*drag = screenDrag{}
			}
		}
	})
}

// buildPlacement places the chosen screen with buttons, without dragging.
func (a *App) buildPlacement(c *ui.Context, tk *theme.Tokens, snap engine.Snapshot) {
	m := a.tr()
	var chosen *topology.Screen
	for i, s := range snap.Screens {
		if !s.IsLocal && s.Online && (chosen == nil || s.DeviceID == a.devices.selected) {
			chosen = &snap.Screens[i]
		}
	}
	if chosen == nil {
		ui.Text(c, m.NoDevicesHint).FontSize(13).TextColor(tk.TextSecondary)
		return
	}
	ui.Row(c).FillWidth().Gap(6).AlignItems(ui.Center).Children(func() {
		ui.Text(c, fmtMsg(m.PlaceDevice, chosen.DeviceName)).FontSize(13).TextColor(tk.TextSecondary).Margin(0, 4, 0, 0).SingleLine()
		for _, side := range []struct {
			label string
			edge  topology.Edge
		}{{m.Left, topology.EdgeLeft}, {m.Right, topology.EdgeRight}, {m.Top, topology.EdgeTop}, {m.Bottom, topology.EdgeBottom}} {
			if quietButton(c, tk, side.label, true, false).Clicked() {
				a.eng.PlaceScreenRelative(chosen.DeviceID, snap.DeviceID, side.edge)
			}
		}
	})
}

// deviceRow is a device in a card, with a button at its end.
func deviceRow(c *ui.Context, tk *theme.Tokens, key string, first bool, os, name, info string, online bool, end func()) {
	row := ui.Row(c).Key(key).FillWidth().Padding(11, 12).Gap(12).AlignItems(ui.Center)
	if !first {
		row.BorderWidth(1, 0, 0, 0).BorderColor(tk.BorderSecondary)
	}
	row.Children(func() {
		deviceMark(c, tk, os, online)
		ui.Column(c).Grow(1).MinWidth(0).Gap(2).Children(func() {
			ui.Text(c, name).FontSize(13).FontWeight(550).TextColor(tk.Text).SingleLine()
			ui.Text(c, info).FontSize(12).TextColor(tk.TextSecondary).SingleLine()
		})
		end()
	})
}

func (a *App) buildMyDevices(c *ui.Context, tk *theme.Tokens, snap engine.Snapshot) {
	m := a.tr()
	list := a.myDevices(snap)
	if len(list) == 0 {
		return
	}
	ui.Column(c).FillWidth().Gap(10).Children(func() {
		sectionTitle(c, tk, m.MyDevices, "")
		card(c, tk, func() {
			for i, d := range list {
				deviceRow(c, tk, d.id, i == 0, d.os, d.name, d.status, d.online, func() {
					if d.online {
						if quietButton(c, tk, m.Disconnect, true, false).Clicked() {
							a.eng.DisconnectPeer(d.id)
						}
					} else if quietButton(c, tk, m.Forget, true, false).Clicked() {
						a.eng.ForgetPeer(d.id)
					}
				})
			}
		})
	})
}

func (a *App) connect(addr, name string) {
	a.eng.ConnectToHost(addr)
	a.queueToast(fmtMsg(a.tr().ToastConnecting, name), feedback.ToastInfo)
}

func (a *App) buildNearby(c *ui.Context, tk *theme.Tokens, snap engine.Snapshot) {
	m := a.tr()
	connected := map[string]bool{}
	for _, p := range snap.Peers {
		connected[p.DeviceID] = true
	}
	ui.Column(c).FillWidth().Gap(10).Children(func() {
		ui.Row(c).FillWidth().Height(24).AlignItems(ui.Center).Children(func() {
			ui.Text(c, m.Nearby).FontSize(14).FontWeight(600).TextColor(tk.Text).Grow(1)
			if action.ActionIcon(c, lucide.RefreshCw(), action.ActionIconProps{Size: theme.Small, Title: m.Rescan}).Clicked() {
				a.eng.TriggerDiscovery()
			}
		})
		card(c, tk, func() {
			first := true
			for _, p := range snap.Discovered {
				if connected[p.DeviceID] {
					continue
				}
				deviceRow(c, tk, p.DeviceID, first, p.OS, p.DeviceName, osName(p.OS)+" · "+p.Address, false, func() {
					if quietButton(c, tk, m.Connect, true, true).Clicked() {
						a.connect(fmt.Sprintf("%s:%d", p.Address, p.Port), p.DeviceName)
					}
				})
				first = false
			}
			if first {
				ui.Text(c, m.NearbyNone).FontSize(13).TextColor(tk.TextSecondary).Padding(14)
			}
		})
	})
}

func (a *App) buildAddress(c *ui.Context, tk *theme.Tokens, snap engine.Snapshot) {
	m := a.tr()
	ui.Column(c).FillWidth().Gap(10).Children(func() {
		sectionTitle(c, tk, m.ByAddress, "")
		ui.Row(c).FillWidth().Gap(8).AlignItems(ui.Center).Children(func() {
			var input ui.Element
			ui.Column(c).Grow(1).MinWidth(0).Children(func() {
				input = field.Input(c, &a.devices.address, field.InputProps{Placeholder: m.AddressHint})
				input.Label(m.ByAddress)
			})
			clicked := action.Button(c, m.Connect, action.ButtonProps{}).Shrink(0).Clicked()
			if addr := strings.TrimSpace(a.devices.address); addr != "" && (clicked || input.Submitted()) {
				if !strings.Contains(addr, ":") {
					addr = fmt.Sprintf("%s:%d", addr, snap.ListenPort)
				}
				a.connect(addr, addr)
			}
		})
		if len(snap.LocalIPs) > 0 {
			ui.Text(c, fmtMsg(m.MyAddress, strings.Join(snap.LocalIPs, ", "))).FontSize(12).LineHeight(1.5).TextColor(tk.TextSecondary)
		}
	})
}
