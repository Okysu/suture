package engine

import (
	"errors"
	"log"
	"time"

	"github.com/okysu/suture/internal/clipboard"
	"github.com/okysu/suture/internal/input"
	snet "github.com/okysu/suture/internal/net"
	"github.com/okysu/suture/internal/protocol"
	"github.com/okysu/suture/internal/topology"
)

const (
	// armDistance is how far the pointer has to move away from where it came in
	// before it may leave as easily as through any other edge.
	armDistance = 16
	// pushDistance is how far it has to be pushed out before that, so that the
	// tremor of a hand does not send it back and forth.
	pushDistance = 8
	// armDelay arms the edge of this screen, where a push cannot be measured.
	armDelay = 250 * time.Millisecond
	// ownerIdle is how long the pointer of a peer has to rest here before
	// another peer that is still in control of this screen may move it.
	ownerIdle = 300 * time.Millisecond
	// injectQuiet is how long after a peer moved the pointer local movement
	// does not switch screens.
	injectQuiet = 250 * time.Millisecond
)

// arrival tracks how the pointer came onto the active screen.
type arrival struct {
	x, y   int32
	at     time.Time
	armed  bool
	pushed int32
}

func (a *arrival) moved(x, y int32) {
	if max(x-a.x, a.x-x, y-a.y, a.y-y) >= armDistance {
		a.armed = true
	}
}

// push adds a movement that ended out by so many pixels, and reports whether
// the pointer may leave.
func (a *arrival) push(out int32) bool {
	if out <= 0 {
		a.pushed = 0
		return false
	}
	a.pushed += out
	return a.armed || a.pushed >= pushDistance
}

func (e *Engine) onPeerDisconnected(peer *snet.PeerConn) {
	e.inputMu.Lock()
	defer e.inputMu.Unlock()

	e.mu.Lock()
	id := peer.DeviceID
	next := e.peers[id] // the connection that replaced this one, if any
	if next == peer {
		delete(e.peers, id)
		next = nil
	}
	if next == nil {
		// Before a new connection can register: it marks the screen online.
		e.topo.SetOnline(id, false)
	}
	// If this peer was driving our input, keys/buttons it pressed must not
	// stay held just because the connection died before its ScreenLeave.
	wasInjecting := e.injector == peer
	if wasInjecting {
		e.injector = nil
	}
	if e.pointerOwner == peer {
		e.pointerOwner = nil
	}
	controlled := e.activeScreenID == id
	enter := protocol.ScreenEnter{X: e.remoteCursorX, Y: e.remoteCursorY}
	if controlled && next != nil {
		e.seqID++
		enter.SequenceID = e.seqID
	}
	needKbdUngrab := next == nil && e.kbdTargetID == id
	if needKbdUngrab {
		e.kbdTargetID = e.cfg.DeviceID
	}
	lastPeer := len(e.peers) == 0
	e.mu.Unlock()

	if wasInjecting && e.inputBackend != nil {
		e.inputBackend.ReleaseAllKeys()
	}
	if next != nil {
		// Still connected: carry on where the pointer was.
		if controlled {
			_ = next.SendJSON(protocol.MsgScreenEnter, enter)
		}
		return
	}
	if wasInjecting || lastPeer {
		e.setIdleHidden(false)
	}
	if controlled {
		e.returnToLocalScreen()
	} else if needKbdUngrab && e.inputBackend != nil {
		_ = e.inputBackend.SetKeyboardGrabbed(false)
	}
	e.notify()
}

