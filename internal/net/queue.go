package net

import (
	"sync"

	"github.com/okysu/suture/internal/protocol"
)

// frameQueue is an ordered queue of frames in which pointer moves that wait
// behind each other become one. A stall anywhere then costs a jump to where the
// pointer is now, instead of a replay of the whole way there. Nothing else is
// merged, dropped or reordered: a click still lands where it was made.
type frameQueue struct {
	mu       sync.Mutex
	items    []protocol.Frame
	bytes    int
	maxItems int
	maxBytes int
	ready    chan struct{} // has a value when there may be frames
	space    chan struct{} // has a value when there may be room
}

func newFrameQueue(maxItems, maxBytes int) *frameQueue {
	return &frameQueue{
		maxItems: maxItems, maxBytes: maxBytes,
		ready: make(chan struct{}, 1), space: make(chan struct{}, 1),
	}
}

func signal(ch chan struct{}) {
	select {
	case ch <- struct{}{}:
	default:
	}
}

// push adds f, or returns false if the queue is full.
func (q *frameQueue) push(f protocol.Frame) bool {
	q.mu.Lock()
	defer q.mu.Unlock()
	if n := len(q.items); n > 0 && q.items[n-1].Type == f.Type {
		switch f.Type {
		case protocol.MsgMouseMove: // absolute: the newest one counts
			q.items[n-1] = f
			return true
		case protocol.MsgMouseMoveRel:
			a, err1 := protocol.DecodeMouseMoveRel(q.items[n-1].Payload)
			b, err2 := protocol.DecodeMouseMoveRel(f.Payload)
			if err1 == nil && err2 == nil {
				q.items[n-1].Payload = protocol.EncodeMouseMoveRel(protocol.MouseMoveRel{DX: a.DX + b.DX, DY: a.DY + b.DY})
				return true
			}
		}
	}
	if len(q.items) > 0 && (len(q.items) >= q.maxItems || q.bytes+len(f.Payload) > q.maxBytes) {
		return false
	}
	q.items = append(q.items, f)
	q.bytes += len(f.Payload)
	signal(q.ready)
	return true
}

func (q *frameQueue) pop() (protocol.Frame, bool) {
	q.mu.Lock()
	defer q.mu.Unlock()
	if len(q.items) == 0 {
		return protocol.Frame{}, false
	}
	f := q.items[0]
	q.items[0] = protocol.Frame{}
	q.items = q.items[1:]
	q.bytes -= len(f.Payload)
	if len(q.items) > 0 {
		signal(q.ready)
	}
	signal(q.space)
	return f, true
}

func (q *frameQueue) empty() bool {
	q.mu.Lock()
	defer q.mu.Unlock()
	return len(q.items) == 0
}
