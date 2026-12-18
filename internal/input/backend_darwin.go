//go:build darwin

package input

import (
	"context"
	"fmt"
	"sync"
	"sync/atomic"
	"time"

	"github.com/ebitengine/purego"

	"github.com/okysu/suture/internal/protocol"
)

type cgPoint struct {
	X float64
	Y float64
}

const (
	kCGHIDEventTap = 0

	kCGEventLeftMouseDown    = 1
	kCGEventLeftMouseUp      = 2
	kCGEventRightMouseDown   = 3
	kCGEventRightMouseUp     = 4
	kCGEventMouseMoved       = 5
	kCGEventOtherMouseDown   = 25
	kCGEventOtherMouseUp     = 26
	kCGScrollEventUnitPixel  = 0
	kCGMouseButtonLeft       = 0
	kCGMouseButtonRight      = 1
	kCGMouseButtonCenter     = 2
)

type darwinBackend struct {
	mu             sync.Mutex
	mainDisplay    uint32
	width          int
	height         int
	centerX        float64
	centerY        float64
	grabbed        atomic.Bool
	lastInjectedNs atomic.Int64
	pressedKeys    map[protocol.VirtualKey]bool
	onEvent        func(CapturedEvent)

	cgMainDisplayID             func() uint32
	cgDisplayPixelsWide         func(uint32) uintptr
	cgDisplayPixelsHigh         func(uint32) uintptr
	cgEventCreate               func(uintptr) uintptr
	cgEventGetLocation          func(uintptr) cgPoint
	cgWarpMouseCursorPosition   func(cgPoint) int32
	cgAssociateMouse            func(bool) int32
	cgDisplayHideCursor         func(uint32) int32
	cgDisplayShowCursor         func(uint32) int32
	cgEventCreateMouseEvent     func(uintptr, uint32, cgPoint, uint32) uintptr
	cgEventCreateScrollWheel    func(uintptr, uint32, uint32, int32, int32) uintptr
	cgEventCreateKeyboardEvent  func(uintptr, uint16, bool) uintptr
	cgEventPost                 func(uint32, uintptr)
	cfRelease                   func(uintptr)
}

// NewBackend creates the pure-Go macOS CoreGraphics input backend using purego (zero CGO).
func NewBackend() (Backend, error) {
	cgLib, err := purego.Dlopen("/System/Library/Frameworks/CoreGraphics.framework/CoreGraphics", purego.RTLD_NOW|purego.RTLD_GLOBAL)
	if err != nil {
		return nil, fmt.Errorf("input/darwin: load CoreGraphics: %w", err)
	}
	cfLib, err := purego.Dlopen("/System/Library/Frameworks/CoreFoundation.framework/CoreFoundation", purego.RTLD_NOW|purego.RTLD_GLOBAL)
	if err != nil {
		return nil, fmt.Errorf("input/darwin: load CoreFoundation: %w", err)
	}

	b := &darwinBackend{
		pressedKeys: make(map[protocol.VirtualKey]bool),
	}

	purego.RegisterLibFunc(&b.cgMainDisplayID, cgLib, "CGMainDisplayID")
	purego.RegisterLibFunc(&b.cgDisplayPixelsWide, cgLib, "CGDisplayPixelsWide")
	purego.RegisterLibFunc(&b.cgDisplayPixelsHigh, cgLib, "CGDisplayPixelsHigh")
	purego.RegisterLibFunc(&b.cgEventCreate, cgLib, "CGEventCreate")
	purego.RegisterLibFunc(&b.cgEventGetLocation, cgLib, "CGEventGetLocation")
	purego.RegisterLibFunc(&b.cgWarpMouseCursorPosition, cgLib, "CGWarpMouseCursorPosition")
	purego.RegisterLibFunc(&b.cgAssociateMouse, cgLib, "CGAssociateMouseAndMouseCursorPosition")
	purego.RegisterLibFunc(&b.cgDisplayHideCursor, cgLib, "CGDisplayHideCursor")
	purego.RegisterLibFunc(&b.cgDisplayShowCursor, cgLib, "CGDisplayShowCursor")
	purego.RegisterLibFunc(&b.cgEventCreateMouseEvent, cgLib, "CGEventCreateMouseEvent")
	purego.RegisterLibFunc(&b.cgEventCreateScrollWheel, cgLib, "CGEventCreateScrollWheelEvent")
	purego.RegisterLibFunc(&b.cgEventCreateKeyboardEvent, cgLib, "CGEventCreateKeyboardEvent")
	purego.RegisterLibFunc(&b.cgEventPost, cgLib, "CGEventPost")
	purego.RegisterLibFunc(&b.cfRelease, cfLib, "CFRelease")

	b.mainDisplay = b.cgMainDisplayID()
	b.width = int(b.cgDisplayPixelsWide(b.mainDisplay))
	b.height = int(b.cgDisplayPixelsHigh(b.mainDisplay))
	if b.width <= 0 {
		b.width = 1440
	}
	if b.height <= 0 {
		b.height = 900
	}
	b.centerX = float64(b.width) / 2.0
	b.centerY = float64(b.height) / 2.0

	return b, nil
}

