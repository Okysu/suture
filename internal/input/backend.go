package input

import (
	"context"

	"github.com/okysu/suture/internal/protocol"
)

// EventKind categorizes local captured input events emitted by a Host backend.
type EventKind int

const (
	EventCursorPos EventKind = iota // Local cursor position update (when not grabbed)
	EventMouseDelta                 // Relative mouse delta (when grabbed for remote screen)
	EventMouseButton
	EventMouseWheel
	EventKey
	EventLocalClick // Real physical mouse click on the local screen (updates global focus)
)

// CapturedEvent represents a single input event read from the local OS.
type CapturedEvent struct {
	Kind      EventKind
	X, Y      int32
	DX, DY    int32
	Button    uint8
	Down      bool
	Key       protocol.VirtualKey
	ScanCode  uint32
	Modifiers uint32
	Held      bool // With EventCursorPos: a mouse button is down, so this is a drag
}

// Backend abstracts OS-specific screen geometry, cursor monitoring, input
// capture (grabbing local mouse/keyboard when controlling a remote screen),
// and input injection (synthesizing mouse/keyboard events received from Host).
type Backend interface {
	// ScreenSize reads the current virtual desktop width and height in pixels.
	// Displays come and go, so callers ask again from time to time.
	ScreenSize() (width, height int)

	// CursorPos returns the current local cursor position in pixels.
	CursorPos() (x, y int32, err error)

	// Start begins listening for local cursor/input events until ctx is cancelled.
	Start(ctx context.Context, onEvent func(CapturedEvent)) error

	// SetGrabbed engages or releases exclusive mouse+keyboard capture.
	SetGrabbed(grabbed bool) error

	// SetKeyboardGrabbed engages or releases keyboard-only capture (enables typing
	// on PC A's keyboard into PC B while using PC B's own mouse!).
	SetKeyboardGrabbed(grabbed bool) error

	// WarpCursor moves the local cursor to (x, y).
	WarpCursor(x, y int32) error

	// InjectMouseMove moves the cursor to absolute coordinates (x, y).
	InjectMouseMove(x, y int32) error

	// InjectMouseRel moves the cursor by relative delta (dx, dy).
	InjectMouseRel(dx, dy int32) error

	// InjectMouseButton presses or releases a mouse button (1=L, 2=M, 3=R, 4=X1, 5=X2).
	InjectMouseButton(button uint8, down bool) error

	// InjectMouseWheel scrolls horizontally (dx) and vertically (dy) in 120-unit notches.
	InjectMouseWheel(dx, dy int32) error

	// InjectKey presses or releases a cross-platform VirtualKey.
	InjectKey(ev protocol.KeyEvent) error

	// ReleaseAllKeys releases any currently held injected keys and mouse buttons
	// (prevents stuck ones when switching screens or disconnecting).
	ReleaseAllKeys()

	// Close releases all OS resources.
	Close() error
}

// IdleHider is implemented by backends that can hide the pointer while no peer
// is on this screen. Using the local mouse must bring the pointer back.
type IdleHider interface {
	SetIdleHidden(hidden bool) error
}

// StatusNotifier is implemented by backends whose ability to capture input can
// change while they run. The function gets nil when capturing works.
type StatusNotifier interface {
	SetStatusFunc(fn func(err error))
}

// PermissionError means the OS does not let Suture capture or inject input
// until the user allows it.
type PermissionError struct {
	Permission string // PermAccessibility or PermInputMonitoring
}

const (
	PermAccessibility   = "accessibility"
	PermInputMonitoring = "input-monitoring"
)

func (e *PermissionError) Error() string {
	return "macOS has not granted Suture the " + e.Permission + " permission"
}
