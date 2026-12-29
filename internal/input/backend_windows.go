//go:build windows

package input

import (
	"context"
	"fmt"
	"runtime"
	"sync"
	"sync/atomic"
	"syscall"
	"unsafe"

	"golang.org/x/sys/windows"

	"github.com/okysu/suture/internal/protocol"
)

var (
	user32                  = windows.NewLazySystemDLL("user32.dll")
	procGetSystemMetrics    = user32.NewProc("GetSystemMetrics")
	procGetCursorPos        = user32.NewProc("GetCursorPos")
	procSetCursorPos        = user32.NewProc("SetCursorPos")
	procSendInput           = user32.NewProc("SendInput")
	procSetWindowsHookExW   = user32.NewProc("SetWindowsHookExW")
	procUnhookWindowsHookEx = user32.NewProc("UnhookWindowsHookEx")
	procCallNextHookEx      = user32.NewProc("CallNextHookEx")
	procGetMessageW                 = user32.NewProc("GetMessageW")
	procTranslateMessage            = user32.NewProc("TranslateMessage")
	procDispatchMessageW            = user32.NewProc("DispatchMessageW")
	procPostThreadMessageW          = user32.NewProc("PostThreadMessageW")
	procCreateWindowExW             = user32.NewProc("CreateWindowExW")
	procDestroyWindow               = user32.NewProc("DestroyWindow")
	procRegisterClassExW            = user32.NewProc("RegisterClassExW")
	procDefWindowProcW              = user32.NewProc("DefWindowProcW")
	procSetWindowPos                = user32.NewProc("SetWindowPos")
	procShowWindow                  = user32.NewProc("ShowWindow")
	procSetLayeredWindowAttributes  = user32.NewProc("SetLayeredWindowAttributes")
	procSetCursor                   = user32.NewProc("SetCursor")
	procMapVirtualKeyW              = user32.NewProc("MapVirtualKeyW")
	procRegisterRawInputDevices     = user32.NewProc("RegisterRawInputDevices")
	procGetRawInputData             = user32.NewProc("GetRawInputData")
	procGetAsyncKeyState            = user32.NewProc("GetAsyncKeyState")
	procSetProcessDpiAwarenessCtx   = user32.NewProc("SetProcessDpiAwarenessContext")
	kernel32                        = windows.NewLazySystemDLL("kernel32.dll")
	procGetCurrentThreadID          = kernel32.NewProc("GetCurrentThreadId")
	procGetCurrentThread            = kernel32.NewProc("GetCurrentThread")
	procSetThreadPriority           = kernel32.NewProc("SetThreadPriority")
	procGetModuleHandleW            = kernel32.NewProc("GetModuleHandleW")
)

const (
	smCXScreen        = 0
	smCYScreen        = 1
	smXVirtualScreen  = 76
	smYVirtualScreen  = 77
	smCXVirtualScreen = 78
	smCYVirtualScreen = 79

	whKeyboardLL = 13
	whMouseLL    = 14

	wmQuit        = 0x0012
	wmSetCursor   = 0x0020
	wmInput       = 0x00FF
	wmUserHide    = 0x0401
	wmUserShow    = 0x0402
	wmKeyDown     = 0x0100

	wsPopup        = 0x80000000
	wsExTopmost    = 0x00000008
	wsExToolWindow = 0x00000080
	wsExLayered    = 0x00080000
	wsExNoActivate = 0x08000000
	lwaAlpha       = 0x00000002
	swHide         = 0
	swpNoActivate  = 0x0010
	swpShowWindow  = 0x0040
	hwndTopmost    = ^uintptr(0) // (HWND)-1

	ridInput             = 0x10000003
	ridevInputSink       = 0x00000100
	rimTypeMouse         = 0
	rawMouseMoveAbsolute = 0x0001
	rawMouseVirtualDesk  = 0x0002

	threadPriorityHighest = 2

	hwndMessage          = ^uintptr(2) // (HWND)-3
	wmKeyUp       = 0x0101
	wmSysKeyDown  = 0x0104
	wmSysKeyUp    = 0x0105
	wmMouseMove   = 0x0200
	wmLButtonDown = 0x0201
	wmLButtonUp   = 0x0202
	wmRButtonDown = 0x0204
	wmRButtonUp   = 0x0205
	wmMButtonDown = 0x0207
	wmMButtonUp   = 0x0208
	wmMouseWheel  = 0x020A
	wmXButtonDown = 0x020B
	wmXButtonUp   = 0x020C
	wmMouseHWheel = 0x020E

	inputMouse    = 0
	inputKeyboard = 1

	mouseEventfMove        = 0x0001
	mouseEventfLeftDown    = 0x0002
	mouseEventfLeftUp      = 0x0004
	mouseEventfRightDown   = 0x0008
	mouseEventfRightUp     = 0x0010
	mouseEventfMiddleDown  = 0x0020
	mouseEventfMiddleUp    = 0x0040
	mouseEventfXDown       = 0x0080
	mouseEventfXUp         = 0x0100
	mouseEventfWheel       = 0x0800
	mouseEventfHWheel      = 0x1000
	mouseEventfVirtualDesk = 0x4000
	mouseEventfAbsolute    = 0x8000

	keyEventfExtendedKey = 0x0001
	keyEventfKeyUp       = 0x0002

	llmhfInjected = 0x00000001
	llkhfInjected = 0x00000010
)