func (e *Engine) onLocalInputEvent(ev input.CapturedEvent) {
	e.inputMu.Lock()
	defer e.inputMu.Unlock()

	e.mu.RLock()
	localID := e.cfg.DeviceID
	activeID := e.activeScreenID
	kbdID := e.kbdTargetID
	unifiedKbd := e.cfg.UnifiedKeyboard
	lockKey := LockKeys[e.cfg.LockCursorKey]
	peer := e.peers[activeID]
	kPeer := e.peers[kbdID]
	e.mu.RUnlock()

	// Lock cursor toggle (ScrollLock by default)
	if ev.Kind == input.EventKey && ev.Down && lockKey != 0 && ev.Key == lockKey && !e.lockKeySuspended.Load() {
		e.ToggleCursorLock()
		return
	}

	// Real physical click on the local screen claims global focus so ALL connected
	// keyboards (including remote ones with Unified Keyboard) now type here!
	if ev.Kind == input.EventLocalClick {
		if kbdID != localID {
			e.mu.Lock()
			e.kbdTargetID = localID
			e.mu.Unlock()
			if e.inputBackend != nil {
				_ = e.inputBackend.SetKeyboardGrabbed(false)
			}
		}
		if unifiedKbd {
			e.broadcastJSON(protocol.MsgFocusChange, protocol.FocusChange{TargetDeviceID: localID})
		}
		return
	}

	// Symmetric P2P: mouse is currently on our LOCAL screen.
	if activeID == localID {
		switch ev.Kind {
		case input.EventKey:
			// Unified Keyboard: even while our mouse stays on our local screen, if global
			// focus is on a remote peer (e.g. you clicked Windows with Windows's mouse),
			// forward our local keyboard straight to that peer!
			if kbdID != localID && kPeer != nil {
				_ = kPeer.Send(protocol.MsgKeyEvent, encodeKey(ev))
			}
		case input.EventCursorPos:
			e.localPointerMoved(ev)
		}
		return
	}

	// Cursor is controlling a REMOTE screen (local input is grabbed)
	if peer == nil {
		e.returnToLocalScreen()
		return
	}

	switch ev.Kind {
	case input.EventMouseDelta:
		e.remotePointerMoved(peer, ev.DX, ev.DY)

	case input.EventMouseButton:
		e.mu.Lock()
		if ev.Down {
			e.heldButtons[ev.Button] = true
		} else {
			delete(e.heldButtons, ev.Button)
		}
		e.mu.Unlock()
		_ = peer.Send(protocol.MsgMouseButton, protocol.EncodeMouseButton(protocol.MouseButton{
			Button: ev.Button,
			Down:   ev.Down,
		}))

	case input.EventMouseWheel:
		_ = peer.Send(protocol.MsgMouseWheel, protocol.EncodeMouseWheel(protocol.MouseWheel{
			DX: ev.DX,
			DY: ev.DY,
		}))

	case input.EventKey:
		_ = peer.Send(protocol.MsgKeyEvent, encodeKey(ev))
	}
}

func encodeKey(ev input.CapturedEvent) []byte {
	return protocol.EncodeKeyEvent(protocol.KeyEvent{
		Key:       ev.Key,
		ScanCode:  ev.ScanCode,
		Modifiers: ev.Modifiers,
		Down:      ev.Down,
	})
}

// localPointerMoved switches screens if the local mouse is at an edge.
func (e *Engine) localPointerMoved(ev input.CapturedEvent) {
	now := time.Now()
	e.mu.Lock()
	e.arrival.moved(ev.X, ev.Y)
	// A drag stays on this screen: the button would be released on another one.
	wait := e.cursorLocked || ev.Held ||
		now.Sub(e.injectedAt) < injectQuiet || now.Before(e.grabRetryAt) ||
		(!e.arrival.armed && now.Sub(e.arrival.at) < armDelay)
	localID := e.cfg.DeviceID
	e.mu.Unlock()

	tr, ok := topology.Transition{}, false
	if !wait {
		tr, ok = e.topo.CheckEdgeTransition(localID, ev.X, ev.Y)
	}
	if !ok {
		e.resetEdgePending()
		return
	}
	if e.allowEdgeSwitch(tr.ToID) {
		e.mu.Lock()
		e.exitX, e.exitY = insideEdge(tr.Edge, ev.X, ev.Y)
		e.mu.Unlock()
		e.switchActiveScreen(tr)
	}
}

// insideEdge moves a point at an edge a little into the screen, so that a
// pointer put there does not leave again at once.
func insideEdge(edge topology.Edge, x, y int32) (int32, int32) {
	const d = 24
	switch edge {
	case topology.EdgeLeft:
		x += d
	case topology.EdgeRight:
		x -= d
	case topology.EdgeTop:
		y += d
	case topology.EdgeBottom:
		y -= d
	}
	return x, y
}

