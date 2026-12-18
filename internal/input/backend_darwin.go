//go:build darwin

package input

import (
	"context"
	"errors"
	"fmt"
	"runtime"
	"sync"
	"sync/atomic"
	"time"
	"unsafe"

	"github.com/ebitengine/purego"

	"github.com/okysu/suture/internal/protocol"
)

// The macOS backend follows the design of Deskflow's OSXScreen:
//
//   - Local input is captured through a CGEventTap on a dedicated CFRunLoop
//     thread. While the pointer is on a remote screen the tap swallows every
//     local mouse/keyboard event and reports raw mouse deltas
//     (kCGMouseEventDeltaX/Y); the local cursor is frozen with
//     CGAssociateMouseAndMouseCursorPosition(false) instead of being warped to
//     the screen center on every tick. Warping triggers macOS' 250ms
//     local-event suppression, which is what made the pointer crawl at ~1fps
//     and seem "stuck" in the middle of the screen.
//   - Injected events are tagged with kCGEventSourceUserData so the tap can
//     ignore our own synthesized input (no feedback loops).
//   - Injected events carry explicit modifier flags, drag event types while a
//     button is held, and click counts so double-clicks work.
//
// The tap needs the Accessibility (and on recent macOS, Input Monitoring)
// permission. Without it the backend falls back to cursor polling, which can
// detect edges but cannot capture the keyboard.

type cgPoint struct {
	X float64
	Y float64
}

const (
	kCGHIDEventTap        = 0
	kCGSessionEventTap    = 1
	kCGHeadInsertEventTap = 0
	kCGEventTapOptDefault = 0

	kCGEventSourceStateCombinedSessionState = 0

	kCGEventLeftMouseDown     = 1
	kCGEventLeftMouseUp       = 2
	kCGEventRightMouseDown    = 3
	kCGEventRightMouseUp      = 4
	kCGEventMouseMoved        = 5
	kCGEventLeftMouseDragged  = 6
	kCGEventRightMouseDragged = 7
	kCGEventKeyDown           = 10
	kCGEventKeyUp             = 11
	kCGEventFlagsChanged      = 12
	kCGEventScrollWheel       = 22
	kCGEventOtherMouseDown    = 25
	kCGEventOtherMouseUp      = 26
	kCGEventOtherMouseDragged = 27

	kCGEventTapDisabledByTimeout   = 0xFFFFFFFE
	kCGEventTapDisabledByUserInput = 0xFFFFFFFF

	kCGMouseEventClickState          = 1
	kCGMouseEventButtonNumber        = 3
	kCGMouseEventDeltaX              = 4
	kCGMouseEventDeltaY              = 5
	kCGKeyboardEventKeycode          = 9
	kCGScrollWheelEventFixedPtDelta1 = 93
	kCGScrollWheelEventFixedPtDelta2 = 94
	kCGEventSourceUserData           = 42

	kCGScrollEventUnitPixel = 0

	kCGMouseButtonLeft   = 0
	kCGMouseButtonRight  = 1
	kCGMouseButtonCenter = 2

	// CGEventFlags
	flagAlphaShift = 0x00010000
	flagShift      = 0x00020000
	flagControl    = 0x00040000
	flagAlternate  = 0x00080000
	flagCommand    = 0x00100000
	// Device-dependent (left/right) modifier bits from IOLLEvent.h
	devLCtrl  = 0x00000001
	devLShift = 0x00000002
	devRShift = 0x00000004
	devLCmd   = 0x00000008
	devRCmd   = 0x00000010
	devLAlt   = 0x00000020
	devRAlt   = 0x00000040
	devRCtrl  = 0x00002000

	// Marker stored in kCGEventSourceUserData of every event we synthesize.
	sutureEventMagic = 0x53555455 // "SUTU"

	kCFStringEncodingUTF8 = 0x08000100

	doubleClickInterval = 500 * time.Millisecond
)

var tapEventMask = uint64(1<<kCGEventLeftMouseDown | 1<<kCGEventLeftMouseUp |
	1<<kCGEventRightMouseDown | 1<<kCGEventRightMouseUp |
	1<<kCGEventMouseMoved | 1<<kCGEventLeftMouseDragged | 1<<kCGEventRightMouseDragged |
	1<<kCGEventKeyDown | 1<<kCGEventKeyUp | 1<<kCGEventFlagsChanged |
	1<<kCGEventScrollWheel |
	1<<kCGEventOtherMouseDown | 1<<kCGEventOtherMouseUp | 1<<kCGEventOtherMouseDragged)

