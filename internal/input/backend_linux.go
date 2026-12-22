//go:build linux

package input

import (
	"context"
	"fmt"
	"sync"
	"sync/atomic"
	"time"

	"github.com/jezek/xgb"
	"github.com/jezek/xgb/xfixes"
	"github.com/jezek/xgb/xproto"
	"github.com/jezek/xgb/xtest"

	"github.com/okysu/suture/internal/protocol"
)

type linuxBackend struct {
	mu           sync.Mutex
	conn         *xgb.Conn
	root         xproto.Window
	grabWin      xproto.Window
	blankCursor  xproto.Cursor
	width        int
	height       int
	centerX      int16
	centerY      int16
	grabbed        atomic.Bool
	kbdGrabbed     atomic.Bool
	lastInjectedNs atomic.Int64
	hasXTest       bool
	hasXFixes      bool
	// hidden after a peer's pointer left this screen (guarded by mu); the server
	// counts hide requests per client, so hides and shows must stay balanced.
	idleHidden       bool
	hiddenX, hiddenY int16
	keycodeToSym map[xproto.Keycode]xproto.Keysym
	symToKeycode map[xproto.Keysym]xproto.Keycode
	pressedKeys  map[protocol.VirtualKey]bool
	onEvent      func(CapturedEvent)
}

// NewBackend creates the pure-Go Linux X11 input backend.
func NewBackend() (Backend, error) {
	conn, err := xgb.NewConn()
	if err != nil {
		return nil, fmt.Errorf("input/linux: X11 connect failed (is DISPLAY set?): %w", err)
	}

	setup := xproto.Setup(conn)
	screen := setup.DefaultScreen(conn)

	b := &linuxBackend{
		conn:         conn,
		root:         screen.Root,
		width:        int(screen.WidthInPixels),
		height:       int(screen.HeightInPixels),
		centerX:      int16(screen.WidthInPixels / 2),
		centerY:      int16(screen.HeightInPixels / 2),
		keycodeToSym: make(map[xproto.Keycode]xproto.Keysym),
		symToKeycode: make(map[xproto.Keysym]xproto.Keycode),
		pressedKeys:  make(map[protocol.VirtualKey]bool),
	}

	b.blankCursor = createBlankCursor(conn, screen.Root)

	if err := xtest.Init(conn); err == nil {
		b.hasXTest = true
	}
	if err := xfixes.Init(conn); err == nil {
		if _, err := xfixes.QueryVersion(conn, 5, 0).Reply(); err == nil {
			b.hasXFixes = true
		}
	}

	b.loadKeymap(setup.MinKeycode, setup.MaxKeycode)

	// Create a tiny InputOnly hidden window used as the confine/event target when grabbed.
	wid, err := xproto.NewWindowId(conn)
	if err == nil {
		mask := uint32(xproto.CwOverrideRedirect | xproto.CwEventMask)
		vals := []uint32{
			1,
			uint32(xproto.EventMaskKeyPress | xproto.EventMaskKeyRelease |
				xproto.EventMaskButtonPress | xproto.EventMaskButtonRelease |
				xproto.EventMaskPointerMotion),
		}
		// Create a 1x1 InputOnly window at (0, 0) (on-screen & viewable, yet 100% invisible)
		// so GrabPointer and GrabKeyboard always return GrabStatusSuccess.
		_ = xproto.CreateWindowChecked(
			conn, 0, wid, screen.Root,
			0, 0, 1, 1, 0,
			xproto.WindowClassInputOnly,
			screen.RootVisual,
			mask, vals,
		).Check()
		b.grabWin = wid
	}

	return b, nil
}

func (b *linuxBackend) loadKeymap(minKC, maxKC xproto.Keycode) {
	count := byte(maxKC - minKC + 1)
	reply, err := xproto.GetKeyboardMapping(b.conn, minKC, count).Reply()
	if err != nil || reply == nil || reply.KeysymsPerKeycode == 0 {
		return
	}
	perKC := int(reply.KeysymsPerKeycode)
	for i := 0; i < int(count); i++ {
		kc := minKC + xproto.Keycode(i)
		base := i * perKC
		if base >= len(reply.Keysyms) {
			break
		}
		ks := reply.Keysyms[base]
		if ks != 0 {
			b.keycodeToSym[kc] = ks
			if _, exists := b.symToKeycode[ks]; !exists {
				b.symToKeycode[ks] = kc
			}
		}
		// Also map shifted/level-1 keysyms if not yet mapped
		if base+1 < len(reply.Keysyms) && reply.Keysyms[base+1] != 0 {
			ks1 := reply.Keysyms[base+1]
			if _, exists := b.symToKeycode[ks1]; !exists {
				b.symToKeycode[ks1] = kc
			}
		}
	}
}