// remotePointerMoved moves the pointer on the screen of peer, or takes it
// across an edge back here or to another screen.
func (e *Engine) remotePointerMoved(peer *snet.PeerConn, dx, dy int32) {
	e.mu.Lock()
	activeID := e.activeScreenID
	nx, ny := e.remoteCursorX+dx, e.remoteCursorY+dy
	leave, atEdge := false, false
	edgeX, edgeY := nx, ny
	if sc, ok := e.topo.Get(activeID); ok {
		w, h := int32(sc.Width), int32(sc.Height)
		out := max(-nx, nx-(w-1), -ny, ny-(h-1))
		// Only an edge that is pushed against counts, not one the pointer
		// moves along.
		edgeX, edgeY = pushedTo(nx, w), pushedTo(ny, h)
		nx, ny = min(max(nx, 0), w-1), min(max(ny, 0), h-1)
		atEdge = nx == 0 || ny == 0 || nx == w-1 || ny == h-1
		e.arrival.moved(nx, ny)
		leave = e.arrival.push(out) && !e.cursorLocked && len(e.heldButtons) == 0
	}
	e.remoteCursorX, e.remoteCursorY = nx, ny
	e.mu.Unlock()

	if leave {
		if tr, ok := e.topo.CheckEdgeTransition(activeID, edgeX, edgeY); ok && e.allowEdgeSwitch(tr.ToID) {
			e.switchActiveScreen(tr)
			return
		}
	} else if !atEdge {
		e.resetEdgePending()
	}
	_ = peer.Send(protocol.MsgMouseMove, protocol.EncodeMouseMove(protocol.MouseMove{X: nx, Y: ny}))
}

// pushedTo returns the edge pixel if v is beyond the size, and otherwise a
// position that is not on an edge.
func pushedTo(v, size int32) int32 {
	switch {
	case v < 0:
		return 0
	case v >= size:
		return size - 1
	}
	return max(1, min(v, size-2))
}

// switchActiveScreen hands the pointer to another screen. inputMu is held.
func (e *Engine) switchActiveScreen(tr topology.Transition) {
	e.mu.Lock()
	localID := e.cfg.DeviceID
	prevID := e.activeScreenID
	prevPeer := e.peers[prevID]
	nextPeer := e.peers[tr.ToID]
	unifiedKbd := e.cfg.UnifiedKeyboard
	e.mu.Unlock()
	if tr.ToID != localID && nextPeer == nil {
		return // it is just going offline
	}

	// Grab first: if that fails, nothing has changed yet.
	if prevID == localID && e.inputBackend != nil {
		if err := e.inputBackend.SetGrabbed(true); err != nil {
			log.Printf("[suture] SetGrabbed(true) error: %v", err)
			e.mu.Lock()
			e.grabRetryAt = time.Now().Add(time.Second)
			var perm *input.PermissionError
			if !errors.As(err, &perm) { // that one has a notice of its own
				e.lastErr = err.Error()
				e.grabErr = e.lastErr
			}
			e.mu.Unlock()
			e.notify()
			return
		}
	}

	e.mu.Lock()
	e.seqID++
	seq := e.seqID
	e.activeScreenID = tr.ToID
	e.kbdTargetID = tr.ToID
	e.remoteCursorX = tr.TargetX
	e.remoteCursorY = tr.TargetY
	e.arrival = arrival{x: tr.TargetX, y: tr.TargetY, at: time.Now()}
	e.pointerOwner = nil
	clear(e.heldButtons)
	if e.grabErr != "" && e.lastErr == e.grabErr {
		e.lastErr = ""
	}
	e.grabErr = ""
	e.mu.Unlock()

	if prevID != localID && prevPeer != nil {
		_ = prevPeer.SendJSON(protocol.MsgScreenLeave, protocol.ScreenLeave{SequenceID: seq})
	}
	if tr.ToID != localID {
		_ = nextPeer.SendJSON(protocol.MsgScreenEnter, protocol.ScreenEnter{
			X:          tr.TargetX,
			Y:          tr.TargetY,
			NormX:      tr.NormX,
			NormY:      tr.NormY,
			SequenceID: seq,
		})
	} else if e.inputBackend != nil {
		_ = e.inputBackend.SetGrabbed(false)
		_ = e.inputBackend.WarpCursor(tr.TargetX, tr.TargetY)
	}

	if unifiedKbd {
		e.broadcastJSON(protocol.MsgFocusChange, protocol.FocusChange{TargetDeviceID: tr.ToID})
	}
	e.notify()
}

