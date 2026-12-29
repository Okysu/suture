package input

import (
	"context"
	"sync"
)

// eventQueue hands captured events from an OS callback, which must return at
// once, to the engine. Pointer motion that piles up is merged into one event;
// buttons, wheel steps and keys are never dropped, since a lost release would
// leave a button stuck on the other machine.
type eventQueue struct {
	mu    sync.Mutex
	items []CapturedEvent
	ready chan struct{}
}

func newEventQueue() *eventQueue {
	return &eventQueue{ready: make(chan struct{}, 1)}
}

func (q *eventQueue) push(ev CapturedEvent) {
	q.mu.Lock()
	merged := false
	if n := len(q.items); n > 0 && q.items[n-1].Kind == ev.Kind {
		last := &q.items[n-1]
		switch ev.Kind {
		case EventMouseDelta:
			last.DX += ev.DX
			last.DY += ev.DY
			merged = true
		case EventCursorPos:
			*last = ev
			merged = true
		}
	}
	if !merged {
		q.items = append(q.items, ev)
	}
	q.mu.Unlock()
	select {
	case q.ready <- struct{}{}:
	default:
	}
}

func (q *eventQueue) pop() (CapturedEvent, bool) {
	q.mu.Lock()
	defer q.mu.Unlock()
	if len(q.items) == 0 {
		return CapturedEvent{}, false
	}
	ev := q.items[0]
	q.items = q.items[1:]
	return ev, true
}

// run passes events to fn, in order, until ctx is done.
func (q *eventQueue) run(ctx context.Context, fn func(CapturedEvent)) {
	defer func() { // the signal may have been meant for the next run
		select {
		case q.ready <- struct{}{}:
		default:
		}
	}()
	for {
		for ctx.Err() == nil {
			ev, ok := q.pop()
			if !ok {
				break
			}
			if fn != nil {
				fn(ev)
			}
		}
		select {
		case <-ctx.Done():
			return
		case <-q.ready:
		}
	}
}