type point struct {
	X, Y int32
}

type msLLHookStruct struct {
	Pt          point
	MouseData   uint32
	Flags       uint32
	Time        uint32
	DwExtraInfo uintptr
}

type kbdLLHookStruct struct {
	VkCode      uint32
	ScanCode    uint32
	Flags       uint32
	Time        uint32
	DwExtraInfo uintptr
}

type mouseInput struct {
	DX          int32
	DY          int32
	MouseData   uint32
	DwFlags     uint32
	Time        uint32
	DwExtraInfo uintptr
}

type keybdInput struct {
	WVk         uint16
	WScan       uint16
	DwFlags     uint32
	Time        uint32
	DwExtraInfo uintptr
}

type winInput struct {
	Type uint32
	_    uint32 // 64-bit alignment padding before union
	Ki   keybdInput
	_    [8]byte // pad to sizeof(MOUSEINPUT) / union size
}

type winMouseInput struct {
	Type uint32
	_    uint32
	Mi   mouseInput
}

type winMsg struct {
	Hwnd    uintptr
	Message uint32
	WParam  uintptr
	LParam  uintptr
	Time    uint32
	Pt      point
}

type wndClassExW struct {
	Size       uint32
	Style      uint32
	WndProc    uintptr
	ClsExtra   int32
	WndExtra   int32
	Instance   uintptr
	Icon       uintptr
	Cursor     uintptr
	Background uintptr
	MenuName   *uint16
	ClassName  *uint16
	IconSm     uintptr
}

type rawInputDevice struct {
	UsagePage uint16
	Usage     uint16
	Flags     uint32
	Target    uintptr
}

type rawInputHeader struct {
	Type   uint32
	Size   uint32
	Device uintptr
	WParam uintptr
}

type rawMouse struct {
	Flags            uint16
	_                uint16
	Buttons          uint32
	RawButtons       uint32
	LastX            int32
	LastY            int32
	ExtraInformation uint32
}

type rawInputMouse struct {
	Header rawInputHeader
	Mouse  rawMouse
}

var activeWinBackend atomic.Pointer[windowsBackend]

// winScreen is the virtual desktop: all displays together.
type winScreen struct {
	originX, originY int32
	width, height    int32
}

func (s winScreen) center() (x, y int32) {
	return s.originX + s.width/2, s.originY + s.height/2
}

type windowsBackend struct {
	mu           sync.Mutex
	screen       atomic.Pointer[winScreen]
	grabbed      atomic.Bool
	kbdGrabbed   atomic.Bool
	hookThreadID uint32
	hideHwnd     uintptr
	pressedKeys  map[protocol.VirtualKey]bool
	heldButtons  map[uint8]bool // injected and still down
	events       *eventQueue
	onStatus     func(error)

	// Used on the hook thread only. What was pressed before the grab has to be
	// released here too, or it stays pressed for Windows.
	passedButtons [6]bool
	passedKeys    [256]bool
	rawInput      bool // WM_INPUT reports motion while grabbed
}