var (
	activeDarwinBackend atomic.Pointer[darwinBackend]
	tapCallbackOnce     sync.Once
	tapCallbackPtr      uintptr
)

type darwinBackend struct {
	mu          sync.Mutex
	mainDisplay uint32
	width       int
	height      int
	centerX     float64
	centerY     float64

	grabbed    atomic.Bool
	kbdGrabbed atomic.Bool
	tap        atomic.Uintptr // CFMachPortRef of the active event tap (0 = polling fallback)
	cursorHide bool           // guarded by mu: CGDisplayHideCursor is reference counted

	events chan CapturedEvent

	// Injection state (guarded by mu).
	source         uintptr // CGEventSourceRef
	pressedKeys    map[protocol.VirtualKey]bool
	heldButtons    [6]bool
	injX, injY     float64
	injValid       bool
	lastInjectedAt time.Time
	lastClickAt    time.Time
	lastClickBtn   uint8
	lastClickX     float64
	lastClickY     float64
	clickCount     int64

	lastInjectedNs atomic.Int64

	commonModes uintptr // kCFRunLoopCommonModes
	defaultMode uintptr // kCFRunLoopDefaultMode

	cgMainDisplayID                 func() uint32
	cgDisplayPixelsWide             func(uint32) uintptr
	cgDisplayPixelsHigh             func(uint32) uintptr
	cgEventCreate                   func(uintptr) uintptr
	cgEventGetLocation              func(uintptr) cgPoint
	cgWarpMouseCursorPosition       func(cgPoint) int32
	cgAssociateMouse                func(bool) int32
	cgDisplayHideCursor             func(uint32) int32
	cgDisplayShowCursor             func(uint32) int32
	cgEventCreateMouseEvent         func(uintptr, uint32, cgPoint, uint32) uintptr
	cgEventCreateScrollWheelEvent2  func(uintptr, uint32, uint32, int32, int32, int32) uintptr
	cgEventCreateKeyboardEvent      func(uintptr, uint16, bool) uintptr
	cgEventPost                     func(uint32, uintptr)
	cgEventGetIntegerValueField     func(uintptr, uint32) int64
	cgEventSetIntegerValueField     func(uintptr, uint32, int64)
	cgEventGetFlags                 func(uintptr) uint64
	cgEventSetFlags                 func(uintptr, uint64)
	cgEventTapCreate                func(uint32, uint32, uint32, uint64, uintptr, uintptr) uintptr
	cgEventTapEnable                func(uintptr, bool)
	cgEventSourceCreate             func(int32) uintptr
	cgEventSourceSetSuppressionIntv func(uintptr, float64)
	cgSetLocalEventsSuppressionIntv func(float64) int32 // deprecated, optional
	cgsMainConnectionID             func() int32        // private, optional
	cgsSetConnectionProperty        func(int32, int32, uintptr, uintptr) int32
	cfMachPortCreateRunLoopSource   func(uintptr, uintptr, int) uintptr
	cfMachPortInvalidate            func(uintptr)
	cfRunLoopGetCurrent             func() uintptr
	cfRunLoopAddSource              func(uintptr, uintptr, uintptr)
	cfRunLoopRunInMode              func(uintptr, float64, bool) int32
	cfRunLoopStop                   func(uintptr)
	cfStringCreateWithCString       func(uintptr, string, uint32) uintptr
	cfRelease                       func(uintptr)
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
		events:      make(chan CapturedEvent, 4096),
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
	// CGEventCreateScrollWheelEvent is variadic, which purego cannot call
	// correctly on arm64 (variadic args go on the stack there). The "2"
	// variant (macOS 10.13+) takes all three wheels as fixed arguments.
	purego.RegisterLibFunc(&b.cgEventCreateScrollWheelEvent2, cgLib, "CGEventCreateScrollWheelEvent2")
	purego.RegisterLibFunc(&b.cgEventCreateKeyboardEvent, cgLib, "CGEventCreateKeyboardEvent")
	purego.RegisterLibFunc(&b.cgEventPost, cgLib, "CGEventPost")
	purego.RegisterLibFunc(&b.cgEventGetIntegerValueField, cgLib, "CGEventGetIntegerValueField")
	purego.RegisterLibFunc(&b.cgEventSetIntegerValueField, cgLib, "CGEventSetIntegerValueField")
	purego.RegisterLibFunc(&b.cgEventGetFlags, cgLib, "CGEventGetFlags")
	purego.RegisterLibFunc(&b.cgEventSetFlags, cgLib, "CGEventSetFlags")
	purego.RegisterLibFunc(&b.cgEventTapCreate, cgLib, "CGEventTapCreate")
	purego.RegisterLibFunc(&b.cgEventTapEnable, cgLib, "CGEventTapEnable")
	purego.RegisterLibFunc(&b.cgEventSourceCreate, cgLib, "CGEventSourceCreate")
	purego.RegisterLibFunc(&b.cgEventSourceSetSuppressionIntv, cgLib, "CGEventSourceSetLocalEventsSuppressionInterval")
	if _, err := purego.Dlsym(cgLib, "CGSetLocalEventsSuppressionInterval"); err == nil {
		purego.RegisterLibFunc(&b.cgSetLocalEventsSuppressionIntv, cgLib, "CGSetLocalEventsSuppressionInterval")
	}
	if _, err := purego.Dlsym(cgLib, "CGSMainConnectionID"); err == nil {
		if _, err := purego.Dlsym(cgLib, "CGSSetConnectionProperty"); err == nil {
			purego.RegisterLibFunc(&b.cgsMainConnectionID, cgLib, "CGSMainConnectionID")
			purego.RegisterLibFunc(&b.cgsSetConnectionProperty, cgLib, "CGSSetConnectionProperty")
		}
	}

	purego.RegisterLibFunc(&b.cfMachPortCreateRunLoopSource, cfLib, "CFMachPortCreateRunLoopSource")
	purego.RegisterLibFunc(&b.cfMachPortInvalidate, cfLib, "CFMachPortInvalidate")
	purego.RegisterLibFunc(&b.cfRunLoopGetCurrent, cfLib, "CFRunLoopGetCurrent")
	purego.RegisterLibFunc(&b.cfRunLoopAddSource, cfLib, "CFRunLoopAddSource")
	purego.RegisterLibFunc(&b.cfRunLoopRunInMode, cfLib, "CFRunLoopRunInMode")
	purego.RegisterLibFunc(&b.cfRunLoopStop, cfLib, "CFRunLoopStop")
	purego.RegisterLibFunc(&b.cfStringCreateWithCString, cfLib, "CFStringCreateWithCString")
	purego.RegisterLibFunc(&b.cfRelease, cfLib, "CFRelease")

	b.commonModes = derefSymbol(cfLib, "kCFRunLoopCommonModes")
	b.defaultMode = derefSymbol(cfLib, "kCFRunLoopDefaultMode")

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

	// Our own event source: no local-event suppression after we post or warp,
	// so the physical mouse never "freezes" for 250ms.
	b.source = b.cgEventSourceCreate(kCGEventSourceStateCombinedSessionState)
	if b.source != 0 {
		b.cgEventSourceSetSuppressionIntv(b.source, 0)
	}
	if b.cgSetLocalEventsSuppressionIntv != nil {
		b.cgSetLocalEventsSuppressionIntv(0)
	}

	// Let us hide the cursor even while another app is frontmost (Deskflow trick).
	if b.cgsMainConnectionID != nil {
		trueVal := derefSymbol(cfLib, "kCFBooleanTrue")
		key := b.cfStringCreateWithCString(0, "SetsCursorInBackground", kCFStringEncodingUTF8)
		if key != 0 && trueVal != 0 {
			cid := b.cgsMainConnectionID()
			b.cgsSetConnectionProperty(cid, cid, key, trueVal)
			b.cfRelease(key)
		}
	}

	activeDarwinBackend.Store(b)
	return b, nil
}

