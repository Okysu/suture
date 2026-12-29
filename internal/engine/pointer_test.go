package engine

import (
	"context"
	"errors"
	"fmt"
	"net"
	"path/filepath"
	"sync"
	"testing"
	"time"

	"github.com/okysu/suture/internal/clipboard"
	"github.com/okysu/suture/internal/config"
	"github.com/okysu/suture/internal/input"
	"github.com/okysu/suture/internal/protocol"
	"github.com/okysu/suture/internal/topology"
)

// fakeInput stands in for the mouse, keyboard and screen of a computer.
type fakeInput struct {
	mu      sync.Mutex
	w, h    int
	x, y    int32
	grabbed bool
	grabErr error
	moves   int // injected
	buttons map[uint8]bool
	onEvent func(input.CapturedEvent)
	status  func(error)
}

func (f *fakeInput) ScreenSize() (int, int) {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.w, f.h
}
func (f *fakeInput) CursorPos() (int32, int32, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.x, f.y, nil
}
func (f *fakeInput) Start(_ context.Context, fn func(input.CapturedEvent)) error {
	f.onEvent = fn
	return nil
}
func (f *fakeInput) SetGrabbed(g bool) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	if g && f.grabErr != nil {
		return f.grabErr
	}
	f.grabbed = g
	return nil
}
func (f *fakeInput) SetKeyboardGrabbed(bool) error { return nil }
func (f *fakeInput) WarpCursor(x, y int32) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.x, f.y = x, y
	return nil
}
func (f *fakeInput) InjectMouseMove(x, y int32) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.x, f.y = x, y
	f.moves++
	return nil
}
func (f *fakeInput) InjectMouseRel(dx, dy int32) error { return nil }
func (f *fakeInput) InjectMouseButton(b uint8, down bool) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.buttons[b] = down
	return nil
}
func (f *fakeInput) InjectMouseWheel(dx, dy int32) error  { return nil }
func (f *fakeInput) InjectKey(ev protocol.KeyEvent) error { return nil }
func (f *fakeInput) Close() error                         { return nil }
func (f *fakeInput) SetStatusFunc(fn func(error))         { f.status = fn }
func (f *fakeInput) ReleaseAllKeys() {
	f.mu.Lock()
	defer f.mu.Unlock()
	clear(f.buttons)
}
func (f *fakeInput) get() (x, y int32, grabbed, button bool) {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.x, f.y, f.grabbed, f.buttons[1]
}

type machine struct {
	*Engine
	in   *fakeInput
	port int
}

func (m *machine) at(x, y int32) {
	m.in.onEvent(input.CapturedEvent{Kind: input.EventCursorPos, X: x, Y: y})
}
func (m *machine) by(dx, dy int32) {
	m.in.onEvent(input.CapturedEvent{Kind: input.EventMouseDelta, DX: dx, DY: dy})
}
func (m *machine) press(down bool) {
	m.in.onEvent(input.CapturedEvent{Kind: input.EventMouseButton, Button: 1, Down: down})
}
func (m *machine) active() string { return m.Snapshot().ActiveScreenID }
func (m *machine) settle() { // as if the last hand-over was a while ago
	m.mu.Lock()
	m.arrival.at, m.injectedAt = time.Time{}, time.Time{}
	m.mu.Unlock()
}

func newMachine(t *testing.T, id string, w, h int) *machine {
	t.Helper()
	dir := t.TempDir()
	for _, env := range []string{"APPDATA", "LOCALAPPDATA", "XDG_CONFIG_HOME", "HOME"} {
		t.Setenv(env, dir)
	}
	ln, err := net.Listen("tcp", ":0")
	if err != nil {
		t.Fatal(err)
	}
	port := ln.Addr().(*net.TCPAddr).Port
	_ = ln.Close()

	cfg := config.DefaultConfig()
	cfg.DeviceID, cfg.DeviceName = id, id
	cfg.ListenPort = port
	cfg.AutoDiscover, cfg.HostAddress, cfg.PairingPIN = false, "", ""
	cfg.SwitchDelayMs = 0
	cfg.StagingDir = filepath.Join(dir, "staging")

	in := &fakeInput{w: w, h: h, x: 500, y: 500, buttons: map[uint8]bool{}}
	old := newBackend
	newBackend = func() (input.Backend, error) { return in, nil }
	defer func() { newBackend = old }()
	e, err := New(cfg, filepath.Join(dir, "config.json"), nil)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(e.Close)
	if err := e.Start(); err != nil {
		t.Fatal(err)
	}
	return &machine{Engine: e, in: in, port: port}
}