func (b *darwinBackend) ScreenSize() (int, int) {
	return b.width, b.height
}

func (b *darwinBackend) CursorPos() (int32, int32, error) {
	ev := b.cgEventCreate(0)
	if ev == 0 {
		return 0, 0, nil
	}
	pt := b.cgEventGetLocation(ev)
	b.cfRelease(ev)
	return int32(pt.X), int32(pt.Y), nil
}

func (b *darwinBackend) Start(ctx context.Context, onEvent func(CapturedEvent)) error {
	b.mu.Lock()
	b.onEvent = onEvent
	b.mu.Unlock()

	// High-frequency cursor edge monitor (120Hz) for symmetric P2P switching.
	go func() {
		ticker := time.NewTicker(8 * time.Millisecond)
		defer ticker.Stop()
		var lastX, lastY int32 = -1, -1
		for {
			select {
			case <-ctx.Done():
				return
			case <-ticker.C:
				if time.Now().UnixNano()-b.lastInjectedNs.Load() < int64(100*time.Millisecond) {
					continue
				}
				x, y, err := b.CursorPos()
				if err != nil {
					continue
				}
				if b.grabbed.Load() {
					dx := x - int32(b.centerX)
					dy := y - int32(b.centerY)
					if dx != 0 || dy != 0 {
						b.cgWarpMouseCursorPosition(cgPoint{X: b.centerX, Y: b.centerY})
						if onEvent != nil {
							onEvent(CapturedEvent{Kind: EventMouseDelta, DX: dx, DY: dy})
						}
					}
					continue
				}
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

func (b *darwinBackend) SetGrabbed(grabbed bool) error {
	if grabbed {
		b.grabbed.Store(true)
		b.cgDisplayHideCursor(b.mainDisplay)
		b.cgWarpMouseCursorPosition(cgPoint{X: b.centerX, Y: b.centerY})
	} else {
		b.grabbed.Store(false)
		b.cgAssociateMouse(true)
		b.cgDisplayShowCursor(b.mainDisplay)
	}
	return nil
}

func (b *darwinBackend) SetKeyboardGrabbed(grabbed bool) error { return nil }

func (b *darwinBackend) WarpCursor(x, y int32) error {
	b.cgWarpMouseCursorPosition(cgPoint{X: float64(x), Y: float64(y)})
	return nil
}

func (b *darwinBackend) InjectMouseMove(x, y int32) error {
	b.lastInjectedNs.Store(time.Now().UnixNano())
	pt := cgPoint{X: float64(x), Y: float64(y)}
	ev := b.cgEventCreateMouseEvent(0, kCGEventMouseMoved, pt, kCGMouseButtonLeft)
	if ev != 0 {
		b.cgEventPost(kCGHIDEventTap, ev)
		b.cfRelease(ev)
	}
	return nil
}

func (b *darwinBackend) InjectMouseRel(dx, dy int32) error {
	cx, cy, err := b.CursorPos()
	if err != nil {
		return err
	}
	return b.InjectMouseMove(cx+dx, cy+dy)
}

func (b *darwinBackend) InjectMouseButton(button uint8, down bool) error {
	cx, cy, _ := b.CursorPos()
	pt := cgPoint{X: float64(cx), Y: float64(cy)}
	var evType, btn uint32
	switch button {
	case 1:
		btn = kCGMouseButtonLeft
		if down {
			evType = kCGEventLeftMouseDown
		} else {
			evType = kCGEventLeftMouseUp
		}
	case 3:
		btn = kCGMouseButtonRight
		if down {
			evType = kCGEventRightMouseDown
		} else {
			evType = kCGEventRightMouseUp
		}
	default:
		btn = kCGMouseButtonCenter
		if down {
			evType = kCGEventOtherMouseDown
		} else {
			evType = kCGEventOtherMouseUp
		}
	}
	ev := b.cgEventCreateMouseEvent(0, evType, pt, btn)
	if ev != 0 {
		b.cgEventPost(kCGHIDEventTap, ev)
		b.cfRelease(ev)
	}
	return nil
}

func (b *darwinBackend) InjectMouseWheel(dx, dy int32) error {
	ev := b.cgEventCreateScrollWheel(0, kCGScrollEventUnitPixel, 2, dy/4, dx/4)
	if ev != 0 {
		b.cgEventPost(kCGHIDEventTap, ev)
		b.cfRelease(ev)
	}
	return nil
}

func (b *darwinBackend) InjectKey(ev protocol.KeyEvent) error {
	kc, ok := macKeyMap[ev.Key]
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

	cgEv := b.cgEventCreateKeyboardEvent(0, kc, ev.Down)
	if cgEv != 0 {
		b.cgEventPost(kCGHIDEventTap, cgEv)
		b.cfRelease(cgEv)
	}
	return nil
}

func (b *darwinBackend) ReleaseAllKeys() {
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

func (b *darwinBackend) Close() error {
	_ = b.SetGrabbed(false)
	b.ReleaseAllKeys()
	return nil
}

// macOS Carbon kVK_* virtual keycodes.
var macKeyMap = map[protocol.VirtualKey]uint16{
	protocol.KeyA: 0x00, protocol.KeyS: 0x01, protocol.KeyD: 0x02, protocol.KeyF: 0x03,
	protocol.KeyH: 0x04, protocol.KeyG: 0x05, protocol.KeyZ: 0x06, protocol.KeyX: 0x07,
	protocol.KeyC: 0x08, protocol.KeyV: 0x09, protocol.KeyB: 0x0B, protocol.KeyQ: 0x0C,
	protocol.KeyW: 0x0D, protocol.KeyE: 0x0E, protocol.KeyR: 0x0F, protocol.KeyY: 0x10,
	protocol.KeyT: 0x11, protocol.Key1: 0x12, protocol.Key2: 0x13, protocol.Key3: 0x14,
	protocol.Key4: 0x15, protocol.Key6: 0x16, protocol.Key5: 0x17, protocol.KeyEqual: 0x18,
	protocol.Key9: 0x19, protocol.Key7: 0x1A, protocol.KeyMinus: 0x1B, protocol.Key8: 0x1C,
	protocol.Key0: 0x1D, protocol.KeyBracketRight: 0x1E, protocol.KeyO: 0x1F, protocol.KeyU: 0x20,
	protocol.KeyBracketLeft: 0x21, protocol.KeyI: 0x22, protocol.KeyP: 0x23, protocol.KeyEnter: 0x24,
	protocol.KeyL: 0x25, protocol.KeyJ: 0x26, protocol.KeyQuote: 0x27, protocol.KeyK: 0x28,
	protocol.KeySemicolon: 0x29, protocol.KeyBackslash: 0x2A, protocol.KeyComma: 0x2B,
	protocol.KeySlash: 0x2C, protocol.KeyN: 0x2D, protocol.KeyM: 0x2E, protocol.KeyPeriod: 0x2F,
	protocol.KeyTab: 0x30, protocol.KeySpace: 0x31, protocol.KeyGrave: 0x32,
	protocol.KeyBackspace: 0x33, protocol.KeyEscape: 0x35,
	protocol.KeySuperLeft: 0x37, protocol.KeyShiftLeft: 0x38, protocol.KeyCapsLock: 0x39,
	protocol.KeyAltLeft: 0x3A, protocol.KeyCtrlLeft: 0x3B,
	protocol.KeyShiftRight: 0x3C, protocol.KeyAltRight: 0x3D, protocol.KeyCtrlRight: 0x3E,
	protocol.KeyF1: 0x7A, protocol.KeyF2: 0x78, protocol.KeyF3: 0x63, protocol.KeyF4: 0x76,
	protocol.KeyF5: 0x60, protocol.KeyF6: 0x61, protocol.KeyF7: 0x62, protocol.KeyF8: 0x64,
	protocol.KeyF9: 0x65, protocol.KeyF10: 0x6D, protocol.KeyF11: 0x67, protocol.KeyF12: 0x6F,
	protocol.KeyHome: 0x73, protocol.KeyPageUp: 0x74, protocol.KeyDelete: 0x75,
	protocol.KeyEnd: 0x77, protocol.KeyPageDown: 0x79,
	protocol.KeyLeft: 0x7B, protocol.KeyRight: 0x7C, protocol.KeyDown: 0x7D, protocol.KeyUp: 0x7E,
}
