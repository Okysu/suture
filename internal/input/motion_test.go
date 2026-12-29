package input

import (
	"context"
	"testing"
	"time"
)

// xServer plays the part of the X server: events carry the position at the time
// they were made, and a warp takes effect only some events later.
func TestMotionTrackerFollowsHandDespiteLateWarps(t *testing.T) {
	const w, h = 2560, 1440
	for _, lag := range []int{0, 1, 5, 20} {
		var m motionTracker
		now := time.Unix(0, 0)
		m.reset(3, 700, w, h, now) // grabbed at the left edge
		x, y := int32(3), int32(700)
		warps := []int{lag} // events left until each warp happens
		var sumX, sumY, handX, handY int32
		for i := range 3000 {
			now = now.Add(time.Millisecond)
			if len(warps) > 0 {
				if warps[0] == 0 {
					x, y = w/2, h/2
					warps = warps[1:]
				} else {
					warps[0]--
				}
			}
			dx, dy := int32(7), int32(-2)
			if i%1000 > 500 {
				dx, dy = -5, 3
			}
			nx, ny := min(max(x+dx, 0), w-1), min(max(y+dy, 0), h-1)
			handX, handY = handX+nx-x, handY+ny-y
			x, y = nx, ny
			gx, gy, warp := m.move(x, y, now)
			sumX, sumY = sumX+gx, sumY+gy
			if warp {
				warps = append(warps, lag)
			}
		}
		// Only the step that comes with the first warp can be off, by a few pixels.
		if abs32(sumX-handX) > 10 || abs32(sumY-handY) > 10 {
			t.Errorf("lag %d: pointer went %d,%d for a hand movement of %d,%d", lag, sumX, sumY, handX, handY)
		}
	}
}

func TestMotionTrackerAsksAgainForLostWarp(t *testing.T) {
	var m motionTracker
	now := time.Unix(0, 0)
	m.reset(960, 540, 1920, 1080, now)
	if _, _, warp := m.move(1300, 540, now); !warp {
		t.Fatal("no warp far from the centre")
	}
	if _, _, warp := m.move(1310, 540, now.Add(10*time.Millisecond)); warp {
		t.Fatal("a second warp while the first is under way")
	}
	if _, _, warp := m.move(1320, 540, now.Add(warpTimeout+time.Millisecond)); !warp {
		t.Fatal("a lost warp was not repeated")
	}
}

func TestPosFilter(t *testing.T) {
	var f posFilter
	step := func(name string, x int32, injected, atEdge, want bool) {
		t.Helper()
		if got := f.sample(x, 10, injected, atEdge); got != want {
			t.Errorf("%s: passed on = %v, want %v", name, got, want)
		}
	}
	step("first sample", 0, false, true, false)
	step("a peer moves", 50, true, false, false)
	step("a peer stops at the edge", 0, true, true, false)
	step("nobody touches it", 0, false, true, false)
	step("the local mouse moves", 1, false, false, true)
	step("and rests", 1, false, false, false)
	step("it reaches the edge", 0, false, true, true)
	step("and is held there", 0, false, true, true)
}

func TestWheelStepsAddUp(t *testing.T) {
	var w wheelSteps
	var got int32
	for range 40 {
		got += w.add(15)
	}
	if got != 5 {
		t.Errorf("40 deltas of 15 made %d notches, want 5", got)
	}
	w.add(100)
	if n := w.add(-100); n != 0 {
		t.Errorf("turning back made %d notches at once", n)
	}
	if n := w.add(-20); n != -1 {
		t.Errorf("got %d, want -1", n)
	}
	if n := w.add(360); n != 3 {
		t.Errorf("got %d, want 3", n)
	}
}

func TestAbsMotion(t *testing.T) {
	m := absMotion{}
	if dx, dy := m.move(1, 500, 500); dx != 0 || dy != 0 {
		t.Errorf("the first position made a movement of %d,%d", dx, dy)
	}
	m.move(2, 9, 9)
	if dx, dy := m.move(1, 510, 495); dx != 10 || dy != -5 {
		t.Errorf("got %d,%d want 10,-5", dx, dy)
	}
}

func TestDesktop(t *testing.T) {
	// A smaller display left of and below the top of the main one.
	d := newDesktop([]rect{{0, 0, 1440, 900}, {-1280, 200, 1280, 720}})
	if d.rect != (rect{-1280, 0, 2720, 920}) {
		t.Fatalf("got %+v", d.rect)
	}
	if x, y := d.clamp(-700, 50); x != -700 || y != 200 {
		t.Errorf("a point off all displays went to %v,%v", x, y)
	}
	if x, y := d.clamp(5000, 100); x != 1439 || y != 100 {
		t.Errorf("got %v,%v", x, y)
	}
	if x, y := d.clamp(-100, 300); x != -100 || y != 300 {
		t.Errorf("a valid point moved to %v,%v", x, y)
	}
}

func TestEventQueueMergesMotionOnly(t *testing.T) {
	q := newEventQueue()
	for i := range int32(1000) {
		q.push(CapturedEvent{Kind: EventMouseDelta, DX: 1, DY: -1})
		if i == 499 {
			q.push(CapturedEvent{Kind: EventMouseButton, Button: 1, Down: true})
			q.push(CapturedEvent{Kind: EventMouseButton, Button: 1})
		}
	}
	for range 5000 {
		q.push(CapturedEvent{Kind: EventKey})
	}
	ctx, cancel := context.WithCancel(context.Background())
	var got []CapturedEvent
	q.push(CapturedEvent{Kind: EventLocalClick})
	q.run(ctx, func(ev CapturedEvent) {
		got = append(got, ev)
		if ev.Kind == EventLocalClick {
			cancel()
		}
	})
	if len(got) != 4+5000+1 || got[0].DX != 500 || !got[1].Down || got[2].Down || got[3].DY != -500 {
		t.Errorf("got %d events, first ones %+v", len(got), got[:4])
	}
}