func (b *linuxBackend) ScreenSize() (int, int) {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.width, b.height
}

func (b *linuxBackend) CursorPos() (int32, int32, error) {
	reply, err := xproto.QueryPointer(b.conn, b.root).Reply()
	if err != nil {
		return 0, 0, err
	}
	return int32(reply.RootX), int32(reply.RootY), nil
}

func (b *linuxBackend) Start(ctx context.Context, onEvent func(CapturedEvent)) error {
	b.mu.Lock()
	b.onEvent = onEvent
	b.mu.Unlock()

	// Goroutine 1: X11 event loop (handles grabbed keyboard/mouse events)
	go func() {
		for {
			select {
			case <-ctx.Done():
				return
			default:
			}
			ev, xerr := b.conn.WaitForEvent()
			if ev == nil && xerr == nil {
				return
			}
			if ev == nil || (!b.grabbed.Load() && !b.kbdGrabbed.Load()) {
				continue
			}
			b.handleXEvent(ev)
		}
	}()

	// Goroutine 2: High-frequency local cursor monitor when NOT grabbed
	// (detects screen edge crossings smoothly at 120Hz with minimal CPU).
	go func() {
		ticker := time.NewTicker(8 * time.Millisecond)
		defer ticker.Stop()
		var lastX, lastY int32 = -1, -1
		var lastBtnDown bool
		for {
			select {
			case <-ctx.Done():
				return
			case <-ticker.C:
				if b.grabbed.Load() {
					continue
				}
				// Ignore cursor positions caused by recent remote injection (prevents P2P edge echo).
				if time.Now().UnixNano()-b.lastInjectedNs.Load() < int64(100*time.Millisecond) {
					continue
				}
				reply, err := xproto.QueryPointer(b.conn, b.root).Reply()
				if err != nil {
					continue
				}
				b.showIfMoved(reply.RootX, reply.RootY)
				btnDown := reply.Mask&(xproto.KeyButMaskButton1|xproto.KeyButMaskButton2|xproto.KeyButMaskButton3) != 0
				if btnDown && !lastBtnDown && onEvent != nil {
					onEvent(CapturedEvent{Kind: EventLocalClick})
				}
				lastBtnDown = btnDown

				x, y := int32(reply.RootX), int32(reply.RootY)
				if x != lastX || y != lastY {
					lastX, lastY = x, y
					if onEvent != nil {
						onEvent(CapturedEvent{Kind: EventCursorPos, X: x, Y: y})
					}
				}
			}
		}
	}()

	return nil
}

func (b *linuxBackend) handleXEvent(ev xgb.Event) {
	onEvent := b.onEvent
	if onEvent == nil {
		return
	}
	switch e := ev.(type) {
	case xproto.MotionNotifyEvent:
		if !b.grabbed.Load() {
			return
		}
		dx := int32(e.RootX - b.centerX)
		dy := int32(e.RootY - b.centerY)
		if dx == 0 && dy == 0 {
			return
		}
		// Recenter pointer so relative movement is unbounded.
		_ = xproto.WarpPointer(b.conn, xproto.WindowNone, b.root, 0, 0, 0, 0, b.centerX, b.centerY)
		onEvent(CapturedEvent{Kind: EventMouseDelta, DX: dx, DY: dy})

	case xproto.ButtonPressEvent:
		if !b.grabbed.Load() {
			return
		}
		switch e.Detail {
		case 4:
			onEvent(CapturedEvent{Kind: EventMouseWheel, DY: 120})
		case 5:
			onEvent(CapturedEvent{Kind: EventMouseWheel, DY: -120})
		case 6:
			onEvent(CapturedEvent{Kind: EventMouseWheel, DX: -120})
		case 7:
			onEvent(CapturedEvent{Kind: EventMouseWheel, DX: 120})
		default:
			onEvent(CapturedEvent{Kind: EventMouseButton, Button: x11ButtonToSuture(uint8(e.Detail)), Down: true})
		}

	case xproto.ButtonReleaseEvent:
		if !b.grabbed.Load() {
			return
		}
		if e.Detail >= 4 && e.Detail <= 7 {
			return
		}
		onEvent(CapturedEvent{Kind: EventMouseButton, Button: x11ButtonToSuture(uint8(e.Detail)), Down: false})

	case xproto.KeyPressEvent:
		ks := b.keycodeToSym[e.Detail]
		vk := protocol.FromX11KeySym(uint32(ks))
		onEvent(CapturedEvent{
			Kind:      EventKey,
			Key:       vk,
			ScanCode:  uint32(e.Detail),
			Modifiers: x11StateToMods(e.State),
			Down:      true,
		})

	case xproto.KeyReleaseEvent:
		ks := b.keycodeToSym[e.Detail]
		vk := protocol.FromX11KeySym(uint32(ks))
		onEvent(CapturedEvent{
			Kind:      EventKey,
			Key:       vk,
			ScanCode:  uint32(e.Detail),
			Modifiers: x11StateToMods(e.State),
			Down:      false,
		})
	}
}