// derefSymbol reads a global pointer variable (e.g. a CFStringRef constant).
func derefSymbol(lib uintptr, name string) uintptr {
	addr, err := purego.Dlsym(lib, name)
	if err != nil || addr == 0 {
		return 0
	}
	return **(**uintptr)(unsafe.Pointer(&addr))
}

func (b *darwinBackend) ScreenSize() (int, int) {
	return b.width, b.height
}

func (b *darwinBackend) CursorPos() (int32, int32, error) {
	x, y := b.cursorPosF()
	return int32(x), int32(y), nil
}

func (b *darwinBackend) cursorPosF() (float64, float64) {
	ev := b.cgEventCreate(0)
	if ev == 0 {
		return 0, 0
	}
	pt := b.cgEventGetLocation(ev)
	b.cfRelease(ev)
	return pt.X, pt.Y
}

func (b *darwinBackend) emit(ev CapturedEvent) {
	select {
	case b.events <- ev:
	default:
		// Never block the event tap thread: macOS disables slow taps.
	}
}

func (b *darwinBackend) Start(ctx context.Context, onEvent func(CapturedEvent)) error {
	// Dispatch captured events off the tap thread, preserving order.
	go func() {
		for {
			select {
			case <-ctx.Done():
				return
			case ev := <-b.events:
				if onEvent != nil {
					onEvent(ev)
				}
			}
		}
	}()

	ready := make(chan bool, 1)
	go b.runEventTap(ctx, ready)
	if <-ready {
		return nil
	}

	go b.pollLoop(ctx)
	return errors.New("macOS: grant Suture Accessibility and Input Monitoring permission (System Settings → Privacy & Security), then restart Suture; keyboard capture is disabled until then")
}

