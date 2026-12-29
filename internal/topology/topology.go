package topology

import (
	"math"
	"sort"
	"sync"

	"github.com/okysu/suture/internal/config"
)

// Edge represents a border of a screen where the cursor can cross to a neighbor.
type Edge int

const (
	EdgeNone Edge = iota
	EdgeLeft
	EdgeRight
	EdgeTop
	EdgeBottom
)

func (e Edge) String() string {
	switch e {
	case EdgeLeft:
		return "left"
	case EdgeRight:
		return "right"
	case EdgeTop:
		return "top"
	case EdgeBottom:
		return "bottom"
	default:
		return "none"
	}
}

// Screen represents one physical device's virtual screen in Suture's 2D workspace.
type Screen struct {
	DeviceID   string
	DeviceName string
	OS         string
	Width      int
	Height     int
	X          float64 // Top-left virtual X in pixels
	Y          float64 // Top-left virtual Y in pixels
	Online     bool
	IsLocal    bool
}

// Transition describes a cursor crossing from one screen onto a neighbor.
type Transition struct {
	FromID string
	ToID   string
	Edge   Edge
	// TargetX, TargetY are pixel coordinates on the destination screen.
	TargetX int32
	TargetY int32
	// NormX, NormY are normalized [0, 1] coordinates on the destination screen.
	NormX float64
	NormY float64
}

const edgeTolerance = 160.0 // Generous tolerance for slightly offset screens

// Topology manages the 2D arrangement of all screens and resolves edge crossings.
type Topology struct {
	mu             sync.RWMutex
	screens        map[string]*Screen
	cornerDeadzone int
}

// New creates a new Topology manager with the given corner deadzone in pixels.
func New(cornerDeadzone int) *Topology {
	if cornerDeadzone < 0 {
		cornerDeadzone = 0
	}
	return &Topology{
		screens:        make(map[string]*Screen),
		cornerDeadzone: cornerDeadzone,
	}
}

// SetCornerDeadzone updates the deadzone at screen corners (prevents accidental
// switching when reaching for window close buttons or Start menu).
func (t *Topology) SetCornerDeadzone(px int) {
	t.mu.Lock()
	t.cornerDeadzone = max(0, px)
	t.mu.Unlock()
}

// LoadPlacements restores saved screen placements from config.
func (t *Topology) LoadPlacements(placements []config.ScreenPlacement) {
	t.mu.Lock()
	defer t.mu.Unlock()
	for _, p := range placements {
		if p.DeviceID == "" {
			continue
		}
		w, h := p.Width, p.Height
		if w <= 0 {
			w = 1920
		}
		if h <= 0 {
			h = 1080
		}
		if existing, ok := t.screens[p.DeviceID]; ok {
			existing.X = p.X
			existing.Y = p.Y
			if p.DeviceName != "" {
				existing.DeviceName = p.DeviceName
			}
		} else {
			t.screens[p.DeviceID] = &Screen{
				DeviceID:   p.DeviceID,
				DeviceName: p.DeviceName,
				OS:         p.OS,
				Width:      w,
				Height:     h,
				X:          p.X,
				Y:          p.Y,
			}
		}
	}
}

// ReplaceAllPlacements applies canonical 2D screen coordinates broadcast by Host
// while preserving each screen's local IsLocal and Online state.
func (t *Topology) ReplaceAllPlacements(placements []config.ScreenPlacement) {
	t.mu.Lock()
	defer t.mu.Unlock()
	for _, p := range placements {
		if p.DeviceID == "" {
			continue
		}
		w, h := p.Width, p.Height
		if w <= 0 {
			w = 1920
		}
		if h <= 0 {
			h = 1080
		}
		if cur, ok := t.screens[p.DeviceID]; ok {
			cur.X = p.X
			cur.Y = p.Y
			// A device knows its own screen, and a connected one has told its
			// size: what another device remembers of it may be outdated.
			if !cur.IsLocal && !cur.Online {
				cur.Width = w
				cur.Height = h
			}
			if p.DeviceName != "" {
				cur.DeviceName = p.DeviceName
			}
			if p.OS != "" {
				cur.OS = p.OS
			}
		} else {
			t.screens[p.DeviceID] = &Screen{
				DeviceID:   p.DeviceID,
				DeviceName: p.DeviceName,
				OS:         p.OS,
				Width:      w,
				Height:     h,
				X:          p.X,
				Y:          p.Y,
			}
		}
	}
}

// ExportPlacements converts the current topology into serializable config placements.
func (t *Topology) ExportPlacements() []config.ScreenPlacement {
	t.mu.RLock()
	defer t.mu.RUnlock()
	out := make([]config.ScreenPlacement, 0, len(t.screens))
	for _, s := range t.screens {
		out = append(out, config.ScreenPlacement{
			DeviceID:   s.DeviceID,
			DeviceName: s.DeviceName,
			OS:         s.OS,
			Width:      s.Width,
			Height:     s.Height,
			X:          s.X,
			Y:          s.Y,
		})
	}
	sort.Slice(out, func(i, j int) bool { return out[i].DeviceID < out[j].DeviceID })
	return out
}