func (b *linuxBackend) SetGrabbed(grabbed bool) error {
	b.mu.Lock()
	defer b.mu.Unlock()

	if grabbed == b.grabbed.Load() {
		return nil
	}
	if grabbed {
		if b.grabWin != 0 {
			_ = xproto.MapWindowChecked(b.conn, b.grabWin).Check()
		}
		target := b.grabWin
		if target == 0 {
			target = b.root
		}
		_ = xproto.WarpPointer(b.conn, xproto.WindowNone, b.root, 0, 0, 0, 0, b.centerX, b.centerY)
		mask := uint16(xproto.EventMaskButtonPress | xproto.EventMaskButtonRelease | xproto.EventMaskPointerMotion)
		cur := b.blankCursor
		if cur == 0 {
			cur = xproto.CursorNone
		}
		pReply, err := xproto.GrabPointer(
			b.conn, false, target, mask,
			xproto.GrabModeAsync, xproto.GrabModeAsync,
			b.root, cur, xproto.TimeCurrentTime,
		).Reply()
		if err != nil || pReply.Status != xproto.GrabStatusSuccess {
			// Fallback to root window if grabWin wasn't viewable yet.
			target = b.root
			pReply, err = xproto.GrabPointer(
				b.conn, false, b.root, mask,
				xproto.GrabModeAsync, xproto.GrabModeAsync,
				b.root, cur, xproto.TimeCurrentTime,
			).Reply()
			if err != nil || pReply.Status != xproto.GrabStatusSuccess {
				return fmt.Errorf("input/linux: GrabPointer failed (err=%v)", err)
			}
		}
		var kReply *xproto.GrabKeyboardReply
		for attempt := 0; attempt < 5; attempt++ {
			kReply, err = xproto.GrabKeyboard(
				b.conn, false, target, xproto.TimeCurrentTime,
				xproto.GrabModeAsync, xproto.GrabModeAsync,
			).Reply()
			if err == nil && kReply != nil && kReply.Status == xproto.GrabStatusSuccess {
				break
			}
			kReply, err = xproto.GrabKeyboard(
				b.conn, false, b.root, xproto.TimeCurrentTime,
				xproto.GrabModeAsync, xproto.GrabModeAsync,
			).Reply()
			if err == nil && kReply != nil && kReply.Status == xproto.GrabStatusSuccess {
				break
			}
			time.Sleep(15 * time.Millisecond)
		}
		if err != nil || kReply == nil || kReply.Status != xproto.GrabStatusSuccess {
			status := byte(255)
			if kReply != nil {
				status = kReply.Status
			}
			_ = xproto.UngrabPointer(b.conn, xproto.TimeCurrentTime)
			return fmt.Errorf("input/linux: GrabKeyboard failed (status=%d err=%v)", status, err)
		}
		if b.hasXFixes {
			_ = xfixes.HideCursor(b.conn, b.root)
		}
		b.kbdGrabbed.Store(true)
		b.grabbed.Store(true)
	} else {
		b.grabbed.Store(false)
		b.kbdGrabbed.Store(false)
		if b.hasXFixes {
			_ = xfixes.ShowCursor(b.conn, b.root)
		}
		_ = xproto.UngrabPointer(b.conn, xproto.TimeCurrentTime)
		_ = xproto.UngrabKeyboard(b.conn, xproto.TimeCurrentTime)
		if b.grabWin != 0 {
			_ = xproto.UnmapWindow(b.conn, b.grabWin)
		}
	}
	return nil
}