func (b *darwinBackend) runEventTap(ctx context.Context, ready chan<- bool) {
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()

	tapCallbackOnce.Do(func() {
		tapCallbackPtr = purego.NewCallback(darwinTapCallback)
	})

	tap := b.cgEventTapCreate(kCGHIDEventTap, kCGHeadInsertEventTap, kCGEventTapOptDefault, tapEventMask, tapCallbackPtr, 0)
	if tap == 0 {
		tap = b.cgEventTapCreate(kCGSessionEventTap, kCGHeadInsertEventTap, kCGEventTapOptDefault, tapEventMask, tapCallbackPtr, 0)
	}
	if tap == 0 || b.commonModes == 0 || b.defaultMode == 0 {
		ready <- false
		return
	}
	src := b.cfMachPortCreateRunLoopSource(0, tap, 0)
	if src == 0 {
		b.cfMachPortInvalidate(tap)
		b.cfRelease(tap)
		ready <- false
		return
	}
	rl := b.cfRunLoopGetCurrent()
	b.cfRunLoopAddSource(rl, src, b.commonModes)
	b.cgEventTapEnable(tap, true)
	b.tap.Store(tap)
	ready <- true

	stopped := make(chan struct{})
	go func() {
		select {
		case <-ctx.Done():
			b.cfRunLoopStop(rl)
		case <-stopped:
		}
	}()

	for ctx.Err() == nil {
		b.cfRunLoopRunInMode(b.defaultMode, 0.5, false)
	}
	close(stopped)

	b.tap.Store(0)
	b.cgEventTapEnable(tap, false)
	b.cfMachPortInvalidate(tap)
	b.cfRelease(src)
	b.cfRelease(tap)
}