func eventually(t *testing.T, what string, ok func() bool) {
	t.Helper()
	for end := time.Now().Add(5 * time.Second); time.Now().Before(end); time.Sleep(2 * time.Millisecond) {
		if ok() {
			return
		}
	}
	t.Fatalf("timed out: %s", what)
}

func connect(t *testing.T, a, b *machine) {
	t.Helper()
	go a.dialPeerOnce(context.Background(), fmt.Sprintf("127.0.0.1:%d", b.port))
	eventually(t, "connecting", func() bool { return a.peer(b.localID()) != nil && b.peer(a.localID()) != nil })
}

// pair connects a (left) and b (right).
func pair(t *testing.T) (a, b *machine) {
	t.Helper()
	a, b = newMachine(t, "a", 2560, 1440), newMachine(t, "b", 1920, 1080)
	connect(t, a, b)
	eventually(t, "agreeing on the layout", func() bool { return sameLayout(a, b) })
	return a, b
}

func sameLayout(a, b *machine) bool {
	pa, pb := a.topo.ExportPlacements(), b.topo.ExportPlacements()
	if len(pa) != len(pb) || len(pa) < 2 {
		return false
	}
	for i := range pa {
		if pa[i].DeviceID != pb[i].DeviceID || pa[i].X != pb[i].X || pa[i].Y != pb[i].Y ||
			pa[i].Width != pb[i].Width || pa[i].Height != pb[i].Height {
			return false
		}
	}
	return true
}

func enter(t *testing.T, a, b *machine) {
	t.Helper()
	a.settle()
	a.at(2559, 700)
	eventually(t, "entering b", func() bool {
		b.mu.RLock()
		defer b.mu.RUnlock()
		return a.active() == "b" && b.pointerOwner != nil
	})
}

// Whoever dials, both devices end up with one layout, not each other's.
func TestLayoutAgrees(t *testing.T) {
	for range 5 {
		a, b := newMachine(t, "a", 2560, 1440), newMachine(t, "b", 1920, 1080)
		connect(t, b, a)
		eventually(t, "agreeing on the layout", func() bool { return sameLayout(a, b) })
		time.Sleep(50 * time.Millisecond)
		if !sameLayout(a, b) {
			t.Fatalf("a: %+v\nb: %+v", a.topo.ExportPlacements(), b.topo.ExportPlacements())
		}
	}
}

func TestPointerCrossesAndReturns(t *testing.T) {
	a, b := pair(t)
	enter(t, a, b)
	if _, _, grabbed, _ := a.in.get(); !grabbed {
		t.Fatal("the input is not grabbed")
	}
	a.by(200, 30)
	eventually(t, "b's pointer moving", func() bool { x, _, _, _ := b.in.get(); return x == 201 })
	a.by(-190, 0)
	a.by(-20, 0)
	if x, _, grabbed, _ := a.in.get(); a.active() != "a" || grabbed || x != 2558 {
		t.Errorf("active %s, grabbed %v, x %d", a.active(), grabbed, x)
	}
}

// Both mice cross at the same moment: nobody may end up grabbed for good.
func TestSimultaneousCrossing(t *testing.T) {
	a, b := pair(t)
	for i := range 40 {
		a.settle()
		b.settle()
		var wg sync.WaitGroup
		wg.Add(2)
		go func() { defer wg.Done(); a.at(2559, 700) }()
		go func() { defer wg.Done(); b.at(0, 500) }()
		wg.Wait()
		eventually(t, "a free mouse", func() bool {
			_, _, ga, _ := a.in.get()
			_, _, gb, _ := b.in.get()
			return !(ga && gb) && ga == (a.active() == "b") && gb == (b.active() == "a")
		})
		time.Sleep(10 * time.Millisecond)
		_, _, ga, _ := a.in.get()
		_, _, gb, _ := b.in.get()
		if ga && gb {
			t.Fatalf("round %d: both are grabbed", i)
		}
		for _, m := range []*machine{a, b} { // back to the start
			m.inputMu.Lock()
			m.returnToLocalScreen()
			m.inputMu.Unlock()
		}
		time.Sleep(10 * time.Millisecond)
	}
}