func (b *linuxBackend) SetKeyboardGrabbed(grabbed bool) error {
	b.mu.Lock()
	defer b.mu.Unlock()

	// If pointer is already grabbed, keyboard is already grabbed as part of SetGrabbed.
	if b.grabbed.Load() {
		return nil
	}
	if grabbed == b.kbdGrabbed.Load() {
		return nil
	}
	if grabbed {
		target := b.grabWin
		if target != 0 {
			_ = xproto.MapWindowChecked(b.conn, target).Check()
		} else {
			target = b.root
		}
		var kReply *xproto.GrabKeyboardReply
		var err error
		for attempt := 0; attempt < 5; attempt++ {
			kReply, err = xproto.GrabKeyboard(
				b.conn, false, target, xproto.TimeCurrentTime,
				xproto.GrabModeAsync, xproto.GrabModeAsync,
			).Reply()
			if err == nil && kReply != nil && kReply.Status == xproto.GrabStatusSuccess {
				break
			}
			kReply, err = xproto.GrabKeyboard(
				b.conn, false, b.root, xproto.TimeCurrentTime,
				xproto.GrabModeAsync, xproto.GrabModeAsync,
			).Reply()
			if err == nil && kReply != nil && kReply.Status == xproto.GrabStatusSuccess {
				break
			}
			time.Sleep(15 * time.Millisecond)
		}
		if err != nil || kReply == nil || kReply.Status != xproto.GrabStatusSuccess {
			return fmt.Errorf("input/linux: SetKeyboardGrabbed failed (err=%v)", err)
		}
		b.kbdGrabbed.Store(true)
	} else {
		b.kbdGrabbed.Store(false)
		_ = xproto.UngrabKeyboard(b.conn, xproto.TimeCurrentTime)
		if b.grabWin != 0 {
			_ = xproto.UnmapWindow(b.conn, b.grabWin)
		}
	}
	return nil
}

// SetIdleHidden hides the pointer after a peer's pointer has left this screen.
// It comes back when a peer moves it again or the local mouse is used.
func (b *linuxBackend) SetIdleHidden(hidden bool) error {
	b.mu.Lock()
	defer b.mu.Unlock()
	if !b.hasXFixes || hidden == b.idleHidden {
		return nil
	}
	if !hidden {
		b.idleHidden = false
		return xfixes.ShowCursorChecked(b.conn, b.root).Check()
	}
	pos, err := xproto.QueryPointer(b.conn, b.root).Reply()
	if err != nil {
		return err
	}
	if err := xfixes.HideCursorChecked(b.conn, b.root).Check(); err != nil {
		return err
	}
	b.hiddenX, b.hiddenY = pos.RootX, pos.RootY
	b.idleHidden = true
	return nil
}

func (b *linuxBackend) showIfMoved(x, y int16) {
	b.mu.Lock()
	moved := b.idleHidden && (x != b.hiddenX || y != b.hiddenY)
	b.mu.Unlock()
	if moved {
		_ = b.SetIdleHidden(false)
	}
}

func (b *linuxBackend) WarpCursor(x, y int32) error {
	return xproto.WarpPointerChecked(b.conn, xproto.WindowNone, b.root, 0, 0, 0, 0, int16(x), int16(y)).Check()
}

func (b *linuxBackend) InjectMouseMove(x, y int32) error {
	b.lastInjectedNs.Store(time.Now().UnixNano())
	if b.hasXTest {
		return xtest.FakeInputChecked(b.conn, xproto.MotionNotify, 0, xproto.TimeCurrentTime, b.root, int16(x), int16(y), 0).Check()
	}
	return b.WarpCursor(x, y)
}

func (b *linuxBackend) InjectMouseRel(dx, dy int32) error {
	b.lastInjectedNs.Store(time.Now().UnixNano())
	if b.hasXTest {
		return xtest.FakeInputChecked(b.conn, xproto.MotionNotify, 1, xproto.TimeCurrentTime, xproto.WindowNone, int16(dx), int16(dy), 0).Check()
	}
	cx, cy, err := b.CursorPos()
	if err != nil {
		return err
	}
	return b.WarpCursor(cx+dx, cy+dy)
}

func (b *linuxBackend) InjectMouseButton(button uint8, down bool) error {
	if !b.hasXTest {
		return nil
	}
	evType := byte(xproto.ButtonRelease)
	if down {
		evType = xproto.ButtonPress
	}
	xb := sutureButtonToX11(button)
	return xtest.FakeInputChecked(b.conn, evType, xb, xproto.TimeCurrentTime, b.root, 0, 0, 0).Check()
}