// darwinTapCallback is the CGEventTapCallBack. Returning 0 swallows the event.
func darwinTapCallback(proxy, typ, event, refcon uintptr) uintptr {
	b := activeDarwinBackend.Load()
	if b == nil || event == 0 {
		return event
	}
	t := uint32(typ)
	if t == kCGEventTapDisabledByTimeout || t == kCGEventTapDisabledByUserInput {
		if tap := b.tap.Load(); tap != 0 {
			b.cgEventTapEnable(tap, true)
		}
		return event
	}
	if b.cgEventGetIntegerValueField(event, kCGEventSourceUserData) == sutureEventMagic {
		return event // our own injected event
	}

	grabbed := b.grabbed.Load()
	switch t {
	case kCGEventMouseMoved, kCGEventLeftMouseDragged, kCGEventRightMouseDragged, kCGEventOtherMouseDragged:
		if grabbed {
			dx := int32(b.cgEventGetIntegerValueField(event, kCGMouseEventDeltaX))
			dy := int32(b.cgEventGetIntegerValueField(event, kCGMouseEventDeltaY))
			if dx != 0 || dy != 0 {
				b.emit(CapturedEvent{Kind: EventMouseDelta, DX: dx, DY: dy})
			}
			return 0
		}
		pt := b.cgEventGetLocation(event)
		b.emit(CapturedEvent{Kind: EventCursorPos, X: int32(pt.X), Y: int32(pt.Y)})
		return event

	case kCGEventLeftMouseDown, kCGEventRightMouseDown, kCGEventOtherMouseDown,
		kCGEventLeftMouseUp, kCGEventRightMouseUp, kCGEventOtherMouseUp:
		down := t == kCGEventLeftMouseDown || t == kCGEventRightMouseDown || t == kCGEventOtherMouseDown
		if !grabbed {
			if down {
				b.emit(CapturedEvent{Kind: EventLocalClick})
			}
			return event
		}
		var btn uint8
		switch t {
		case kCGEventLeftMouseDown, kCGEventLeftMouseUp:
			btn = 1
		case kCGEventRightMouseDown, kCGEventRightMouseUp:
			btn = 3
		default:
			switch b.cgEventGetIntegerValueField(event, kCGMouseEventButtonNumber) {
			case 3:
				btn = 4
			case 4:
				btn = 5
			default:
				btn = 2
			}
		}
		b.emit(CapturedEvent{Kind: EventMouseButton, Button: btn, Down: down})
		return 0

	case kCGEventScrollWheel:
		if !grabbed {
			return event
		}
		// 16.16 fixed-point line deltas; 1 line == one 120-unit wheel notch.
		fy := b.cgEventGetIntegerValueField(event, kCGScrollWheelEventFixedPtDelta1)
		fx := b.cgEventGetIntegerValueField(event, kCGScrollWheelEventFixedPtDelta2)
		dy := int32(fy * 120 / 65536)
		dx := -int32(fx * 120 / 65536)
		if dx != 0 || dy != 0 {
			b.emit(CapturedEvent{Kind: EventMouseWheel, DX: dx, DY: dy})
		}
		return 0

	case kCGEventKeyDown, kCGEventKeyUp, kCGEventFlagsChanged:
		if !grabbed && !b.kbdGrabbed.Load() {
			return event
		}
		kc := uint16(b.cgEventGetIntegerValueField(event, kCGKeyboardEventKeycode))
		flags := b.cgEventGetFlags(event)
		vk, ok := macKeyToVK[kc]
		if !ok {
			return 0
		}
		mods := flagsToMods(flags)
		if t == kCGEventFlagsChanged {
			if kc == 0x39 { // Caps Lock reports a toggle, forward a full press.
				b.emit(CapturedEvent{Kind: EventKey, Key: vk, ScanCode: uint32(kc), Down: true, Modifiers: mods})
				b.emit(CapturedEvent{Kind: EventKey, Key: vk, ScanCode: uint32(kc), Down: false, Modifiers: mods})
				return 0
			}
			down, isMod := modifierDown(kc, flags)
			if !isMod {
				return 0
			}
			b.emit(CapturedEvent{Kind: EventKey, Key: vk, ScanCode: uint32(kc), Down: down, Modifiers: mods})
			return 0
		}
		b.emit(CapturedEvent{Kind: EventKey, Key: vk, ScanCode: uint32(kc), Down: t == kCGEventKeyDown, Modifiers: mods})
		return 0
	}
	return event
}

// modifierDown reports whether the modifier key kc is now pressed.
func modifierDown(kc uint16, flags uint64) (down bool, isModifier bool) {
	var dev, generic uint64
	switch kc {
	case 0x38:
		dev, generic = devLShift, flagShift
	case 0x3C:
		dev, generic = devRShift, flagShift
	case 0x3B:
		dev, generic = devLCtrl, flagControl
	case 0x3E:
		dev, generic = devRCtrl, flagControl
	case 0x3A:
		dev, generic = devLAlt, flagAlternate
	case 0x3D:
		dev, generic = devRAlt, flagAlternate
	case 0x37:
		dev, generic = devLCmd, flagCommand
	case 0x36:
		dev, generic = devRCmd, flagCommand
	default:
		return false, false
	}
	const allDev = devLCtrl | devLShift | devRShift | devLCmd | devRCmd | devLAlt | devRAlt | devRCtrl
	if flags&allDev != 0 {
		return flags&dev != 0, true
	}
	return flags&generic != 0, true
}