// UpsertScreen adds or updates a screen. New non-local screens are automatically
// placed cleanly to the right of the rightmost existing screen.
func (t *Topology) UpsertScreen(s Screen) {
	t.mu.Lock()
	defer t.mu.Unlock()

	if cur, ok := t.screens[s.DeviceID]; ok {
		cur.DeviceName = s.DeviceName
		cur.OS = s.OS
		t.resizeLocked(cur, s.Width, s.Height)
		cur.Online = s.Online
		cur.IsLocal = s.IsLocal
		return
	}
	if s.Width <= 0 {
		s.Width = 1920
	}
	if s.Height <= 0 {
		s.Height = 1080
	}

	// Auto-place new screen adjacent to the rightmost screen (or at 0,0 if local/first).
	if !s.IsLocal && len(t.screens) > 0 {
		maxRight := -math.MaxFloat64
		refY := 0.0
		for _, other := range t.screens {
			right := other.X + float64(other.Width)
			if right > maxRight {
				maxRight = right
				refY = other.Y
			}
		}
		s.X = maxRight
		s.Y = refY
	}
	cp := s
	t.screens[s.DeviceID] = &cp
}

// Resize updates the size of a screen and reports whether that changed it.
func (t *Topology) Resize(deviceID string, width, height int) bool {
	t.mu.Lock()
	defer t.mu.Unlock()
	s, ok := t.screens[deviceID]
	return ok && t.resizeLocked(s, width, height)
}

// resizeLocked keeps the screens right of and below s next to it: otherwise its
// edges would lead nowhere after a change of resolution.
func (t *Topology) resizeLocked(s *Screen, width, height int) bool {
	if width <= 0 || height <= 0 || (width == s.Width && height == s.Height) {
		return false
	}
	right, bottom := s.X+float64(s.Width), s.Y+float64(s.Height)
	for _, o := range t.screens {
		if o == s {
			continue
		}
		if o.X >= right-edgeTolerance {
			o.X += float64(width - s.Width)
		}
		if o.Y >= bottom-edgeTolerance {
			o.Y += float64(height - s.Height)
		}
	}
	s.Width, s.Height = width, height
	return true
}

// SetOnline updates a screen's online status.
func (t *Topology) SetOnline(deviceID string, online bool) {
	t.mu.Lock()
	if s, ok := t.screens[deviceID]; ok {
		s.Online = online
	}
	t.mu.Unlock()
}

// Rename updates a screen's display name.
func (t *Topology) Rename(deviceID, name string) {
	t.mu.Lock()
	if s, ok := t.screens[deviceID]; ok {
		s.DeviceName = name
	}
	t.mu.Unlock()
}

// MoveScreen sets a screen's virtual coordinates and optionally snaps it to
// nearby screen edges for seamless cursor transitions.
func (t *Topology) MoveScreen(deviceID string, x, y float64, snap bool) {
	t.mu.Lock()
	defer t.mu.Unlock()
	s, ok := t.screens[deviceID]
	if !ok {
		return
	}
	if snap {
		x, y = t.snapCoordsLocked(deviceID, s.Width, s.Height, x, y)
	}
	s.X = x
	s.Y = y
}

// PlaceRelative places targetID directly adjacent to anchorID on the specified edge
// (EdgeLeft, EdgeRight, EdgeTop, EdgeBottom), centered along the shared axis.
func (t *Topology) PlaceRelative(targetID, anchorID string, edge Edge) {
	t.mu.Lock()
	defer t.mu.Unlock()
	target, ok1 := t.screens[targetID]
	anchor, ok2 := t.screens[anchorID]
	if !ok1 || !ok2 || targetID == anchorID {
		return
	}
	switch edge {
	case EdgeLeft:
		target.X = anchor.X - float64(target.Width)
		target.Y = anchor.Y + (float64(anchor.Height)-float64(target.Height))/2
	case EdgeRight:
		target.X = anchor.X + float64(anchor.Width)
		target.Y = anchor.Y + (float64(anchor.Height)-float64(target.Height))/2
	case EdgeTop:
		target.X = anchor.X + (float64(anchor.Width)-float64(target.Width))/2
		target.Y = anchor.Y - float64(target.Height)
	case EdgeBottom:
		target.X = anchor.X + (float64(anchor.Width)-float64(target.Width))/2
		target.Y = anchor.Y + float64(anchor.Height)
	}
}

func (t *Topology) snapCoordsLocked(id string, w, h int, x, y float64) (float64, float64) {
	const snapDist = 120.0
	fw, fh := float64(w), float64(h)
	for otherID, o := range t.screens {
		if otherID == id {
			continue
		}
		ow, oh := float64(o.Width), float64(o.Height)
		// Snap horizontally adjacent edges
		if math.Abs(x-(o.X+ow)) < snapDist {
			x = o.X + ow
		} else if math.Abs((x+fw)-o.X) < snapDist {
			x = o.X - fw
		}
		// Snap top/bottom alignment
		if math.Abs(y-o.Y) < snapDist/2 {
			y = o.Y
		} else if math.Abs((y+fh)-(o.Y+oh)) < snapDist/2 {
			y = o.Y + oh - fh
		}
		// Snap vertically adjacent edges
		if math.Abs(y-(o.Y+oh)) < snapDist {
			y = o.Y + oh
		} else if math.Abs((y+fh)-o.Y) < snapDist {
			y = o.Y - fh
		}
		// Snap left/right alignment
		if math.Abs(x-o.X) < snapDist/2 {
			x = o.X
		} else if math.Abs((x+fw)-(o.X+ow)) < snapDist/2 {
			x = o.X + ow - fw
		}
	}
	return x, y
}

