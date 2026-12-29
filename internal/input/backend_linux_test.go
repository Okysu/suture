//go:build linux

package input

import (
	"context"
	"os"
	"sync"
	"testing"
	"time"

	"github.com/jezek/xgb"
	"github.com/jezek/xgb/xproto"
	"github.com/jezek/xgb/xtest"

	"github.com/okysu/suture/internal/protocol"
)

// TestX11 moves the pointer of the X server in DISPLAY, so it runs only when
// asked for: SUTURE_X11_TEST=1 xvfb-run go test ./internal/input
func TestX11(t *testing.T) {
	if os.Getenv("SUTURE_X11_TEST") == "" {
		t.Skip("SUTURE_X11_TEST is not set")
	}
	t.Setenv("XDG_SESSION_TYPE", "x11")
	backend, err := NewBackend()
	if err != nil {
		t.Fatal(err)
	}
	b := backend.(*linuxBackend)
	defer b.Close()

	// Another client plays the hardware.
	hand, err := xgb.NewConn()
	if err != nil {
		t.Fatal(err)
	}
	defer hand.Close()
	if err := xtest.Init(hand); err != nil {
		t.Fatal(err)
	}
	fake := func(kind, detail byte, x, y int32) {
		t.Helper()
		root := xproto.Setup(hand).DefaultScreen(hand).Root
		if err := xtest.FakeInputChecked(hand, kind, detail, 0, root, int16(x), int16(y), 0).Check(); err != nil {
			t.Fatal(err)
		}
	}

	var mu sync.Mutex
	var events []CapturedEvent
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	if err := b.Start(ctx, func(ev CapturedEvent) {
		mu.Lock()
		events = append(events, ev)
		mu.Unlock()
	}); err != nil {
		t.Fatal(err)
	}
	take := func() []CapturedEvent {
		time.Sleep(60 * time.Millisecond)
		mu.Lock()
		defer mu.Unlock()
		got := events
		events = nil
		return got
	}
	count := func(evs []CapturedEvent, kind EventKind) (n int) {
		for _, ev := range evs {
			if ev.Kind == kind {
				n++
			}
		}
		return n
	}

	// A peer's pointer left at the edge is not a local one.
	time.Sleep(150 * time.Millisecond)
	take()
	_ = b.InjectMouseMove(0, 200)
	time.Sleep(200 * time.Millisecond)
	if n := count(take(), EventCursorPos); n != 0 {
		t.Errorf("an injected position was reported %d times", n)
	}
	fake(xproto.MotionNotify, 0, 3, 200)
	if n := count(take(), EventCursorPos); n == 0 {
		t.Error("a local movement was not reported")
	}

	// Grabbed: the deltas add up to what the hand did, warps and all.
	if err := b.SetGrabbed(true); err != nil {
		t.Fatal(err)
	}
	take()
	var wantX, wantY, gotX, gotY int32
	start := time.Now()
	for i := range 4000 {
		dx, dy := int32(5), int32(-1)
		if i%1000 >= 400 {
			dx, dy = -4, 2
		}
		fake(xproto.MotionNotify, 1, dx, dy)
		wantX, wantY = wantX+dx, wantY+dy
		if i%8 == 0 { // about as fast as a gaming mouse
			time.Sleep(time.Millisecond)
		}
	}
	for _, ev := range take() {
		if ev.Kind == EventMouseDelta {
			gotX, gotY = gotX+ev.DX, gotY+ev.DY
		}
	}
	t.Logf("4000 movements in %v: hand %d,%d pointer %d,%d", time.Since(start), wantX, wantY, gotX, gotY)
	if abs32(gotX-wantX) > 10 || abs32(gotY-wantY) > 10 {
		t.Errorf("the pointer drifted: hand %d,%d pointer %d,%d", wantX, wantY, gotX, gotY)
	}
	fake(xproto.ButtonPress, 1, 0, 0)
	fake(xproto.ButtonRelease, 1, 0, 0)
	clicks := 0
	for end := time.Now().Add(2 * time.Second); clicks < 2 && time.Now().Before(end); {
		clicks += count(take(), EventMouseButton)
	}
	if clicks != 2 {
		t.Errorf("a click made %d events", clicks)
	}
	if err := b.SetGrabbed(false); err != nil {
		t.Fatal(err)
	}
	_ = b.WarpCursor(100, 100)
	if x, y, _ := b.CursorPos(); x != 100 || y != 100 {
		t.Errorf("the pointer is at %d,%d", x, y)
	}

	// A refused grab leaves the pointer where it is.
	root := xproto.Setup(hand).DefaultScreen(hand).Root
	if r, err := xproto.GrabKeyboard(hand, false, root, 0, xproto.GrabModeAsync, xproto.GrabModeAsync).Reply(); err != nil || r.Status != xproto.GrabStatusSuccess {
		t.Fatal("cannot grab the keyboard for the test")
	}
	if err := b.SetGrabbed(true); err == nil {
		t.Error("two clients have the keyboard")
	}
	if x, y, _ := b.CursorPos(); x != 100 || y != 100 {
		t.Errorf("a refused grab moved the pointer to %d,%d", x, y)
	}
	if r, err := xproto.GrabPointer(hand, false, root, 0, xproto.GrabModeAsync, xproto.GrabModeAsync, 0, 0, 0).Reply(); err != nil || r.Status != xproto.GrabStatusSuccess {
		t.Error("a refused grab keeps the pointer")
	}
	xproto.UngrabPointer(hand, 0)
	xproto.UngrabKeyboard(hand, 0)

	// What was injected is let go.
	_ = b.InjectMouseButton(1, true)
	_ = b.InjectKey(protocol.KeyEvent{Key: protocol.KeyShiftLeft, Down: true})
	held := func() uint16 {
		p, err := xproto.QueryPointer(b.conn, b.root).Reply()
		if err != nil {
			t.Fatal(err)
		}
		return p.Mask & (xproto.KeyButMaskButton1 | xproto.KeyButMaskShift)
	}
	if held() == 0 {
		t.Error("nothing was injected")
	}
	b.ReleaseAllKeys()
	if m := held(); m != 0 {
		t.Errorf("still held: %x", m)
	}
}