// NewBackend creates the pure-Go Windows Win32 input backend.
func NewBackend() (Backend, error) {
	// Enable Per-Monitor-V2 DPI awareness so GetSystemMetrics / SetCursorPos / SendInput
	// use exact physical pixels across mixed-DPI monitors.
	if procSetProcessDpiAwarenessCtx.Find() == nil {
		const dpiAwarenessContextPerMonitorAwareV2 = ^uintptr(3) // (DPI_AWARENESS_CONTEXT)-4
		_, _, _ = procSetProcessDpiAwarenessCtx.Call(dpiAwarenessContextPerMonitorAwareV2)
	}

	b := &windowsBackend{
		pressedKeys: make(map[protocol.VirtualKey]bool),
		heldButtons: make(map[uint8]bool),
		events:      newEventQueue(),
	}
	b.ScreenSize()
	return b, nil
}

func systemMetric(index uintptr) int32 {
	v, _, _ := procGetSystemMetrics.Call(index)
	return int32(v)
}

func (b *windowsBackend) ScreenSize() (int, int) {
	s := winScreen{
		originX: systemMetric(smXVirtualScreen),
		originY: systemMetric(smYVirtualScreen),
		width:   systemMetric(smCXVirtualScreen),
		height:  systemMetric(smCYVirtualScreen),
	}
	if s.width <= 0 || s.height <= 0 {
		if old := b.screen.Load(); old != nil {
			return int(old.width), int(old.height)
		}
		s.width, s.height = 1920, 1080
	}
	b.screen.Store(&s)
	return int(s.width), int(s.height)
}

// SetStatusFunc sets what is told whether local input can be captured.
func (b *windowsBackend) SetStatusFunc(fn func(error)) {
	b.mu.Lock()
	b.onStatus = fn
	b.mu.Unlock()
}

func (b *windowsBackend) report(err error) {
	b.mu.Lock()
	fn := b.onStatus
	b.mu.Unlock()
	if fn != nil {
		go fn(err)
	}
}

func (b *windowsBackend) CursorPos() (int32, int32, error) {
	var pt point
	r, _, err := procGetCursorPos.Call(uintptr(unsafe.Pointer(&pt)))
	if r == 0 {
		return 0, 0, err
	}
	s := b.screen.Load()
	return pt.X - s.originX, pt.Y - s.originY, nil
}

func (b *windowsBackend) Start(ctx context.Context, onEvent func(CapturedEvent)) error {
	activeWinBackend.Store(b)

	// Dispatch hook events asynchronously so WH_MOUSE_LL / WH_KEYBOARD_LL callbacks
	// return immediately and never block or call SetCursorPos re-entrantly.
	go b.events.run(ctx, onEvent)

	go b.runHookThread(ctx)
	return nil
}

func (b *windowsBackend) emit(ev CapturedEvent) {
	b.events.push(ev)
}

func cursorHideWndProc(hwnd uintptr, msg uint32, wParam, lParam uintptr) uintptr {
	if msg == wmSetCursor {
		procSetCursor.Call(0)
		return 1
	}
	ret, _, _ := procDefWindowProcW.Call(hwnd, uintptr(msg), wParam, lParam)
	return ret
}

