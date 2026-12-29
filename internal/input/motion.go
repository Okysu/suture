package input

import (
	"math"
	"time"
)

// warpTimeout is how long a motionTracker waits for a warp to show before it
// asks for another one.
const warpTimeout = 250 * time.Millisecond

// motionTracker turns the absolute positions a grabbed X11 pointer reports into
// deltas. The pointer has to be warped back to the centre now and then to stay
// clear of the screen edges, but events that were queued before the server did
// so still carry the old positions: measuring each of them from the centre
// counts the same motion several times. So deltas are taken from the previous
// position, like Deskflow does, and the centre becomes the reference only once
// an event shows that the warp has happened.
type motionTracker struct {
	centerX, centerY int32
	lastX, lastY     int32
	limit            int32 // distance from the centre that asks for a warp
	pending          bool  // a warp was asked for and has not shown yet
	pendingSince     time.Time
}

// reset starts tracking at x, y. The caller warps to the centre right after.
func (m *motionTracker) reset(x, y, width, height int32, now time.Time) {
	*m = motionTracker{
		centerX: width / 2, centerY: height / 2,
		lastX: x, lastY: y,
		limit:        max(32, min(width, height)/4),
		pendingSince: now,
	}
	m.pending = x != m.centerX || y != m.centerY
}

// move takes the position of one motion event. When warp is true, the caller
// has to warp the pointer to the centre.
func (m *motionTracker) move(x, y int32, now time.Time) (dx, dy int32, warp bool) {
	if m.pending && dist2(x, y, m.centerX, m.centerY) < dist2(x, y, m.lastX, m.lastY) {
		m.pending = false
		m.lastX, m.lastY = m.centerX, m.centerY
	}
	dx, dy = x-m.lastX, y-m.lastY
	m.lastX, m.lastY = x, y
	far := max(abs32(x-m.centerX), abs32(y-m.centerY)) > m.limit
	if far && (!m.pending || now.Sub(m.pendingSince) > warpTimeout) {
		m.pending, m.pendingSince = true, now
		warp = true
	}
	return dx, dy, warp
}

func dist2(x1, y1, x2, y2 int32) int64 {
	dx, dy := int64(x1-x2), int64(y1-y2)
	return dx*dx + dy*dy
}

func abs32(v int32) int32 {
	if v < 0 {
		return -v
	}
	return v
}

// posFilter tells the local mouse apart from a peer's pointer when the cursor
// position is polled: a pointer that rests where a peer left it was not moved by
// anyone here, even if that is on a screen edge.
type posFilter struct {
	x, y  int32
	seen  bool
	local bool // the local mouse moved the pointer to x, y
}

// sample reports whether the position is to be passed on as a local one. While
// the local mouse holds the pointer against an edge it is passed on each time,
// as a switch that was refused at first may be allowed later.
func (f *posFilter) sample(x, y int32, injected, atEdge bool) bool {
	moved := x != f.x || y != f.y
	f.x, f.y = x, y
	if injected || !f.seen {
		f.seen, f.local = true, false
		return false
	}
	if moved {
		f.local = true
		return true
	}
	return f.local && atEdge
}

// wheelSteps turns wheel deltas into whole notches of 120 units and keeps the
// rest, so that the small deltas of a precise wheel or touchpad add up.
type wheelSteps struct{ rest int32 }

func (w *wheelSteps) add(delta int32) int32 {
	if (delta > 0) != (w.rest > 0) {
		w.rest = 0
	}
	w.rest += delta
	n := w.rest / 120
	w.rest -= n * 120
	return n
}

// absMotion derives deltas from devices that report absolute positions, such
// as tablets and the mouse of a virtual machine, one position per device.
type absMotion map[uintptr]point32

type point32 struct{ x, y int32 }

func (a absMotion) move(device uintptr, x, y int32) (dx, dy int32) {
	last, ok := a[device]
	a[device] = point32{x, y}
	if !ok {
		return 0, 0
	}
	return x - last.x, y - last.y
}

// rect is a display in the global coordinates of the OS.
type rect struct{ x, y, w, h float64 }

// desktop is the area that all displays cover together. Peers know it as one
// screen starting at 0, 0.
type desktop struct {
	rect
	displays []rect
}

func newDesktop(displays []rect) *desktop {
	d := &desktop{displays: displays}
	if len(displays) == 0 {
		return d
	}
	left, top := math.Inf(1), math.Inf(1)
	right, bottom := math.Inf(-1), math.Inf(-1)
	for _, r := range displays {
		left, top = min(left, r.x), min(top, r.y)
		right, bottom = max(right, r.x+r.w), max(bottom, r.y+r.h)
	}
	d.rect = rect{left, top, right - left, bottom - top}
	return d
}

// clamp moves a global position onto the nearest display.
func (d *desktop) clamp(x, y float64) (float64, float64) {
	bestX, bestY, best := x, y, math.Inf(1)
	for _, r := range d.displays {
		cx := min(max(x, r.x), r.x+r.w-1)
		cy := min(max(y, r.y), r.y+r.h-1)
		if dist := (cx-x)*(cx-x) + (cy-y)*(cy-y); dist < best {
			bestX, bestY, best = cx, cy, dist
		}
	}
	return bestX, bestY
}