func TestTremorDoesNotFlap(t *testing.T) {
	a, b := pair(t)
	enter(t, a, b)
	for range 20 {
		a.by(-2, 0)
		a.by(2, 0)
	}
	if a.active() != "b" {
		t.Error("a tremor at the edge sent the pointer back")
	}
	a.by(-30, 0)
	if a.active() != "a" {
		t.Fatal("a clear push did not")
	}
	a.at(2559, 700) // right after coming back
	if a.active() != "a" {
		t.Error("the pointer left again at once")
	}
}

func TestDragStaysOnItsScreen(t *testing.T) {
	a, b := pair(t)
	a.settle()
	a.in.onEvent(input.CapturedEvent{Kind: input.EventCursorPos, X: 2559, Y: 700, Held: true})
	if a.active() != "a" {
		t.Fatal("a drag left the local screen")
	}
	enter(t, a, b)
	a.by(100, 0)
	a.press(true)
	a.by(-500, 0)
	if a.active() != "b" {
		t.Fatal("a drag left the remote screen")
	}
	a.press(false)
	a.by(-10, 0)
	if a.active() != "a" {
		t.Error("the pointer does not leave after the drag")
	}
}

// What a peer does here must not take the pointer over an edge.
func TestInjectedPositionDoesNotSwitch(t *testing.T) {
	a, b := pair(t)
	enter(t, a, b)
	a.by(-1, 0)
	eventually(t, "b's pointer at the edge", func() bool { x, _, _, _ := b.in.get(); return x == 0 })
	b.at(0, 500)
	if b.active() != "b" {
		t.Error("b took the pointer of a for its own")
	}
}

func TestDisconnectGivesThePointerBack(t *testing.T) {
	a, b := pair(t)
	enter(t, a, b)
	a.press(true)
	eventually(t, "the button", func() bool { _, _, _, down := b.in.get(); return down })
	a.peer("b").Close()
	eventually(t, "the pointer returning", func() bool { _, _, grabbed, _ := a.in.get(); return a.active() == "a" && !grabbed })
	eventually(t, "the exit position", func() bool { x, y, _, _ := a.in.get(); return x == 2559-24 && y == 700 })
	eventually(t, "the button being released", func() bool { _, _, _, down := b.in.get(); return !down })
}

// A second connection to the same peer takes over without losing the pointer.
func TestReplacedConnection(t *testing.T) {
	a, b := pair(t)
	enter(t, a, b)
	a.by(300, 0)
	old := a.peer("b")
	go a.dialPeerOnce(context.Background(), fmt.Sprintf("127.0.0.1:%d", b.port))
	eventually(t, "the new connection", func() bool { p := a.peer("b"); return p != nil && p != old })
	<-old.Done()
	time.Sleep(50 * time.Millisecond)
	if sc, _ := a.topo.Get("b"); !sc.Online {
		t.Error("b counts as offline")
	}
	_, _, grabbed, _ := a.in.get()
	if a.active() == "a" && !grabbed {
		// b closed the old connection before a knew of the new one: to a that
		// is a disconnect. The pointer is free, and can go back.
		enter(t, a, b)
		return
	}
	if a.active() != "b" || !grabbed {
		t.Fatalf("active %s, grabbed %v", a.active(), grabbed)
	}
	a.by(50, 0)
	eventually(t, "b's pointer moving on", func() bool { x, _, _, _ := b.in.get(); return x == 351 })
}

// Without the macOS permission the pointer stays free, and losing it later
// gives the pointer back.
func TestLostInputCapture(t *testing.T) {
	a, b := pair(t)
	a.in.grabErr = &input.PermissionError{Permission: input.PermAccessibility}
	a.settle()
	a.at(2559, 700)
	if _, _, grabbed, _ := a.in.get(); a.active() != "a" || grabbed {
		t.Fatal("control moved to b without a grab")
	}
	a.in.grabErr = nil
	a.mu.Lock()
	a.grabRetryAt = time.Time{}
	a.mu.Unlock()
	enter(t, a, b)
	a.in.status(&input.PermissionError{Permission: input.PermAccessibility})
	if _, _, grabbed, _ := a.in.get(); a.active() != "a" || grabbed {
		t.Error("the pointer is stuck on b")
	}
	if s := a.Snapshot(); s.InputAccess != input.PermAccessibility {
		t.Errorf("InputAccess %q", s.InputAccess)
	}
	a.in.status(nil)
	if s := a.Snapshot(); s.InputError != "" || s.InputAccess != "" {
		t.Error("the notice stays after the permission was granted")
	}
}