func (b *windowsBackend) runHookThread(ctx context.Context) {
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()

	tid, _, _ := procGetCurrentThreadID.Call()
	hInst, _, _ := procGetModuleHandleW.Call(0)
	// Windows waits for the hooks below on every mouse event, and skips or
	// removes hooks that answer late, for instance while the CPU is busy.
	if th, _, _ := procGetCurrentThread.Call(); th != 0 {
		procSetThreadPriority.Call(th, threadPriorityHighest)
	}
	b.mu.Lock()
	b.hookThreadID = uint32(tid)
	b.mu.Unlock()

	className, _ := syscall.UTF16PtrFromString("STATIC")
	hwnd, _, _ := procCreateWindowExW.Call(
		0, uintptr(unsafe.Pointer(className)), 0, 0,
		0, 0, 0, 0, hwndMessage, 0, 0, 0,
	)
	rawInput := false
	if hwnd != 0 {
		rid := rawInputDevice{
			UsagePage: 0x01,
			Usage:     0x02,
			Flags:     ridevInputSink,
			Target:    hwnd,
		}
		ok, _, _ := procRegisterRawInputDevices.Call(uintptr(unsafe.Pointer(&rid)), 1, unsafe.Sizeof(rid))
		rawInput = ok != 0
	}
	b.rawInput = rawInput
	absolute := absMotion{}
	centerX, centerY := b.screen.Load().center()

	// Register & create a 4x4 alpha=1 topmost cursor-hiding window on this thread.
	hideClass, _ := syscall.UTF16PtrFromString("SutureCursorHide")
	wc := wndClassExW{
		Size:      uint32(unsafe.Sizeof(wndClassExW{})),
		WndProc:   syscall.NewCallback(cursorHideWndProc),
		Instance:  hInst,
		ClassName: hideClass,
	}
	procRegisterClassExW.Call(uintptr(unsafe.Pointer(&wc)))
	hideHwnd, _, _ := procCreateWindowExW.Call(
		wsExTopmost|wsExToolWindow|wsExLayered|wsExNoActivate,
		uintptr(unsafe.Pointer(hideClass)),
		0,
		wsPopup,
		uintptr(centerX-2), uintptr(centerY-2), 4, 4,
		0, 0, hInst, 0,
	)
	if hideHwnd != 0 {
		procSetLayeredWindowAttributes.Call(hideHwnd, 0, 1, lwaAlpha)
		b.mu.Lock()
		b.hideHwnd = hideHwnd
		b.mu.Unlock()
	}

	mouseCB := syscall.NewCallback(winMouseHookProc)
	kbdCB := syscall.NewCallback(winKeyboardHookProc)

	hMouse, _, mouseErr := procSetWindowsHookExW.Call(whMouseLL, mouseCB, 0, 0)
	hKbd, _, kbdErr := procSetWindowsHookExW.Call(whKeyboardLL, kbdCB, 0, 0)
	switch {
	case hMouse == 0:
		b.report(fmt.Errorf("Windows refused the mouse hook: %w", mouseErr))
	case hKbd == 0:
		b.report(fmt.Errorf("Windows refused the keyboard hook: %w", kbdErr))
	default:
		b.report(nil)
	}

	go func() {
		<-ctx.Done()
		procPostThreadMessageW.Call(uintptr(tid), wmQuit, 0, 0)
	}()

	var msg winMsg
	for {
		ret, _, _ := procGetMessageW.Call(uintptr(unsafe.Pointer(&msg)), 0, 0, 0)
		if int32(ret) <= 0 {
			break
		}
		switch msg.Message {
		case wmUserHide:
			clear(absolute)
			// The pointer may be back already: then it must not be moved.
			if hideHwnd != 0 && b.grabbed.Load() {
				centerX, centerY := b.screen.Load().center()
				procSetWindowPos.Call(
					hideHwnd, hwndTopmost,
					uintptr(centerX-2), uintptr(centerY-2), 4, 4,
					swpNoActivate|swpShowWindow,
				)
				procSetCursorPos.Call(uintptr(centerX), uintptr(centerY))
			}
		case wmUserShow:
			if hideHwnd != 0 && !b.grabbed.Load() {
				procShowWindow.Call(hideHwnd, swHide)
			}
		case wmInput:
			if b.grabbed.Load() {
				var raw rawInputMouse
				sz := uint32(unsafe.Sizeof(raw))
				n, _, _ := procGetRawInputData.Call(
					msg.LParam,
					ridInput,
					uintptr(unsafe.Pointer(&raw)),
					uintptr(unsafe.Pointer(&sz)),
					unsafe.Sizeof(raw.Header),
				)
				if int32(n) > 0 && raw.Header.Type == rimTypeMouse {
					dx, dy := raw.Mouse.LastX, raw.Mouse.LastY
					if raw.Mouse.Flags&rawMouseMoveAbsolute != 0 {
						// 0 to 65535 across the primary display or all of them.
						w, h := systemMetric(smCXScreen), systemMetric(smCYScreen)
						if raw.Mouse.Flags&rawMouseVirtualDesk != 0 {
							s := b.screen.Load()
							w, h = s.width, s.height
						}
						dx, dy = absolute.move(raw.Header.Device,
							int32(int64(dx)*int64(w)/65535), int32(int64(dy)*int64(h)/65535))
					}
					if dx != 0 || dy != 0 {
						b.emit(CapturedEvent{Kind: EventMouseDelta, DX: dx, DY: dy})
					}
				}
			}
		}
		procTranslateMessage.Call(uintptr(unsafe.Pointer(&msg)))
		procDispatchMessageW.Call(uintptr(unsafe.Pointer(&msg)))
	}

	if hMouse != 0 {
		procUnhookWindowsHookEx.Call(hMouse)
	}
	if hKbd != 0 {
		procUnhookWindowsHookEx.Call(hKbd)
	}
	if hideHwnd != 0 {
		procDestroyWindow.Call(hideHwnd)
	}
	if hwnd != 0 {
		procDestroyWindow.Call(hwnd)
	}
}