func flagsToMods(flags uint64) uint32 {
	var m uint32
	if flags&flagShift != 0 {
		m |= protocol.ModShift
	}
	if flags&flagControl != 0 {
		m |= protocol.ModCtrl
	}
	if flags&flagAlternate != 0 {
		m |= protocol.ModAlt
	}
	if flags&flagCommand != 0 {
		m |= protocol.ModSuper
	}
	if flags&flagAlphaShift != 0 {
		m |= protocol.ModCapsLock
	}
	return m
}

// pollLoop is the fallback used when the event tap cannot be created
// (missing Accessibility permission): edge detection by polling, and grabbed
// mode by warping the cursor back to the center.
func (b *darwinBackend) pollLoop(ctx context.Context) {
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
			x, y, _ := b.CursorPos()
			if b.grabbed.Load() {
				dx := x - int32(b.centerX)
				dy := y - int32(b.centerY)
				if dx != 0 || dy != 0 {
					b.warp(b.centerX, b.centerY)
					b.emit(CapturedEvent{Kind: EventMouseDelta, DX: dx, DY: dy})
				}
				continue
			}
			if x != lastX || y != lastY {
				lastX, lastY = x, y
				b.emit(CapturedEvent{Kind: EventCursorPos, X: x, Y: y})
			}
		}
	}
}

// warp moves the cursor without the 250ms local-event suppression macOS
// normally applies after CGWarpMouseCursorPosition (re-associating right after
// the warp cancels it).
func (b *darwinBackend) warp(x, y float64) {
	b.cgWarpMouseCursorPosition(cgPoint{X: x, Y: y})
	if b.tap.Load() == 0 || !b.grabbed.Load() {
		b.cgAssociateMouse(true)
	}
}

func (b *darwinBackend) SetGrabbed(grabbed bool) error {
	b.mu.Lock()
	defer b.mu.Unlock()
	if grabbed {
		b.grabbed.Store(true)
		if !b.cursorHide {
			b.cgDisplayHideCursor(b.mainDisplay)
			b.cursorHide = true
		}
		if b.tap.Load() != 0 {
			// Freeze the cursor where it left; the tap reports raw deltas.
			b.cgAssociateMouse(false)
		} else {
			b.cgWarpMouseCursorPosition(cgPoint{X: b.centerX, Y: b.centerY})
			b.cgAssociateMouse(true)
		}
		return nil
	}
	b.grabbed.Store(false)
	b.cgAssociateMouse(true)
	if b.cursorHide {
		b.cgDisplayShowCursor(b.mainDisplay)
		b.cursorHide = false
	}
	return nil
}

func (b *darwinBackend) SetKeyboardGrabbed(grabbed bool) error {
	b.kbdGrabbed.Store(grabbed)
	return nil
}

func (b *darwinBackend) WarpCursor(x, y int32) error {
	b.warp(float64(x), float64(y))
	return nil
}

// --- Injection ---

func (b *darwinBackend) post(ev uintptr) {
	if ev == 0 {
		return
	}
	b.cgEventSetIntegerValueField(ev, kCGEventSourceUserData, sutureEventMagic)
	b.cgEventPost(kCGHIDEventTap, ev)
	b.cfRelease(ev)
}

// injectedFlagsLocked returns CGEventFlags for the modifiers we currently hold down.
func (b *darwinBackend) injectedFlagsLocked() uint64 {
	var f uint64
	for k := range b.pressedKeys {
		switch k {
		case protocol.KeyShiftLeft:
			f |= flagShift | devLShift
		case protocol.KeyShiftRight:
			f |= flagShift | devRShift
		case protocol.KeyCtrlLeft:
			f |= flagControl | devLCtrl
		case protocol.KeyCtrlRight:
			f |= flagControl | devRCtrl
		case protocol.KeyAltLeft:
			f |= flagAlternate | devLAlt
		case protocol.KeyAltRight:
			f |= flagAlternate | devRAlt
		case protocol.KeySuperLeft:
			f |= flagCommand | devLCmd
		case protocol.KeySuperRight:
			f |= flagCommand | devRCmd
		}
	}
	return f
}