// takeBackPointer ends the control of a remote screen and lets go of the local
// input. It returns the peer that was controlled, or nil. inputMu is held.
func (e *Engine) takeBackPointer() (peer *snet.PeerConn, was bool) {
	e.mu.Lock()
	localID := e.cfg.DeviceID
	was = e.activeScreenID != localID
	if was {
		peer = e.peers[e.activeScreenID]
	}
	e.activeScreenID = localID
	e.kbdTargetID = localID
	e.arrival = arrival{x: e.exitX, y: e.exitY, at: time.Now()}
	clear(e.heldButtons)
	e.seqID++
	seq := e.seqID
	e.mu.Unlock()
	if e.inputBackend != nil {
		_ = e.inputBackend.SetKeyboardGrabbed(false)
		_ = e.inputBackend.SetGrabbed(false)
	}
	if peer != nil {
		_ = peer.SendJSON(protocol.MsgScreenLeave, protocol.ScreenLeave{SequenceID: seq})
	}
	return peer, was
}

// returnToLocalScreen puts the pointer back where it left this screen.
func (e *Engine) returnToLocalScreen() {
	if _, was := e.takeBackPointer(); was && e.inputBackend != nil {
		e.mu.RLock()
		x, y := e.exitX, e.exitY
		e.mu.RUnlock()
		_ = e.inputBackend.WarpCursor(x, y)
	}
	e.notify()
}

// onInputStatus learns from the backend whether local input can be captured.
// Without that, control of another screen has to end: nothing could bring the
// pointer back.
func (e *Engine) onInputStatus(err error) {
	e.setInputErr(err)
	if err != nil {
		log.Printf("[suture] input backend: %v", err)
		e.inputMu.Lock()
		e.mu.RLock()
		remote := e.activeScreenID != e.cfg.DeviceID || e.kbdTargetID != e.cfg.DeviceID
		e.mu.RUnlock()
		if remote {
			e.returnToLocalScreen()
		}
		e.inputMu.Unlock()
	}
	e.notify()
}

func (e *Engine) setInputErr(err error) {
	msg, access := "", ""
	var perm *input.PermissionError
	if err != nil {
		msg = err.Error()
	}
	if errors.As(err, &perm) {
		access = perm.Permission
	}
	e.mu.Lock()
	e.inputErr, e.inputAccess = msg, access
	e.mu.Unlock()
}

// setIdleHidden hides or shows this machine's pointer when a peer's pointer
// leaves or enters it, on backends that support it.
func (e *Engine) setIdleHidden(hidden bool) {
	if h, ok := e.inputBackend.(input.IdleHider); ok {
		if err := h.SetIdleHidden(hidden); err != nil {
			log.Printf("[suture] SetIdleHidden(%v) error: %v", hidden, err)
		}
	}
}

// onPeerInput handles the frames that carry input or hand over the pointer. It
// returns false for all others.
func (e *Engine) onPeerInput(peer *snet.PeerConn, frame protocol.Frame) bool {
	switch frame.Type {
	case protocol.MsgScreenEnter, protocol.MsgScreenLeave, protocol.MsgFocusChange,
		protocol.MsgMouseMove, protocol.MsgMouseMoveRel, protocol.MsgMouseButton,
		protocol.MsgMouseWheel, protocol.MsgKeyEvent:
	default:
		return false
	}
	if frame.Type == protocol.MsgFocusChange {
		var fc protocol.FocusChange
		if protocol.DecodeJSON(frame.Payload, &fc) == nil && fc.TargetDeviceID != "" {
			e.inputMu.Lock()
			e.handleRemoteFocusChange(fc.TargetDeviceID)
			e.inputMu.Unlock()
		}
		return true
	}
	if e.inputBackend == nil {
		return true
	}
	e.inputMu.Lock()
	defer e.inputMu.Unlock()

	switch frame.Type {
	case protocol.MsgScreenEnter:
		var enter protocol.ScreenEnter
		if protocol.DecodeJSON(frame.Payload, &enter) == nil {
			e.peerEntered(peer, enter)
		}

	case protocol.MsgScreenLeave:
		e.mu.Lock()
		if e.pointerOwner == peer {
			e.pointerOwner = nil
		}
		release := e.injector == nil || e.injector == peer
		if release {
			e.injector = nil
		}
		idle := e.pointerOwner == nil && e.activeScreenID == e.cfg.DeviceID
		e.mu.Unlock()
		if release {
			e.inputBackend.ReleaseAllKeys()
		}
		if idle {
			e.setIdleHidden(true)
		}

	case protocol.MsgMouseMove:
		if mv, err := protocol.DecodeMouseMove(frame.Payload); err == nil && e.mayMove(peer) {
			_ = e.inputBackend.InjectMouseMove(mv.X, mv.Y)
		}

	case protocol.MsgMouseMoveRel:
		if mv, err := protocol.DecodeMouseMoveRel(frame.Payload); err == nil && e.mayMove(peer) {
			_ = e.inputBackend.InjectMouseRel(mv.DX, mv.DY)
		}

	case protocol.MsgMouseButton:
		// A release always gets through, or the button would be stuck.
		if mb, err := protocol.DecodeMouseButton(frame.Payload); err == nil && (!mb.Down || e.mayMove(peer)) {
			if mb.Down {
				e.setInjector(peer)
			}
			_ = e.inputBackend.InjectMouseButton(mb.Button, mb.Down)
		}

	case protocol.MsgMouseWheel:
		if mw, err := protocol.DecodeMouseWheel(frame.Payload); err == nil && e.mayMove(peer) {
			_ = e.inputBackend.InjectMouseWheel(mw.DX, mw.DY)
		}

	case protocol.MsgKeyEvent:
		if ke, err := protocol.DecodeKeyEvent(frame.Payload); err == nil {
			e.setInjector(peer)
			if err := e.inputBackend.InjectKey(ke); err != nil {
				log.Printf("[suture] InjectKey error: %v", err)
			}
		}
	}
	return true
}