func winMouseHookProc(nCode int, wParam uintptr, lParam uintptr) uintptr {
	b := activeWinBackend.Load()
	if nCode >= 0 && b != nil {
		info := (*msLLHookStruct)(unsafe.Pointer(lParam))
		if info.Flags&llmhfInjected == 0 && b.handleMouse(wParam, info) {
			return 1
		}
	}
	ret, _, _ := procCallNextHookEx.Call(0, uintptr(nCode), wParam, lParam)
	return ret
}

// handleMouse takes a mouse message of the local hardware and reports whether
// to keep it from Windows.
func (b *windowsBackend) handleMouse(msg uintptr, info *msLLHookStruct) (swallow bool) {
	grabbed := b.grabbed.Load()
	if btn, down := winHookButton(msg, info); btn != 0 {
		if !grabbed {
			b.passedButtons[btn] = down
			if down && btn <= 3 {
				b.emit(CapturedEvent{Kind: EventLocalClick})
			}
			return false
		}
		if !down && b.passedButtons[btn] {
			b.passedButtons[btn] = false
			return false
		}
		b.emit(CapturedEvent{Kind: EventMouseButton, Button: btn, Down: down})
		return true
	}
	if msg == wmMouseMove && !grabbed {
		s := b.screen.Load()
		b.emit(CapturedEvent{
			Kind: EventCursorPos,
			X:    info.Pt.X - s.originX,
			Y:    info.Pt.Y - s.originY,
			Held: winButtonHeld(),
		})
		return false
	}
	if !grabbed {
		return false
	}
	// Grabbed: suppress local OS mouse movement (WM_INPUT delivers exact
	// zero-drift hardware deltas) and forward the scroll wheel.
	switch msg {
	case wmMouseMove:
		if !b.rawInput { // the pointer stays put, so this is where it wanted to go
			var pt point
			if r, _, _ := procGetCursorPos.Call(uintptr(unsafe.Pointer(&pt))); r != 0 && info.Pt != pt {
				b.emit(CapturedEvent{Kind: EventMouseDelta, DX: info.Pt.X - pt.X, DY: info.Pt.Y - pt.Y})
			}
		}
	case wmMouseWheel:
		b.emit(CapturedEvent{Kind: EventMouseWheel, DY: int32(int16(info.MouseData >> 16))})
	case wmMouseHWheel:
		b.emit(CapturedEvent{Kind: EventMouseWheel, DX: int32(int16(info.MouseData >> 16))})
	default:
		return false
	}
	return true
}

// winButtonHeld reports whether any mouse button is down.
func winButtonHeld() bool {
	for _, vk := range [...]uintptr{0x01, 0x02, 0x04, 0x05, 0x06} {
		if r, _, _ := procGetAsyncKeyState.Call(vk); r&0x8000 != 0 {
			return true
		}
	}
	return false
}

// winHookButton tells which button a mouse message is about; 0 for none.
func winHookButton(msg uintptr, info *msLLHookStruct) (button uint8, down bool) {
	switch msg {
	case wmLButtonDown, wmLButtonUp:
		return 1, msg == wmLButtonDown
	case wmMButtonDown, wmMButtonUp:
		return 2, msg == wmMButtonDown
	case wmRButtonDown, wmRButtonUp:
		return 3, msg == wmRButtonDown
	case wmXButtonDown, wmXButtonUp:
		if info.MouseData>>16 == 2 {
			return 5, msg == wmXButtonDown
		}
		return 4, msg == wmXButtonDown
	}
	return 0, false
}