func TestGrabErrorGoesAway(t *testing.T) {
	a, b := pair(t)
	a.in.grabErr = errors.New("a menu is open")
	a.settle()
	a.at(2559, 700)
	if a.Snapshot().LastError == "" {
		t.Fatal("the error is not shown")
	}
	a.in.grabErr = nil
	a.mu.Lock()
	a.grabRetryAt = time.Time{}
	a.mu.Unlock()
	enter(t, a, b)
	if s := a.Snapshot(); s.LastError != "" {
		t.Errorf("the error stays: %s", s.LastError)
	}
}

func TestResolutionChangeReachesPeers(t *testing.T) {
	a, b := pair(t)
	a.in.mu.Lock()
	a.in.w, a.in.h = 3840, 2160
	a.in.mu.Unlock()
	eventually(t, "the new size", func() bool { sc, _ := b.topo.Get("a"); return sc.Width == 3840 && sameLayout(a, b) })
	if tr, ok := a.topo.CheckEdgeTransition("a", 3839, 700); !ok || tr.ToID != "b" {
		t.Error("the new edge leads nowhere")
	}
	// A layout with an outdated size does not change what a knows of itself.
	a.topo.ReplaceAllPlacements([]config.ScreenPlacement{{DeviceID: "a", Width: 800, Height: 600}})
	if sc, _ := a.topo.Get("a"); sc.Width != 3840 {
		t.Errorf("width %d", sc.Width)
	}
}

// The clipboard waits for the UI. The pointer must not wait with it.
func TestBusyClipboardDoesNotHoldUpThePointer(t *testing.T) {
	a, b := pair(t)
	enter(t, a, b)
	release := make(chan struct{})
	var mu sync.Mutex
	var order []string
	old := handleOffer
	handleOffer = func(_ *clipboard.Manager, o protocol.ClipOffer) {
		<-release
		mu.Lock()
		order = append(order, o.OfferID)
		mu.Unlock()
	}
	defer func() {
		eventually(t, "the offers", func() bool { mu.Lock(); defer mu.Unlock(); return len(order) == 3 })
		if fmt.Sprint(order) != "[1 2 3]" {
			t.Errorf("order %v", order)
		}
		handleOffer = old
	}()
	defer close(release)
	for _, id := range []string{"1", "2", "3"} {
		_ = a.peer("b").SendJSON(protocol.MsgClipOffer, protocol.ClipOffer{OfferID: id, SourceDevice: "a"})
	}
	time.Sleep(20 * time.Millisecond)
	a.by(77, 0)
	eventually(t, "b's pointer moving", func() bool { x, _, _, _ := b.in.get(); return x == 78 })
}

func TestTwoPeersDoNotFightOverThePointer(t *testing.T) {
	a, b := pair(t)
	c := newMachine(t, "c", 1000, 1000)
	connect(t, c, b)
	enter(t, a, b)
	pa, pc := b.peer("a"), b.peer("c")
	b.enteredByC()
	if b.mayMove(pa) {
		t.Error("a moves the pointer while c does")
	}
	b.mu.Lock()
	b.ownerMovedAt = time.Now().Add(-ownerIdle)
	b.mu.Unlock()
	if !b.mayMove(pa) || b.mayMove(pc) {
		t.Error("a cannot move the pointer after c stopped")
	}
}

func (m *machine) enteredByC() {
	m.inputMu.Lock()
	defer m.inputMu.Unlock()
	m.peerEntered(m.peer("c"), protocol.ScreenEnter{X: 5, Y: 5})
}

func TestEdgeOnlyCountsWhenPushed(t *testing.T) {
	a, b := pair(t)
	a.topo.PlaceRelative("b", "a", topology.EdgeRight)
	enter(t, a, b)
	a.by(500, 0)
	a.by(-500, 0) // slides back to x = 1, then along the edge
	a.by(-1, 0)
	for range 10 {
		a.by(0, 5)
	}
	if a.active() != "b" {
		t.Error("moving along the edge counted as leaving")
	}
}