// injPosLocked returns the position of the injected cursor. Reading the real
// position right after posting a move can return a stale value, so we track
// it ourselves and resync only when idle (the local mouse may have moved).
func (b *darwinBackend) injPosLocked() (float64, float64) {
	if !b.injValid || time.Since(b.lastInjectedAt) > 500*time.Millisecond {
		b.injX, b.injY = b.cursorPosF()
		b.injValid = true
	}
	return b.injX, b.injY
}

func (b *darwinBackend) clamp(x, y float64) (float64, float64) {
	x = min(max(x, 0), float64(b.width-1))
	y = min(max(y, 0), float64(b.height-1))
	return x, y
}

func (b *darwinBackend) InjectMouseMove(x, y int32) error {
	b.mu.Lock()
	defer b.mu.Unlock()
	px, py := b.injPosLocked()
	nx, ny := b.clamp(float64(x), float64(y))
	b.injectMoveLocked(px, py, nx, ny)
	return nil
}

func (b *darwinBackend) InjectMouseRel(dx, dy int32) error {
	b.mu.Lock()
	defer b.mu.Unlock()
	px, py := b.injPosLocked()
	nx, ny := b.clamp(px+float64(dx), py+float64(dy))
	b.injectMoveLocked(px, py, nx, ny)
	return nil
}

func (b *darwinBackend) injectMoveLocked(px, py, nx, ny float64) {
	now := time.Now()
	b.lastInjectedNs.Store(now.UnixNano())
	b.lastInjectedAt = now
	b.injX, b.injY, b.injValid = nx, ny, true

	evType, btn := uint32(kCGEventMouseMoved), uint32(kCGMouseButtonLeft)
	switch {
	case b.heldButtons[1]:
		evType, btn = kCGEventLeftMouseDragged, kCGMouseButtonLeft
	case b.heldButtons[3]:
		evType, btn = kCGEventRightMouseDragged, kCGMouseButtonRight
	case b.heldButtons[2]:
		evType, btn = kCGEventOtherMouseDragged, kCGMouseButtonCenter
	case b.heldButtons[4]:
		evType, btn = kCGEventOtherMouseDragged, 3
	case b.heldButtons[5]:
		evType, btn = kCGEventOtherMouseDragged, 4
	}
	ev := b.cgEventCreateMouseEvent(b.source, evType, cgPoint{X: nx, Y: ny}, btn)
	if ev == 0 {
		return
	}
	b.cgEventSetIntegerValueField(ev, kCGMouseEventDeltaX, int64(nx-px))
	b.cgEventSetIntegerValueField(ev, kCGMouseEventDeltaY, int64(ny-py))
	b.cgEventSetFlags(ev, b.injectedFlagsLocked())
	b.post(ev)
}

func (b *darwinBackend) InjectMouseButton(button uint8, down bool) error {
	b.mu.Lock()
	defer b.mu.Unlock()
	x, y := b.injPosLocked()
	pt := cgPoint{X: x, Y: y}

	var evType, btn uint32
	switch button {
	case 1:
		btn = kCGMouseButtonLeft
		evType = pickType(down, kCGEventLeftMouseDown, kCGEventLeftMouseUp)
	case 3:
		btn = kCGMouseButtonRight
		evType = pickType(down, kCGEventRightMouseDown, kCGEventRightMouseUp)
	case 4:
		btn = 3
		evType = pickType(down, kCGEventOtherMouseDown, kCGEventOtherMouseUp)
	case 5:
		btn = 4
		evType = pickType(down, kCGEventOtherMouseDown, kCGEventOtherMouseUp)
	default:
		button = 2
		btn = kCGMouseButtonCenter
		evType = pickType(down, kCGEventOtherMouseDown, kCGEventOtherMouseUp)
	}
	b.heldButtons[button] = down

	if down {
		now := time.Now()
		if button == b.lastClickBtn && now.Sub(b.lastClickAt) <= doubleClickInterval &&
			abs64(x-b.lastClickX) <= 4 && abs64(y-b.lastClickY) <= 4 {
			b.clickCount++
		} else {
			b.clickCount = 1
		}
		b.lastClickAt, b.lastClickBtn, b.lastClickX, b.lastClickY = now, button, x, y
	}

	ev := b.cgEventCreateMouseEvent(b.source, evType, pt, btn)
	if ev == 0 {
		return nil
	}
	b.cgEventSetIntegerValueField(ev, kCGMouseEventClickState, max(b.clickCount, 1))
	if btn >= kCGMouseButtonCenter {
		b.cgEventSetIntegerValueField(ev, kCGMouseEventButtonNumber, int64(btn))
	}
	b.cgEventSetFlags(ev, b.injectedFlagsLocked())
	b.lastInjectedNs.Store(time.Now().UnixNano())
	b.post(ev)
	return nil
}