func winKeyboardHookProc(nCode int, wParam uintptr, lParam uintptr) uintptr {
	b := activeWinBackend.Load()
	if nCode >= 0 && b != nil {
		info := (*kbdLLHookStruct)(unsafe.Pointer(lParam))
		if info.Flags&llkhfInjected == 0 {
			down := wParam == wmKeyDown || wParam == wmSysKeyDown
			key := info.VkCode & 0xFF
			if !b.grabbed.Load() && !b.kbdGrabbed.Load() {
				b.passedKeys[key] = down
				ret, _, _ := procCallNextHookEx.Call(0, uintptr(nCode), wParam, lParam)
				return ret
			}
			vk := protocol.FromWindowsVK(uint16(info.VkCode))
			b.emit(CapturedEvent{
				Kind:     EventKey,
				Key:      vk,
				ScanCode: info.ScanCode,
				Down:     down,
			})
			if down || !b.passedKeys[key] {
				return 1
			}
			b.passedKeys[key] = false
		}
	}
	ret, _, _ := procCallNextHookEx.Call(0, uintptr(nCode), wParam, lParam)
	return ret
}

func (b *windowsBackend) SetGrabbed(grabbed bool) error {
	b.mu.Lock()
	tid := b.hookThreadID
	b.mu.Unlock()

	if grabbed {
		b.grabbed.Store(true)
		b.kbdGrabbed.Store(true)
		if tid != 0 {
			procPostThreadMessageW.Call(uintptr(tid), wmUserHide, 0, 0)
		}
	} else {
		b.grabbed.Store(false)
		b.kbdGrabbed.Store(false)
		if tid != 0 {
			procPostThreadMessageW.Call(uintptr(tid), wmUserShow, 0, 0)
		}
	}
	return nil
}

func (b *windowsBackend) SetKeyboardGrabbed(grabbed bool) error {
	if b.grabbed.Load() {
		return nil
	}
	b.kbdGrabbed.Store(grabbed)
	return nil
}

func (b *windowsBackend) WarpCursor(x, y int32) error {
	s := b.screen.Load()
	procSetCursorPos.Call(uintptr(s.originX+x), uintptr(s.originY+y))
	return nil
}

func (b *windowsBackend) InjectMouseMove(x, y int32) error {
	// Use both SetCursorPos (exact physical pixel placement) and a zero-delta
	// SendInput(MOUSEEVENTF_MOVE) to wake/show the hardware cursor on Windows
	// even if no physical mouse is attached or cursor was auto-hidden.
	s := b.screen.Load()
	procSetCursorPos.Call(uintptr(s.originX+x), uintptr(s.originY+y))

	absX := int32((int64(x) * 65535) / int64(max(1, s.width-1)))
	absY := int32((int64(y) * 65535) / int64(max(1, s.height-1)))
	in := winMouseInput{
		Type: inputMouse,
		Mi: mouseInput{
			DX:      absX,
			DY:      absY,
			DwFlags: mouseEventfMove | mouseEventfAbsolute | mouseEventfVirtualDesk,
		},
	}
	procSendInput.Call(1, uintptr(unsafe.Pointer(&in)), unsafe.Sizeof(in))
	return nil
}

func (b *windowsBackend) InjectMouseRel(dx, dy int32) error {
	in := winMouseInput{
		Type: inputMouse,
		Mi: mouseInput{
			DX:      dx,
			DY:      dy,
			DwFlags: mouseEventfMove,
		},
	}
	procSendInput.Call(1, uintptr(unsafe.Pointer(&in)), unsafe.Sizeof(in))
	return nil
}

