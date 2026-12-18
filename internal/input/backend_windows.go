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
	procSetProcessDpiAwarenessCtx   = user32.NewProc("SetProcessDpiAwarenessContext")
	kernel32                        = windows.NewLazySystemDLL("kernel32.dll")
	procGetCurrentThreadID          = kernel32.NewProc("GetCurrentThreadId")
	procGetModuleHandleW            = kernel32.NewProc("GetModuleHandleW")
)

const (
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

type windowsBackend struct {
	mu           sync.Mutex
	originX      int32
	originY      int32
	width        int
	height       int
	centerX      int32
	centerY      int32
	anchorX      atomic.Int32
	anchorY      atomic.Int32
	anchorReady  atomic.Bool
	grabbed      atomic.Bool
	kbdGrabbed   atomic.Bool
	hookThreadID uint32
	hideHwnd     uintptr
	pressedKeys  map[protocol.VirtualKey]bool
	eventCh      chan CapturedEvent
	onEvent      func(CapturedEvent)
}

// NewBackend creates the pure-Go Windows Win32 input backend.
func NewBackend() (Backend, error) {
	// Enable Per-Monitor-V2 DPI awareness so GetSystemMetrics / SetCursorPos / SendInput
	// use exact physical pixels across mixed-DPI monitors.
	if procSetProcessDpiAwarenessCtx.Find() == nil {
		const dpiAwarenessContextPerMonitorAwareV2 = ^uintptr(3) // (DPI_AWARENESS_CONTEXT)-4
		_, _, _ = procSetProcessDpiAwarenessCtx.Call(dpiAwarenessContextPerMonitorAwareV2)
	}

	ox, _, _ := procGetSystemMetrics.Call(smXVirtualScreen)
	oy, _, _ := procGetSystemMetrics.Call(smYVirtualScreen)
	w, _, _ := procGetSystemMetrics.Call(smCXVirtualScreen)
	h, _, _ := procGetSystemMetrics.Call(smCYVirtualScreen)
	if w == 0 {
		w = 1920
	}
	if h == 0 {
		h = 1080
	}
	return &windowsBackend{
		originX:     int32(ox),
		originY:     int32(oy),
		width:       int(w),
		height:      int(h),
		centerX:     int32(ox) + int32(w)/2,
		centerY:     int32(oy) + int32(h)/2,
		pressedKeys: make(map[protocol.VirtualKey]bool),
		eventCh:     make(chan CapturedEvent, 256),
	}, nil
}

func (b *windowsBackend) ScreenSize() (int, int) {
	return b.width, b.height
}

func (b *windowsBackend) CursorPos() (int32, int32, error) {
	var pt point
	r, _, err := procGetCursorPos.Call(uintptr(unsafe.Pointer(&pt)))
	if r == 0 {
		return 0, 0, err
	}
	return pt.X - b.originX, pt.Y - b.originY, nil
}

func (b *windowsBackend) Start(ctx context.Context, onEvent func(CapturedEvent)) error {
	b.mu.Lock()
	b.onEvent = onEvent
	b.mu.Unlock()
	activeWinBackend.Store(b)

	// Dispatch hook events asynchronously so WH_MOUSE_LL / WH_KEYBOARD_LL callbacks
	// return immediately and never block or call SetCursorPos re-entrantly.
	go func() {
		for {
			select {
			case <-ctx.Done():
				return
			case ev := <-b.eventCh:
				if onEvent != nil {
					onEvent(ev)
				}
			}
		}
	}()

	go b.runHookThread(ctx)
	return nil
}

func (b *windowsBackend) emit(ev CapturedEvent) {
	select {
	case b.eventCh <- ev:
	default:
	}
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
	b.mu.Lock()
	b.hookThreadID = uint32(tid)
	b.mu.Unlock()

	className, _ := syscall.UTF16PtrFromString("STATIC")
	hwnd, _, _ := procCreateWindowExW.Call(
		0, uintptr(unsafe.Pointer(className)), 0, 0,
		0, 0, 0, 0, hwndMessage, 0, 0, 0,
	)
	if hwnd != 0 {
		rid := rawInputDevice{
			UsagePage: 0x01,
			Usage:     0x02,
			Flags:     ridevInputSink,
			Target:    hwnd,
		}
		procRegisterRawInputDevices.Call(uintptr(unsafe.Pointer(&rid)), 1, unsafe.Sizeof(rid))
	}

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
		uintptr(b.centerX-2), uintptr(b.centerY-2), 4, 4,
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

	hMouse, _, _ := procSetWindowsHookExW.Call(whMouseLL, mouseCB, 0, 0)
	hKbd, _, _ := procSetWindowsHookExW.Call(whKeyboardLL, kbdCB, 0, 0)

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
			if hideHwnd != 0 {
				procSetWindowPos.Call(
					hideHwnd, hwndTopmost,
					uintptr(b.centerX-2), uintptr(b.centerY-2), 4, 4,
					swpNoActivate|swpShowWindow,
				)
				procSetCursorPos.Call(uintptr(b.centerX), uintptr(b.centerY))
			}
		case wmUserShow:
			if hideHwnd != 0 {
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
					if raw.Mouse.Flags&rawMouseMoveAbsolute == 0 {
						dx := raw.Mouse.LastX
						dy := raw.Mouse.LastY
						if dx != 0 || dy != 0 {
							b.emit(CapturedEvent{Kind: EventMouseDelta, DX: dx, DY: dy})
						}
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
		if info.Flags&llmhfInjected == 0 {
			if !b.grabbed.Load() {
				switch wParam {
				case wmMouseMove:
					b.emit(CapturedEvent{
						Kind: EventCursorPos,
						X:    info.Pt.X - b.originX,
						Y:    info.Pt.Y - b.originY,
					})
				case wmLButtonDown, wmRButtonDown, wmMButtonDown:
					b.emit(CapturedEvent{Kind: EventLocalClick})
				}
			} else {
				// Grabbed: suppress local OS mouse movement (WM_INPUT delivers exact
				// zero-drift hardware deltas) and forward buttons & scroll wheel.
				switch wParam {
				case wmMouseMove:
					return 1
				case wmLButtonDown:
					b.emit(CapturedEvent{Kind: EventMouseButton, Button: 1, Down: true})
					return 1
				case wmLButtonUp:
					b.emit(CapturedEvent{Kind: EventMouseButton, Button: 1, Down: false})
					return 1
				case wmMButtonDown:
					b.emit(CapturedEvent{Kind: EventMouseButton, Button: 2, Down: true})
					return 1
				case wmMButtonUp:
					b.emit(CapturedEvent{Kind: EventMouseButton, Button: 2, Down: false})
					return 1
				case wmRButtonDown:
					b.emit(CapturedEvent{Kind: EventMouseButton, Button: 3, Down: true})
					return 1
				case wmRButtonUp:
					b.emit(CapturedEvent{Kind: EventMouseButton, Button: 3, Down: false})
					return 1
				case wmXButtonDown:
					btn := uint8(4)
					if (info.MouseData >> 16) == 2 {
						btn = 5
					}
					b.emit(CapturedEvent{Kind: EventMouseButton, Button: btn, Down: true})
					return 1
				case wmXButtonUp:
					btn := uint8(4)
					if (info.MouseData >> 16) == 2 {
						btn = 5
					}
					b.emit(CapturedEvent{Kind: EventMouseButton, Button: btn, Down: false})
					return 1
				case wmMouseWheel:
					delta := int32(int16(info.MouseData >> 16))
					b.emit(CapturedEvent{Kind: EventMouseWheel, DY: delta})
					return 1
				case wmMouseHWheel:
					delta := int32(int16(info.MouseData >> 16))
					b.emit(CapturedEvent{Kind: EventMouseWheel, DX: delta})
					return 1
				}
			}
		}
	}
	ret, _, _ := procCallNextHookEx.Call(0, uintptr(nCode), wParam, lParam)
	return ret
}

func winKeyboardHookProc(nCode int, wParam uintptr, lParam uintptr) uintptr {
	b := activeWinBackend.Load()
	if nCode >= 0 && b != nil && (b.grabbed.Load() || b.kbdGrabbed.Load()) {
		info := (*kbdLLHookStruct)(unsafe.Pointer(lParam))
		if info.Flags&llkhfInjected == 0 {
			down := wParam == wmKeyDown || wParam == wmSysKeyDown
			vk := protocol.FromWindowsVK(uint16(info.VkCode))
			b.emit(CapturedEvent{
				Kind:     EventKey,
				Key:      vk,
				ScanCode: info.ScanCode,
				Down:     down,
			})
			return 1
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
	procSetCursorPos.Call(uintptr(b.originX+x), uintptr(b.originY+y))
	return nil
}

func (b *windowsBackend) InjectMouseMove(x, y int32) error {
	// Use both SetCursorPos (exact physical pixel placement) and a zero-delta
	// SendInput(MOUSEEVENTF_MOVE) to wake/show the hardware cursor on Windows
	// even if no physical mouse is attached or cursor was auto-hidden.
	procSetCursorPos.Call(uintptr(b.originX+x), uintptr(b.originY+y))

	absX := int32((int64(x) * 65535) / int64(max(1, b.width-1)))
	absY := int32((int64(y) * 65535) / int64(max(1, b.height-1)))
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
	b.mu.Unlock()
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