func (b *linuxBackend) InjectMouseWheel(dx, dy int32) error {
	if !b.hasXTest {
		return nil
	}
	click := func(btn byte) {
		_ = xtest.FakeInput(b.conn, xproto.ButtonPress, btn, xproto.TimeCurrentTime, b.root, 0, 0, 0)
		_ = xtest.FakeInput(b.conn, xproto.ButtonRelease, btn, xproto.TimeCurrentTime, b.root, 0, 0, 0)
	}
	if dy > 0 {
		for i := 0; i < max(1, int(dy/120)); i++ {
			click(4)
		}
	} else if dy < 0 {
		for i := 0; i < max(1, int(-dy/120)); i++ {
			click(5)
		}
	}
	if dx < 0 {
		for i := 0; i < max(1, int(-dx/120)); i++ {
			click(6)
		}
	} else if dx > 0 {
		for i := 0; i < max(1, int(dx/120)); i++ {
			click(7)
		}
	}
	return nil
}

func (b *linuxBackend) InjectKey(ev protocol.KeyEvent) error {
	if !b.hasXTest {
		return nil
	}
	ks := protocol.ToX11KeySym(ev.Key)
	kc, ok := b.symToKeycode[xproto.Keysym(ks)]
	if !ok {
		return nil
	}
	b.mu.Lock()
	if ev.Down {
		b.pressedKeys[ev.Key] = true
	} else {
		delete(b.pressedKeys, ev.Key)
	}
	b.mu.Unlock()
	evType := byte(xproto.KeyRelease)
	if ev.Down {
		evType = xproto.KeyPress
	}
	return xtest.FakeInputChecked(b.conn, evType, byte(kc), xproto.TimeCurrentTime, b.root, 0, 0, 0).Check()
}

func (b *linuxBackend) ReleaseAllKeys() {
	b.mu.Lock()
	keys := make([]protocol.VirtualKey, 0, len(b.pressedKeys))
	for k := range b.pressedKeys {
		keys = append(keys, k)
	}
	b.pressedKeys = make(map[protocol.VirtualKey]bool)
	b.mu.Unlock()
	for _, k := range keys {
		_ = b.InjectKey(protocol.KeyEvent{Key: k, Down: false})
	}
}

func createBlankCursor(conn *xgb.Conn, root xproto.Window) xproto.Cursor {
	pm, err := xproto.NewPixmapId(conn)
	if err != nil {
		return xproto.CursorNone
	}
	if err := xproto.CreatePixmapChecked(conn, 1, pm, xproto.Drawable(root), 1, 1).Check(); err != nil {
		return xproto.CursorNone
	}
	// A new pixmap's contents are undefined: clear it, or the "blank" cursor
	// can show a black dot.
	if gc, err := xproto.NewGcontextId(conn); err == nil {
		_ = xproto.CreateGC(conn, gc, xproto.Drawable(pm), xproto.GcForeground, []uint32{0})
		_ = xproto.PolyFillRectangle(conn, xproto.Drawable(pm), gc, []xproto.Rectangle{{Width: 1, Height: 1}})
		_ = xproto.FreeGC(conn, gc)
	}
	cur, err := xproto.NewCursorId(conn)
	if err != nil {
		_ = xproto.FreePixmap(conn, pm)
		return xproto.CursorNone
	}
	if err := xproto.CreateCursorChecked(conn, cur, pm, pm, 0, 0, 0, 0, 0, 0, 0, 0).Check(); err != nil {
		_ = xproto.FreePixmap(conn, pm)
		return xproto.CursorNone
	}
	_ = xproto.FreePixmap(conn, pm)
	return cur
}

func (b *linuxBackend) Close() error {
	_ = b.SetIdleHidden(false)
	_ = b.SetGrabbed(false)
	if b.conn != nil {
		b.conn.Close()
	}
	return nil
}

func x11ButtonToSuture(btn uint8) uint8 {
	switch btn {
	case 1:
		return 1 // Left
	case 2:
		return 2 // Middle
	case 3:
		return 3 // Right
	case 8:
		return 4 // Back
	case 9:
		return 5 // Forward
	default:
		return btn
	}
}

func sutureButtonToX11(btn uint8) byte {
	switch btn {
	case 1:
		return 1
	case 2:
		return 2
	case 3:
		return 3
	case 4:
		return 8
	case 5:
		return 9
	default:
		return btn
	}
}

func x11StateToMods(state uint16) uint32 {
	var mods uint32
	if state&xproto.ModMaskShift != 0 {
		mods |= protocol.ModShift
	}
	if state&xproto.ModMaskControl != 0 {
		mods |= protocol.ModCtrl
	}
	if state&xproto.ModMask1 != 0 {
		mods |= protocol.ModAlt
	}
	if state&xproto.ModMask4 != 0 {
		mods |= protocol.ModSuper
	}
	if state&xproto.ModMaskLock != 0 {
		mods |= protocol.ModCapsLock
	}
	return mods
}