func (b *windowsBackend) InjectMouseButton(button uint8, down bool) error {
	b.mu.Lock()
	if down {
		b.heldButtons[button] = true
	} else {
		delete(b.heldButtons, button)
	}
	b.mu.Unlock()
	var flags, data uint32
	switch button {
	case 1:
		if down {
			flags = mouseEventfLeftDown
		} else {
			flags = mouseEventfLeftUp
		}
	case 2:
		if down {
			flags = mouseEventfMiddleDown
		} else {
			flags = mouseEventfMiddleUp
		}
	case 3:
		if down {
			flags = mouseEventfRightDown
		} else {
			flags = mouseEventfRightUp
		}
	case 4:
		data = 1
		if down {
			flags = mouseEventfXDown
		} else {
			flags = mouseEventfXUp
		}
	case 5:
		data = 2
		if down {
			flags = mouseEventfXDown
		} else {
			flags = mouseEventfXUp
		}
	default:
		return nil
	}
	in := winMouseInput{
		Type: inputMouse,
		Mi:   mouseInput{MouseData: data, DwFlags: flags},
	}
	procSendInput.Call(1, uintptr(unsafe.Pointer(&in)), unsafe.Sizeof(in))
	return nil
}

func (b *windowsBackend) InjectMouseWheel(dx, dy int32) error {
	if dy != 0 {
		in := winMouseInput{
			Type: inputMouse,
			Mi:   mouseInput{MouseData: uint32(dy), DwFlags: mouseEventfWheel},
		}
		procSendInput.Call(1, uintptr(unsafe.Pointer(&in)), unsafe.Sizeof(in))
	}
	if dx != 0 {
		in := winMouseInput{
			Type: inputMouse,
			Mi:   mouseInput{MouseData: uint32(dx), DwFlags: mouseEventfHWheel},
		}
		procSendInput.Call(1, uintptr(unsafe.Pointer(&in)), unsafe.Sizeof(in))
	}
	return nil
}

func isWindowsExtendedKey(k protocol.VirtualKey) bool {
	switch k {
	case protocol.KeyInsert, protocol.KeyDelete, protocol.KeyHome, protocol.KeyEnd,
		protocol.KeyPageUp, protocol.KeyPageDown,
		protocol.KeyLeft, protocol.KeyUp, protocol.KeyRight, protocol.KeyDown,
		protocol.KeyCtrlRight, protocol.KeyAltRight,
		protocol.KeySuperLeft, protocol.KeySuperRight,
		protocol.KeyPrintScreen, protocol.KeyMenu:
		return true
	}
	return false
}

func (b *windowsBackend) InjectKey(ev protocol.KeyEvent) error {
	vk := protocol.ToWindowsVK(ev.Key)
	if vk == 0 {
		return nil
	}
	b.mu.Lock()
	if ev.Down {
		b.pressedKeys[ev.Key] = true
	} else {
		delete(b.pressedKeys, ev.Key)
	}
	b.mu.Unlock()

	var flags uint32
	if isWindowsExtendedKey(ev.Key) {
		flags |= keyEventfExtendedKey
	}
	if !ev.Down {
		flags |= keyEventfKeyUp
	}
	scan, _, _ := procMapVirtualKeyW.Call(uintptr(vk), 0)
	in := winInput{
		Type: inputKeyboard,
		Ki:   keybdInput{WVk: vk, WScan: uint16(scan), DwFlags: flags},
	}
	r, _, callErr := procSendInput.Call(1, uintptr(unsafe.Pointer(&in)), unsafe.Sizeof(in))
	if r == 0 {
		return fmt.Errorf("input/windows: SendInput(key vk=0x%x) failed: %v", vk, callErr)
	}
	return nil
}

func (b *windowsBackend) ReleaseAllKeys() {
	b.mu.Lock()
	keys := make([]protocol.VirtualKey, 0, len(b.pressedKeys))
	for k := range b.pressedKeys {
		keys = append(keys, k)
	}
	b.pressedKeys = make(map[protocol.VirtualKey]bool)
	buttons := make([]uint8, 0, len(b.heldButtons))
	for btn := range b.heldButtons {
		buttons = append(buttons, btn)
	}
	b.mu.Unlock()
	for _, btn := range buttons {
		_ = b.InjectMouseButton(btn, false)
	}
	for _, k := range keys {
		_ = b.InjectKey(protocol.KeyEvent{Key: k, Down: false})
	}
}

func (b *windowsBackend) Close() error {
	b.grabbed.Store(false)
	b.mu.Lock()
	tid := b.hookThreadID
	b.mu.Unlock()
	if tid != 0 {
		procPostThreadMessageW.Call(uintptr(tid), wmQuit, 0, 0)
	}
	return nil
}