// Screens returns a deterministic sorted snapshot of all screens.
func (t *Topology) Screens() []Screen {
	t.mu.RLock()
	defer t.mu.RUnlock()
	out := make([]Screen, 0, len(t.screens))
	for _, s := range t.screens {
		out = append(out, *s)
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].IsLocal != out[j].IsLocal {
			return out[i].IsLocal
		}
		return out[i].DeviceName < out[j].DeviceName
	})
	return out
}

// Get returns a copy of the screen with deviceID.
func (t *Topology) Get(deviceID string) (Screen, bool) {
	t.mu.RLock()
	defer t.mu.RUnlock()
	s, ok := t.screens[deviceID]
	if !ok {
		return Screen{}, false
	}
	return *s, true
}

// CheckEdgeTransition evaluates whether a cursor at (x, y) on screen fromID
// has hit an edge that borders an online neighbor screen.
func (t *Topology) CheckEdgeTransition(fromID string, x, y int32) (Transition, bool) {
	t.mu.RLock()
	defer t.mu.RUnlock()

	src, ok := t.screens[fromID]
	if !ok {
		return Transition{}, false
	}

	dz := int32(t.cornerDeadzone)
	w, h := int32(src.Width), int32(src.Height)

	var edge Edge
	switch {
	case x <= 0 && y >= dz && y <= h-dz:
		edge = EdgeLeft
	case x >= w-1 && y >= dz && y <= h-dz:
		edge = EdgeRight
	case y <= 0 && x >= dz && x <= w-dz:
		edge = EdgeTop
	case y >= h-1 && x >= dz && x <= w-dz:
		edge = EdgeBottom
	default:
		return Transition{}, false
	}

	// Global virtual coordinate of cursor along the crossed edge.
	gx := src.X + float64(x)
	gy := src.Y + float64(y)

	var best *Screen
	bestDist := math.MaxFloat64

	for id, cand := range t.screens {
		if id == fromID || !cand.Online {
			continue
		}
		cw, ch := float64(cand.Width), float64(cand.Height)
		var dist float64
		matched := false

		switch edge {
		case EdgeLeft:
			// Neighbor's right edge touches src's left edge
			dist = math.Abs((cand.X + cw) - src.X)
			if dist <= edgeTolerance && gy >= cand.Y-edgeTolerance && gy <= cand.Y+ch+edgeTolerance {
				matched = true
			}
		case EdgeRight:
			// Neighbor's left edge touches src's right edge
			dist = math.Abs(cand.X - (src.X + float64(src.Width)))
			if dist <= edgeTolerance && gy >= cand.Y-edgeTolerance && gy <= cand.Y+ch+edgeTolerance {
				matched = true
			}
		case EdgeTop:
			// Neighbor's bottom edge touches src's top edge
			dist = math.Abs((cand.Y + ch) - src.Y)
			if dist <= edgeTolerance && gx >= cand.X-edgeTolerance && gx <= cand.X+cw+edgeTolerance {
				matched = true
			}
		case EdgeBottom:
			// Neighbor's top edge touches src's bottom edge
			dist = math.Abs(cand.Y - (src.Y + float64(src.Height)))
			if dist <= edgeTolerance && gx >= cand.X-edgeTolerance && gx <= cand.X+cw+edgeTolerance {
				matched = true
			}
		}

		if matched && dist < bestDist {
			bestDist = dist
			best = cand
		}
	}

	if best == nil {
		return Transition{}, false
	}

	var tx, ty int32
	switch edge {
	case EdgeLeft:
		tx = int32(best.Width) - 2
		ty = clampInt32(int32(math.Round(gy-best.Y)), 1, int32(best.Height)-2)
	case EdgeRight:
		tx = 1
		ty = clampInt32(int32(math.Round(gy-best.Y)), 1, int32(best.Height)-2)
	case EdgeTop:
		tx = clampInt32(int32(math.Round(gx-best.X)), 1, int32(best.Width)-2)
		ty = int32(best.Height) - 2
	case EdgeBottom:
		tx = clampInt32(int32(math.Round(gx-best.X)), 1, int32(best.Width)-2)
		ty = 1
	}

	return Transition{
		FromID:  fromID,
		ToID:    best.DeviceID,
		Edge:    edge,
		TargetX: tx,
		TargetY: ty,
		NormX:   float64(tx) / float64(max(1, best.Width)),
		NormY:   float64(ty) / float64(max(1, best.Height)),
	}, true
}

func clampInt32(v, lo, hi int32) int32 {
	if v < lo {
		return lo
	}
	if v > hi {
		return hi
	}
	return v
}