func abs64(v float64) float64 {
	if v < 0 {
		return -v
	}
	return v
}

func (b *darwinBackend) InjectMouseWheel(dx, dy int32) error {
	// 120 units == one notch ≈ 30px. macOS' horizontal axis is inverted
	// relative to Windows' (positive = scroll left).
	ev := b.cgEventCreateScrollWheelEvent2(b.source, kCGScrollEventUnitPixel, 2, dy/4, -dx/4, 0)
	if ev != 0 {
		b.mu.Lock()
		b.cgEventSetFlags(ev, b.injectedFlagsLocked())
		b.mu.Unlock()
	}
	b.post(ev)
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
	flags := b.injectedFlagsLocked()
	b.mu.Unlock()

	cgEv := b.cgEventCreateKeyboardEvent(b.source, kc, ev.Down)
	if cgEv != 0 {
		b.cgEventSetFlags(cgEv, flags)
	}
	b.post(cgEv)
	return nil
}

func (b *darwinBackend) ReleaseAllKeys() {
	b.mu.Lock()
	keys := make([]protocol.VirtualKey, 0, len(b.pressedKeys))
	for k := range b.pressedKeys {
		keys = append(keys, k)
	}
	var buttons []uint8
	for i, held := range b.heldButtons {
		if held {
			buttons = append(buttons, uint8(i))
		}
	}
	b.mu.Unlock()
	for _, btn := range buttons {
		_ = b.InjectMouseButton(btn, false)
	}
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
	protocol.KeySuperRight: 0x36, protocol.KeySuperLeft: 0x37,
	protocol.KeyShiftLeft: 0x38, protocol.KeyCapsLock: 0x39,
	protocol.KeyAltLeft: 0x3A, protocol.KeyCtrlLeft: 0x3B,
	protocol.KeyShiftRight: 0x3C, protocol.KeyAltRight: 0x3D, protocol.KeyCtrlRight: 0x3E,
	protocol.KeyF1: 0x7A, protocol.KeyF2: 0x78, protocol.KeyF3: 0x63, protocol.KeyF4: 0x76,
	protocol.KeyF5: 0x60, protocol.KeyF6: 0x61, protocol.KeyF7: 0x62, protocol.KeyF8: 0x64,
	protocol.KeyF9: 0x65, protocol.KeyF10: 0x6D, protocol.KeyF11: 0x67, protocol.KeyF12: 0x6F,
	// PC keys without a Mac equivalent sit where Apple's extended keyboard puts them.
	protocol.KeyPrintScreen: 0x69, // F13
	protocol.KeyScrollLock:  0x6B, // F14
	protocol.KeyPause:       0x71, // F15
	protocol.KeyInsert:      0x72, // Help
	protocol.KeyNumLock:     0x47, // Keypad Clear
	protocol.KeyMenu:        0x6E, // Contextual menu
	protocol.KeyHome:        0x73, protocol.KeyPageUp: 0x74, protocol.KeyDelete: 0x75,
	protocol.KeyEnd: 0x77, protocol.KeyPageDown: 0x79,
	protocol.KeyLeft: 0x7B, protocol.KeyRight: 0x7C, protocol.KeyDown: 0x7D, protocol.KeyUp: 0x7E,
}

var macKeyToVK = func() map[uint16]protocol.VirtualKey {
	m := make(map[uint16]protocol.VirtualKey, len(macKeyMap))
	for vk, kc := range macKeyMap {
		m[kc] = vk
	}
	return m
}()

func pickType(down bool, downType, upType uint32) uint32 {
	if down {
		return downType
	}
	return upType
}