func (e *Engine) setInjector(peer *snet.PeerConn) {
	e.mu.Lock()
	e.injector = peer
	e.mu.Unlock()
}

// peerEntered takes in the pointer of a peer. If this device was controlling
// another screen it stops: two devices that control each other would both have
// their input grabbed, with neither pointer to be seen.
func (e *Engine) peerEntered(peer *snet.PeerConn, enter protocol.ScreenEnter) {
	e.mu.RLock()
	remote := e.activeScreenID != e.cfg.DeviceID
	e.mu.RUnlock()
	if remote {
		e.takeBackPointer()
	}
	now := time.Now()
	e.mu.Lock()
	e.injector, e.pointerOwner = peer, peer
	e.ownerMovedAt, e.injectedAt = now, now
	e.mu.Unlock()
	_ = e.inputBackend.InjectMouseMove(enter.X, enter.Y)
	e.setIdleHidden(false)
	if remote {
		e.notify()
	}
}

// mayMove reports whether peer may use the pointer of this device now. While
// this device controls another screen nobody may, and two peers may not pull it
// back and forth between them.
func (e *Engine) mayMove(peer *snet.PeerConn) bool {
	now := time.Now()
	e.mu.Lock()
	defer e.mu.Unlock()
	if e.activeScreenID != e.cfg.DeviceID {
		return false
	}
	if e.pointerOwner != peer {
		if e.pointerOwner != nil && now.Sub(e.ownerMovedAt) < ownerIdle {
			return false
		}
		e.pointerOwner = peer
	}
	e.ownerMovedAt, e.injectedAt = now, now
	return true
}

// queueOffer hands an offer to the clipboard, in order but on another
// goroutine: that waits for the UI, and the pointer must not.
func (e *Engine) queueOffer(offer protocol.ClipOffer) {
	e.offerMu.Lock()
	defer e.offerMu.Unlock()
	e.offers = append(e.offers, offer)
	if e.offering {
		return
	}
	e.offering = true
	go func() {
		for {
			e.offerMu.Lock()
			if len(e.offers) == 0 {
				e.offering = false
				e.offerMu.Unlock()
				return
			}
			next := e.offers[0]
			e.offers = e.offers[1:]
			e.offerMu.Unlock()
			handleOffer(e.clipMgr, next)
		}
	}()
}

// handleOffer is replaced in tests.
var handleOffer = (*clipboard.Manager).HandleRemoteOffer

func (e *Engine) allowEdgeSwitch(toID string) bool {
	e.mu.Lock()
	defer e.mu.Unlock()
	delay := time.Duration(e.cfg.SwitchDelayMs) * time.Millisecond
	if delay <= 0 {
		e.edgePendingTo = ""
		return true
	}
	now := time.Now()
	if e.edgePendingTo != toID {
		e.edgePendingTo = toID
		e.edgeHitAt = now
		return false
	}
	if now.Sub(e.edgeHitAt) >= delay {
		e.edgePendingTo = ""
		return true
	}
	return false
}

func (e *Engine) resetEdgePending() {
	e.mu.Lock()
	e.edgePendingTo = ""
	e.mu.Unlock()
}
